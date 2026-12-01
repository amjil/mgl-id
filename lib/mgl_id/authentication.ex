defmodule MglId.Authentication do
  @moduledoc """
  Registration, login, password change/reset, and email verification.
  """

  import Ecto.Query

  alias MglId.{
    Accounts,
    Audit,
    Contacts,
    Credentials,
    Crypto,
    Passwords,
    Registrations,
    Repo,
    Security,
    Sessions
  }

  alias MglId.Accounts.{User, Username}
  alias MglId.Authentication.{EmailVerificationToken, PasswordResetToken}
  alias MglId.Workers.DeliverEmail

  def register(attrs, meta \\ %{}) do
    if Application.get_env(:mgl_id, :registration_enabled, true) do
      do_register(attrs, meta)
    else
      {:error, :registration_disabled}
    end
  end

  defp do_register(attrs, meta) do
    username = Map.get(attrs, "username") || Map.get(attrs, :username)
    password = Map.get(attrs, "password") || Map.get(attrs, :password)
    email = optional_email(attrs)

    with :ok <- Security.check_rate_limit({:register_ip, meta[:ip_address] || "unknown"}, 20),
         {:ok, normalized} <- Username.validate(username),
         true <- Accounts.username_available?(normalized),
         :ok <- Passwords.validate(password),
         :ok <- maybe_require_email(email),
         :ok <- maybe_check_email_taken(email) do
      risk = Registrations.evaluate_risk(%{ip_address: meta[:ip_address]})

      {status, review_status} =
        if risk.require_review do
          {"pending", "pending_review"}
        else
          {"active", "not_required"}
        end

      Repo.transaction(fn ->
        user =
          case Accounts.create_user(%{
                 username: username,
                 username_normalized: normalized,
                 display_name:
                   present_or(
                     Map.get(attrs, "display_name") || Map.get(attrs, :display_name),
                     username
                   ),
                 status: status,
                 review_status: review_status,
                 registration_source: Map.get(meta, :source, "web"),
                 locale: Map.get(attrs, "locale") || Map.get(attrs, :locale)
               }) do
            {:ok, user} -> user
            {:error, changeset} -> Repo.rollback(register_user_error(changeset))
          end

        case Credentials.create_password(user.id, password) do
          {:ok, _} -> :ok
          {:error, _} -> Repo.rollback(:invalid_password)
        end

        if email do
          case Contacts.add_email(user.id, email, verified_at: nil) do
            {:ok, _} -> _ = request_email_verification(user, email)
            {:error, _} -> Repo.rollback(:email_taken)
          end
        end

        if risk.require_review do
          case Registrations.create_pending_review(user.id, risk.signals) do
            {:ok, _} -> :ok
            {:error, reason} -> Repo.rollback(reason)
          end
        end

        _ =
          Audit.log("auth.register.success", %{
            actor_id: user.id,
            resource_type: "user",
            resource_id: user.id,
            ip_address: meta[:ip_address],
            metadata: %{review_status: review_status, signals: risk.signals}
          })

        _ = MglId.Metrics.emit("auth.register.success", %{review_status: review_status})

        user
      end)
    else
      false -> {:error, :username_already_exists}
      {:error, :rate_limited} -> {:error, :rate_limited}
      {:error, :invalid_username} -> {:error, :invalid_username}
      {:error, :password_too_short} -> {:error, :invalid_password}
      {:error, :password_compromised} -> {:error, :invalid_password}
      {:error, :email_required} -> {:error, :email_required}
      {:error, :email_taken} -> {:error, :email_taken}
    end
  end

  defp register_user_error(%Ecto.Changeset{errors: errors}) do
    if Keyword.has_key?(errors, :username_normalized) do
      :username_already_exists
    else
      :invalid_params
    end
  end

  def login(username, password, meta \\ %{}) do
    normalized = Username.normalize(username || "")

    with :ok <- Security.check_rate_limit({:login_ip, meta[:ip_address] || "unknown"}, 30),
         :ok <- Security.check_rate_limit({:login_user, normalized}, 10) do
      user = Accounts.get_user_by_username(username)

      cond do
        is_nil(user) ->
          _ = Argon2.no_user_verify()
          record_failed_login(normalized, meta)
          {:error, :invalid_credentials}

        user.status == "suspended" ->
          record_failed_login(normalized, meta)
          {:error, :account_suspended}

        user.status == "disabled" ->
          record_failed_login(normalized, meta)
          {:error, :account_disabled}

        user.review_status == "pending_review" and user.status == "pending" ->
          # Allow login to see status, but some flows may block — SPEC: pending can auth
          do_login(user, password, normalized, meta)

        not User.can_authenticate?(user) ->
          record_failed_login(normalized, meta)
          {:error, :invalid_credentials}

        true ->
          do_login(user, password, normalized, meta)
      end
    end
  end

  defp do_login(user, password, normalized, meta) do
    if Credentials.valid_password?(user.id, password) do
      {:ok, user} = Accounts.touch_last_login(user)

      {:ok, session, token} =
        Sessions.create_session(user, %{
          ip_address: meta[:ip_address],
          user_agent: meta[:user_agent],
          device_name: meta[:device_name]
        })

      Security.record_login_attempt(%{
        username_normalized: normalized,
        ip_address: meta[:ip_address],
        user_agent: meta[:user_agent],
        success: true
      })

      Security.record_event("auth.login.success", %{
        user_id: user.id,
        ip_address: meta[:ip_address]
      })

      Audit.log("auth.login.success", %{
        actor_id: user.id,
        resource_type: "session",
        resource_id: session.id,
        ip_address: meta[:ip_address]
      })

      _ = MglId.Metrics.emit("auth.login.success")

      {:ok, user, session, token}
    else
      record_failed_login(normalized, meta, user.id)
      _ = MglId.Metrics.emit("auth.login.failure")
      {:error, :invalid_credentials}
    end
  end

  def change_password(%User{} = user, current_password, new_password) do
    with :ok <- Security.check_rate_limit({:change_password_user, user.id}, 5, 600_000),
         true <- Credentials.valid_password?(user.id, current_password),
         :ok <- Passwords.validate(new_password),
         {:ok, hashes} <-
           Repo.transaction(fn ->
             with {:ok, _} <- Credentials.update_password(user.id, new_password),
                  {:ok, _count, hashes} <- Sessions.revoke_all_user_sessions_deferred(user.id),
                  {:ok, _} <- MglId.AuthorizedApplications.revoke_all_for_user(user.id) do
               _ =
                 Audit.log("auth.change_password", %{
                   actor_id: user.id,
                   resource_type: "user",
                   resource_id: user.id
                 })

               hashes
             else
               {:error, reason} -> Repo.rollback(reason)
             end
           end) do
      Sessions.broadcast_disconnects(hashes)
      :ok
    else
      false -> {:error, :invalid_credentials}
      {:error, :password_too_short} -> {:error, :invalid_password}
      {:error, :password_compromised} -> {:error, :invalid_password}
      other -> other
    end
  end

  def forgot_password(username_or_email, meta \\ %{}) do
    ip = meta[:ip_address] || "unknown"
    normalized = if is_binary(username_or_email), do: Username.normalize(username_or_email), else: ""

    # Always return :ok to prevent account enumeration while enforcing rate limits
    with :ok <- Security.check_rate_limit({:forgot_ip, ip}, 10, 600_000),
         :ok <- Security.check_rate_limit({:forgot_user, normalized}, 3, 900_000) do
      user =
        cond do
          is_binary(username_or_email) and String.contains?(username_or_email, "@") ->
            nil

          is_binary(username_or_email) ->
            Accounts.get_user_by_username(username_or_email)

          true ->
            nil
        end

      if user do
        _ = create_password_reset(user)
      end

      :ok
    else
      {:error, :rate_limited} -> :ok
    end
  end

  def reset_password(token, new_password, meta \\ %{}) when is_binary(token) do
    ip = meta[:ip_address] || "unknown"
    hash = Crypto.hash_token(token)
    now = DateTime.utc_now()

    with :ok <- Security.check_rate_limit({:reset_password_ip, ip}, 10, 600_000),
         :ok <- Passwords.validate(new_password),
         {:ok, hashes} <-
           Repo.transaction(fn ->
             # Atomically consume the reset token inside the transaction
             case Repo.one(
                    from t in PasswordResetToken,
                      where: t.token_hash == ^hash,
                      where: is_nil(t.used_at),
                      where: t.expires_at > ^now
                  ) do
               nil ->
                 Repo.rollback(:token_expired)

               %PasswordResetToken{} = reset ->
                 {updated, _} =
                   from(t in PasswordResetToken,
                     where: t.id == ^reset.id and is_nil(t.used_at) and t.expires_at > ^now
                   )
                   |> Repo.update_all(set: [used_at: now])

                 if updated != 1, do: Repo.rollback(:token_expired)

                 user = Accounts.get_user!(reset.user_id)

                 with {:ok, _} <- Credentials.update_password(user.id, new_password),
                      {:ok, _count, hashes} <-
                        Sessions.revoke_all_user_sessions_deferred(user.id),
                      {:ok, _} <- MglId.AuthorizedApplications.revoke_all_for_user(user.id) do
                   _ =
                     Audit.log("auth.reset_password", %{
                       actor_id: user.id,
                       resource_type: "user",
                       resource_id: user.id,
                       ip_address: meta[:ip_address]
                     })

                   hashes
                 else
                   {:error, reason} -> Repo.rollback(reason)
                 end
             end
           end) do
      Sessions.broadcast_disconnects(hashes)
      :ok
    else
      {:error, :password_too_short} -> {:error, :invalid_password}
      {:error, :password_compromised} -> {:error, :invalid_password}
      other -> other
    end
  end

  def request_email_verification(%User{} = user, email) do
    token = Crypto.generate_token()
    now = DateTime.utc_now()
    verify_url = build_public_url("/account/verify-email", %{token: token})

    {:ok, _} =
      %EmailVerificationToken{}
      |> EmailVerificationToken.changeset(%{
        user_id: user.id,
        token_hash: Crypto.hash_token(token),
        email_hash: Crypto.hmac(email),
        expires_at: DateTime.add(now, 24 * 3600, :second)
      })
      |> Repo.insert()

    %{
      to: email,
      subject: "Verify your email — Mgl ID",
      text_body: "Verify your email address by visiting:\n#{verify_url}\n\nToken: #{token}"
    }
    |> DeliverEmail.new()
    |> Oban.insert()

    {:ok, token}
  end

  def verify_email(token) when is_binary(token) do
    hash = Crypto.hash_token(String.trim(token))
    now = DateTime.utc_now()

    Repo.transaction(fn ->
      case Repo.one(
             from t in EmailVerificationToken,
               where: t.token_hash == ^hash,
               where: is_nil(t.used_at),
               where: t.expires_at > ^now
           ) do
        nil ->
          Repo.rollback(:token_expired)

        ev ->
          # Atomically mark token used to avoid concurrent double verification
          {updated, _} =
            from(t in EmailVerificationToken,
              where: t.id == ^ev.id and is_nil(t.used_at) and t.expires_at > ^now
            )
            |> Repo.update_all(set: [used_at: now])

          if updated != 1, do: Repo.rollback(:token_expired)

          contact =
            Repo.one(
              from c in MglId.Contacts.VerifiedContact,
                where: c.user_id == ^ev.user_id and c.value_hash == ^ev.email_hash
            )

          if contact do
            {:ok, email} = Crypto.decrypt(contact.value_encrypted)
            {:ok, _} = Contacts.mark_verified(ev.user_id, email)
          end

          user = Accounts.get_user!(ev.user_id)

          if user.trust_level == "basic" do
            user
            |> Ecto.Changeset.change(%{trust_level: "verified"})
            |> Repo.update!()
          end

          _ =
            Audit.log("auth.email.verify", %{
              actor_id: user.id,
              resource_type: "user",
              resource_id: user.id
            })

          :ok
      end
    end)
    |> case do
      {:ok, :ok} -> :ok
      {:error, reason} -> {:error, reason}
    end
  end

  def verify_email(_), do: {:error, :token_expired}

  def create_password_reset(%User{} = user) do
    token = Crypto.generate_token()
    now = DateTime.utc_now()
    reset_url = build_public_url("/password/reset", %{token: token})

    {:ok, _} =
      %PasswordResetToken{}
      |> PasswordResetToken.changeset(%{
        user_id: user.id,
        token_hash: Crypto.hash_token(token),
        expires_at: DateTime.add(now, 3600, :second)
      })
      |> Repo.insert()

    email = Contacts.get_primary_email(user.id)

    if email do
      %{
        to: email,
        subject: "Reset your password — Mgl ID",
        text_body: "Reset your password by visiting:\n#{reset_url}\n\nToken: #{token}"
      }
      |> DeliverEmail.new()
      |> Oban.insert()
    end

    {:ok, token}
  end

  defp build_public_url(path, query_params) do
    base = String.trim_trailing(MglIdWeb.Endpoint.url(), "/")
    "#{base}#{path}?#{URI.encode_query(query_params)}"
  end

  defp record_failed_login(normalized, meta, user_id \\ nil) do
    Security.record_login_attempt(%{
      username_normalized: normalized,
      ip_address: meta[:ip_address],
      user_agent: meta[:user_agent],
      success: false
    })

    Security.record_event("auth.login.failure", %{
      user_id: user_id,
      ip_address: meta[:ip_address],
      metadata: %{username_normalized: normalized}
    })
  end

  defp optional_email(attrs) do
    case Map.get(attrs, "email") || Map.get(attrs, :email) do
      email when is_binary(email) and email != "" -> String.trim(email) |> String.downcase()
      _ -> nil
    end
  end

  defp maybe_require_email(nil) do
    if Application.get_env(:mgl_id, :registration_require_email, false) do
      {:error, :email_required}
    else
      :ok
    end
  end

  defp maybe_require_email(_), do: :ok

  defp maybe_check_email_taken(nil), do: :ok

  defp maybe_check_email_taken(email) do
    if Contacts.email_taken?(email), do: {:error, :email_taken}, else: :ok
  end

  defp present_or(value, fallback) when is_binary(value) do
    case String.trim(value) do
      "" -> fallback
      trimmed -> trimmed
    end
  end

  defp present_or(_, fallback), do: fallback
end
