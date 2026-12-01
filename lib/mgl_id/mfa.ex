defmodule MglId.Mfa do
  @moduledoc """
  TOTP MFA for administrators and security-sensitive accounts.
  """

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
    with {:ok, secret} <- decrypt_secret(user),
         true <- NimbleTOTP.valid?(secret, String.trim(code)),
         {:ok, updated} <-
           user
           |> Ecto.Changeset.change(%{totp_enabled_at: DateTime.utc_now()})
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

  def verify(%User{} = user, code) when is_binary(code) do
    with true <- enabled?(user),
         {:ok, secret} <- decrypt_secret(user),
         true <- NimbleTOTP.valid?(secret, String.trim(code)) do
      :ok
    else
      false -> {:error, :invalid_code}
      other -> other
    end
  end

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
    |> Ecto.Changeset.change(%{totp_secret_encrypted: nil, totp_enabled_at: nil})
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
