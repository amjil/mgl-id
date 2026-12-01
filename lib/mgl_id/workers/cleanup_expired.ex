defmodule MglId.Workers.CleanupExpired do
  @moduledoc """
  Periodic cleanup of expired sessions, one-time tokens, retired JWKS keys, and old login logs.
  """
  use Oban.Worker, queue: :default, max_attempts: 3

  import Ecto.Query

  alias MglId.AccountLinks.Initiation
  alias MglId.Authentication.{EmailVerificationToken, PasswordResetToken}
  alias MglId.Oauth.JwksRetiredKey
  alias MglId.Repo
  alias MglId.Security.LoginAttempt
  alias MglId.Sessions.Session

  @impl Oban.Worker
  def perform(%Oban.Job{}) do
    now = DateTime.utc_now()
    seven_days_ago = DateTime.add(now, -7 * 86_400, :second)
    ninety_days_ago = DateTime.add(now, -90 * 86_400, :second)

    # Prune expired or revoked sessions older than 7 days
    Repo.delete_all(
      from s in Session,
        where: s.expires_at < ^seven_days_ago or s.revoked_at < ^seven_days_ago
    )

    # Prune expired or consumed one-time tokens older than 7 days
    Repo.delete_all(
      from t in PasswordResetToken,
        where: t.expires_at < ^seven_days_ago or t.used_at < ^seven_days_ago
    )

    Repo.delete_all(
      from t in EmailVerificationToken,
        where: t.expires_at < ^seven_days_ago or t.used_at < ^seven_days_ago
    )

    Repo.delete_all(
      from i in Initiation,
        where: i.expires_at < ^seven_days_ago or i.consumed_at < ^seven_days_ago
    )

    # Prune retired JWKS keys past their overlap window
    Repo.delete_all(from k in JwksRetiredKey, where: k.expires_at < ^now)

    # Retain 90 days of login attempt history
    Repo.delete_all(from a in LoginAttempt, where: a.inserted_at < ^ninety_days_ago)

    :ok
  end
end
