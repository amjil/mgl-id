defmodule MglId.Ops do
  @moduledoc """
  Production readiness helpers: config checks, key rotation drills, health detail.
  """

  import Ecto.Query

  alias Boruta.Ecto.Admin
  alias MglId.Oauth.JwksRetiredKey
  alias MglId.Repo

  @required_prod_env ~w(
    DATABASE_URL
    SECRET_KEY_BASE
    TOKEN_ENCRYPTION_KEY
    CONTACT_HMAC_KEY
    PHX_HOST
    OIDC_ISSUER
    XAMT_LINK_START_URL
    NOMIO_LINK_START_URL
    XAMT_REDIRECT_URIS
    NOMIO_REDIRECT_URIS
  )

  @recommended_prod_env ~w(
    TRUSTED_PROXIES
    SMTP_HOST
    SMTP_USERNAME
    SMTP_PASSWORD
    POOL_SIZE
  )

  @default_jwks_overlap_seconds 3600

  def required_env_vars, do: @required_prod_env
  def recommended_env_vars, do: @recommended_prod_env

  @doc """
  Return go-live checklist status for current process environment.
  """
  def go_live_checklist(env \\ System.get_env()) do
    required =
      Enum.map(@required_prod_env, fn key ->
        %{key: key, present: present?(env, key), severity: :required}
      end)

    recommended =
      Enum.map(@recommended_prod_env, fn key ->
        %{key: key, present: present?(env, key), severity: :recommended}
      end)

    issuer = Map.get(env, "OIDC_ISSUER") || Application.get_env(:mgl_id, :oidc_issuer)
    host = Map.get(env, "PHX_HOST")

    checks = [
      %{
        id: "issuer_https",
        ok: is_binary(issuer) and String.starts_with?(issuer, "https://"),
        detail: "OIDC issuer uses https",
        blocking: true
      },
      %{
        id: "host_set",
        ok: is_binary(host) and host not in ["", "example.com", "localhost"],
        detail: "PHX_HOST is a real production hostname",
        blocking: true
      },
      %{
        id: "force_ssl",
        ok: force_ssl_configured?(),
        detail: "Endpoint force_ssl enabled (compile-time prod)",
        blocking: false
      },
      %{
        id: "database",
        ok: match?(:ok, db_ping()),
        detail: "Database reachable",
        blocking: true
      }
    ]

    missing_required = Enum.reject(required, & &1.present)
    blocking_failed = Enum.reject(checks, &(&1.ok or not &1.blocking))

    %{
      ready?: missing_required == [] and blocking_failed == [],
      required: required,
      recommended: recommended,
      checks: checks,
      missing_required: Enum.map(missing_required, & &1.key)
    }
  end

  @doc """
  Rotate RSA key pairs for all Boruta clients while keeping previous public keys
  published in JWKS during the overlap window.
  """
  def rotate_all_client_signing_keys!(overlap_seconds \\ @default_jwks_overlap_seconds) do
    clients = Admin.list_clients()
    expires_at = DateTime.add(DateTime.utc_now(), overlap_seconds, :second)

    results =
      Enum.map(clients, fn client ->
        _ = archive_client_public_key(client, expires_at)

        case Admin.regenerate_client_key_pair(client) do
          {:ok, updated} -> {:ok, updated.id}
          {:error, reason} -> {:error, client.id, reason}
        end
      end)

    %{rotated: Enum.count(results, &match?({:ok, _}, &1)), results: results}
  end

  def active_retired_jwks do
    now = DateTime.utc_now()

    Repo.all(
      from k in JwksRetiredKey,
        where: k.expires_at > ^now,
        select: k.jwk
    )
  end

  defp archive_client_public_key(%{public_key: pem} = client, expires_at)
       when is_binary(pem) and pem != "" do
    jwk_struct = JOSE.JWK.from_pem(pem)
    {_kty, jwk_map} = JOSE.JWK.to_public_map(jwk_struct)

    kid =
      case Map.get(client, :id_token_kid) do
        val when is_binary(val) and val != "" -> val
        _ -> JOSE.JWK.thumbprint(jwk_struct)
      end

    jwk =
      Map.merge(jwk_map, %{
        "kid" => kid,
        "use" => "sig",
        "alg" => Map.get(client, :id_token_signature_alg) || "RS256"
      })

    %JwksRetiredKey{}
    |> JwksRetiredKey.changeset(%{
      kid: kid,
      client_id: client.id,
      jwk: jwk,
      expires_at: expires_at
    })
    |> Repo.insert(
      on_conflict: {:replace, [:expires_at]},
      conflict_target: [:kid]
    )
  rescue
    e ->
      require Logger
      Logger.warning("Failed to archive JWKS public key for client #{client.id}: #{inspect(e)}")
      :skip
  end

  defp archive_client_public_key(_, _), do: :skip

  def health_detail do
    db = db_ping()
    oban = oban_ok?()

    %{
      status: if(db == :ok and oban, do: "ok", else: "degraded"),
      service: "mgl-id",
      checks: %{
        database: db == :ok,
        oban: oban
      },
      time: DateTime.utc_now() |> DateTime.to_iso8601()
    }
  end

  @doc "Periodic telemetry for DB pool saturation (called by Telemetry poller)."
  def emit_pool_telemetry do
    case Repo.config() |> Keyword.get(:pool_size) do
      size when is_integer(size) ->
        :telemetry.execute([:mgl_id, :repo, :pool], %{size: size}, %{})

      _ ->
        :ok
    end

    :ok
  end

  defp present?(env, key) do
    case Map.get(env, key) do
      nil -> false
      "" -> false
      _ -> true
    end
  end

  defp force_ssl_configured? do
    case Application.get_env(:mgl_id, MglIdWeb.Endpoint)[:force_ssl] do
      nil -> false
      false -> false
      _ -> true
    end
  end

  defp db_ping do
    case Ecto.Adapters.SQL.query(Repo, "SELECT 1", []) do
      {:ok, _} -> :ok
      {:error, reason} -> {:error, reason}
    end
  rescue
    e -> {:error, e}
  end

  defp oban_ok? do
    case Application.get_env(:mgl_id, Oban) do
      opts when is_list(opts) ->
        if opts[:testing] in [:manual, :inline] do
          true
        else
          case Process.whereis(Oban) do
            pid when is_pid(pid) -> Process.alive?(pid)
            _ -> false
          end
        end

      _ ->
        false
    end
  end
end
