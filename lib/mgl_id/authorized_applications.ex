defmodule MglId.AuthorizedApplications do
  @moduledoc """
  Apps the user has authorized via OIDC (Boruta tokens + persisted consents).
  """

  import Ecto.Query

  alias Boruta.Ecto.Client
  alias Boruta.Ecto.Token
  alias MglId.Audit
  alias MglId.Oauth.Consent
  alias MglId.Repo

  def list_for_user(user_id) do
    sub = to_string(user_id)
    now = System.system_time(:second)

    tokens =
      Repo.all(
        from t in Token,
          where: t.sub == ^sub,
          where: is_nil(t.revoked_at),
          where: t.expires_at >= ^now or not is_nil(t.refresh_token),
          where: is_nil(t.refresh_token_revoked_at) or is_nil(t.refresh_token),
          preload: [:client],
          order_by: [desc: t.inserted_at]
      )

    tokens
    |> Enum.group_by(& &1.client_id)
    |> Enum.map(fn {_client_id, [token | _] = group} ->
      scopes =
        group
        |> Enum.flat_map(&String.split(&1.scope || "", " ", trim: true))
        |> Enum.uniq()

      %{
        client_id: token.client_id,
        client: token.client,
        scopes: scopes,
        granted_at: token.inserted_at,
        token_ids: Enum.map(group, & &1.id)
      }
    end)
  end

  def has_consent?(user_id, client_id, requested_scope) when is_binary(client_id) do
    requested = parse_scopes(requested_scope)

    case Repo.get_by(Consent, user_id: user_id, client_id: client_id) do
      %Consent{scopes: granted} ->
        MapSet.subset?(MapSet.new(requested), MapSet.new(granted))

      nil ->
        false
    end
  end

  def has_consent?(_, _, _), do: false

  def grant_consent(user_id, client_id, scope) when is_binary(client_id) do
    requested = parse_scopes(scope)
    now = DateTime.utc_now()

    case Repo.get_by(Consent, user_id: user_id, client_id: client_id) do
      %Consent{} = existing ->
        merged = Enum.uniq(existing.scopes ++ requested)

        existing
        |> Consent.changeset(%{scopes: merged, granted_at: now})
        |> Repo.update()

      nil ->
        %Consent{}
        |> Consent.changeset(%{
          user_id: user_id,
          client_id: client_id,
          scopes: requested,
          granted_at: now
        })
        |> Repo.insert(
          on_conflict: {:replace, [:scopes, :granted_at, :updated_at]},
          conflict_target: [:user_id, :client_id]
        )
    end
  end

  def revoke_for_user(user_id, client_id) do
    sub = to_string(user_id)
    now = DateTime.utc_now()

    Repo.transaction(fn ->
      # Cover tokens whose access token was revoked earlier while refresh_token remained active
      {count, _} =
        Repo.update_all(
          from(t in Token,
            where: t.sub == ^sub,
            where: t.client_id == ^client_id,
            where: is_nil(t.revoked_at) or is_nil(t.refresh_token_revoked_at)
          ),
          set: [revoked_at: now, refresh_token_revoked_at: now]
        )

      Repo.delete_all(
        from c in Consent,
          where: c.user_id == ^user_id and c.client_id == ^to_string(client_id)
      )

      _ =
        Audit.log("oauth.application.revoke", %{
          actor_id: user_id,
          resource_type: "oauth_client",
          metadata: %{client_id: client_id, revoked_tokens: count}
        })

      count
    end)
  end

  def revoke_all_for_user(user_id, opts \\ []) do
    sub = to_string(user_id)
    now = DateTime.utc_now()
    revoke_consents? = Keyword.get(opts, :revoke_consents, false)

    Repo.transaction(fn ->
      {count, _} =
        Repo.update_all(
          from(t in Token,
            where: t.sub == ^sub,
            where: is_nil(t.revoked_at) or is_nil(t.refresh_token_revoked_at)
          ),
          set: [revoked_at: now, refresh_token_revoked_at: now]
        )

      if revoke_consents? do
        Repo.delete_all(from c in Consent, where: c.user_id == ^user_id)
      end

      count
    end)
  end

  def get_client(client_id), do: Repo.get(Client, client_id)

  defp parse_scopes(scope) when is_binary(scope),
    do: String.split(scope, " ", trim: true) |> Enum.uniq()

  defp parse_scopes(scopes) when is_list(scopes), do: Enum.uniq(scopes)
  defp parse_scopes(_), do: []
end
