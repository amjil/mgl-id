defmodule MglId.Accounts do
  @moduledoc """
  Users: create, profile updates, and account status transitions.
  """

  import Ecto.Query

  alias MglId.Accounts.{User, Username, UsernameReservation}
  alias MglId.Repo

  def get_user(id), do: Repo.get(User, id)

  def get_user!(id), do: Repo.get!(User, id)

  def get_user_by_username(username) when is_binary(username) do
    normalized = Username.normalize(username)

    Repo.one(
      from u in User,
        where: u.username_normalized == ^normalized and is_nil(u.deleted_at)
    )
  end

  def create_user(attrs) do
    %User{}
    |> User.registration_changeset(attrs)
    |> Repo.insert()
  end

  def update_profile(%User{} = user, attrs) do
    user
    |> User.profile_changeset(attrs)
    |> Repo.update()
  end

  def change_status(%User{} = user, status) do
    result =
      Repo.transaction(fn ->
        case user |> User.status_changeset(status) |> Repo.update() do
          {:ok, updated} ->
            hashes =
              unless User.can_authenticate?(updated) do
                {:ok, _count, hashes} =
                  MglId.Sessions.revoke_all_user_sessions_deferred(updated.id)

                {:ok, _} = MglId.AuthorizedApplications.revoke_all_for_user(updated.id)
                hashes
              else
                []
              end

            {updated, hashes}

          {:error, changeset} ->
            Repo.rollback(changeset)
        end
      end)

    case result do
      {:ok, {updated, hashes}} ->
        MglId.Sessions.broadcast_disconnects(hashes)
        {:ok, updated}

      error ->
        error
    end
  end

  def set_review_status(%User{} = user, status) do
    user
    |> User.review_status_changeset(status)
    |> Repo.update()
  end

  def request_deletion(%User{} = user, password) when is_binary(password) do
    with :ok <- MglId.Security.check_rate_limit({:account_delete_user, user.id}, 5, 600_000),
         true <- MglId.Credentials.valid_password?(user.id, password),
         {:ok, updated} <- change_status(user, "deletion_pending") do
      _ =
        MglId.Audit.log("account.deletion.requested", %{
          actor_id: updated.id,
          resource_type: "user",
          resource_id: updated.id
        })

      {:ok, updated}
    else
      false -> {:error, :invalid_credentials}
      {:error, _} = err -> err
    end
  end

  def request_deletion(%User{}, _), do: {:error, :invalid_credentials}

  def touch_last_login(%User{} = user) do
    user
    |> Ecto.Changeset.change(%{last_login_at: DateTime.utc_now()})
    |> Repo.update()
  end

  def reserve_username(normalized, reason, user_id \\ nil) do
    %UsernameReservation{}
    |> UsernameReservation.changeset(%{
      username_normalized: normalized,
      reason: reason,
      user_id: user_id
    })
    |> Repo.insert(on_conflict: :nothing, conflict_target: [:username_normalized])
  end

  def list_users(opts \\ []) do
    q = Keyword.get(opts, :q, "") |> to_string() |> String.trim()
    status = Keyword.get(opts, :status)

    query =
      from u in User, where: is_nil(u.deleted_at), order_by: [desc: u.inserted_at], limit: 100

    query =
      if q != "" do
        escaped = escape_like(String.downcase(q))
        pattern = "%#{escaped}%"

        from u in query,
          where:
            fragment("? LIKE ? ESCAPE '\\'", u.username_normalized, ^pattern) or
              fragment("lower(?) LIKE ? ESCAPE '\\'", u.display_name, ^pattern)
      else
        query
      end

    query =
      if status in User.statuses() do
        from u in query, where: u.status == ^status
      else
        query
      end

    Repo.all(query)
  end

  def list_login_attempts(user_id, limit \\ 20) do
    user = get_user!(user_id)
    normalized = user.username_normalized

    Repo.all(
      from a in MglId.Security.LoginAttempt,
        where: a.username_normalized == ^normalized,
        order_by: [desc: a.inserted_at],
        limit: ^limit
    )
  end

  def username_available?(normalized) when is_binary(normalized) do
    # Do not filter by deleted_at: deleted usernames stay permanently claimed to prevent impersonation
    user_taken? =
      Repo.exists?(
        from u in User,
          where: u.username_normalized == ^normalized
      )

    reserved? =
      Repo.exists?(
        from r in UsernameReservation,
          where: r.username_normalized == ^normalized,
          where: is_nil(r.expires_at) or r.expires_at > ^DateTime.utc_now()
      )

    not user_taken? and not reserved?
  end

  defp escape_like(str) do
    str
    |> String.replace("\\", "\\\\")
    |> String.replace("%", "\\%")
    |> String.replace("_", "\\_")
  end
end
