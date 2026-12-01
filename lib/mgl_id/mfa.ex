defmodule MglId.Mfa do
  @moduledoc """
  TOTP MFA for administrators and security-sensitive accounts.
  """

  import Ecto.Query

  alias MglId.Accounts.User
  alias MglId.{Audit, Credentials, Crypto, Repo}

  def enabled?(%User{totp_enabled_at: %DateTime{}}), do: true
  def enabled?(_), do: false

  def required_for?(%User{} = user) do
    user.is_admin or MglId.Policies.user_permissions(user) != []
  end

  def begin_setup(%User{} = user) do
    secret = NimbleTOTP.secret()
    encrypted = Crypto.encrypt(Base.encode64(secret))

    {:ok, user} =
      user
      |> Ecto.Changeset.change(%{totp_secret_encrypted: encrypted, totp_enabled_at: nil})
      |> Repo.update()

    uri = NimbleTOTP.otpauth_uri("Mgl ID:#{user.username}", secret, issuer: "Mgl ID")
    {:ok, user, secret, uri}
  end

  def confirm_setup(%User{} = user, code) when is_binary(code) do
    now = DateTime.utc_now()

    with {:ok, secret} <- decrypt_secret(user),
         true <- NimbleTOTP.valid?(secret, String.trim(code), time: DateTime.to_unix(now)),
         {:ok, updated} <-
           user
           |> Ecto.Changeset.change(%{totp_enabled_at: now, totp_last_used_at: now})
           |> Repo.update() do
      _ =
        Audit.log("auth.mfa.enable", %{
          actor_id: updated.id,
          resource_type: "user",
          resource_id: updated.id
        })

      {:ok, updated}
    else
      false -> {:error, :invalid_code}
      other -> other
    end
  end

  def verify(%User{} = user, code, meta \\ %{}) when is_binary(code) do
    ip = Map.get(meta, :ip_address)
    now = DateTime.utc_now()
    now_unix = DateTime.to_unix(now)
    # 30-second TOTP step boundary used for atomic replay prevention
    period_start = DateTime.from_unix!(div(now_unix, 30) * 30)

    with :ok <- maybe_check_ip_limit(ip),
         :ok <- MglId.Security.check_rate_limit({:mfa_verify_user, user.id}, 5, 60_000),
         true <- enabled?(user),
         {:ok, secret} <- decrypt_secret(user),
         true <-
           NimbleTOTP.valid?(secret, String.trim(code),
             time: now_unix,
             since: user.totp_last_used_at
           ) do
      # Atomically claim this 30s TOTP window so concurrent replays of the same code fail
      {updated, _} =
        from(u in User,
          where: u.id == ^user.id,
          where: is_nil(u.totp_last_used_at) or u.totp_last_used_at < ^period_start
        )
        |> Repo.update_all(set: [totp_last_used_at: now])

      if updated == 1, do: :ok, else: {:error, :invalid_code}
    else
      false -> {:error, :invalid_code}
      {:error, _} = err -> err
    end
  end

  defp maybe_check_ip_limit(ip) when is_binary(ip) and ip != "" do
    MglId.Security.check_rate_limit({:mfa_verify_ip, ip}, 15, 60_000)
  end

  defp maybe_check_ip_limit(_), do: :ok

  @doc """
  Disable MFA for non-privileged users after verifying current password and TOTP code.
  Privileged accounts (admins / RBAC roles) cannot self-disable MFA.
  """
  def disable(%User{} = user, current_password, code)
      when is_binary(current_password) and is_binary(code) do
    cond do
      required_for?(user) ->
        {:error, :mfa_required_for_role}

      not Credentials.valid_password?(user.id, current_password) ->
        {:error, :invalid_credentials}

      true ->
        case verify(user, code) do
          :ok ->
            with {:ok, updated} <- clear_totp(user) do
              _ =
                Audit.log("auth.mfa.disable", %{
                  actor_id: updated.id,
                  resource_type: "user",
                  resource_id: updated.id
                })

              {:ok, updated}
            end

          {:error, reason} ->
            {:error, reason}
        end
    end
  end

  def disable(%User{}, _, _), do: {:error, :invalid_params}

  @doc """
  Allow a different super-admin to reset a locked-out user's MFA.
  """
  def admin_reset(%User{id: target_id} = target_user, %User{id: actor_id, is_admin: true})
      when target_id != actor_id do
    with {:ok, updated} <- clear_totp(target_user) do
      _ =
        Audit.log("admin.mfa.reset", %{
          actor_id: actor_id,
          resource_type: "user",
          resource_id: updated.id
        })

      {:ok, updated}
    end
  end

  def admin_reset(_, _), do: {:error, :forbidden}

  defp clear_totp(%User{} = user) do
    user
    |> Ecto.Changeset.change(%{
      totp_secret_encrypted: nil,
      totp_enabled_at: nil,
      totp_last_used_at: nil
    })
    |> Repo.update()
  end

  defp decrypt_secret(%User{totp_secret_encrypted: nil}), do: {:error, :not_configured}

  defp decrypt_secret(%User{totp_secret_encrypted: ciphertext}) do
    case Crypto.decrypt(ciphertext) do
      {:ok, b64} -> {:ok, Base.decode64!(b64)}
      error -> error
    end
  end
end
