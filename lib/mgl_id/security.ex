defmodule MglId.Security do
  @moduledoc """
  Rate limiting, login attempts, and security events.
  """

  import Ecto.Query

  alias MglId.Repo
  alias MglId.Security.{LoginAttempt, RateLimiter, SecurityEvent}

  def ensure_ets!, do: RateLimiter.ensure_table!()

  @doc "Clear rate-limit buckets (tests)."
  def reset_rate_limits!, do: RateLimiter.reset!()

  @doc """
  Fixed-window rate limit backed by supervised ETS table.
  Returns `:ok` or `{:error, :rate_limited}`.
  """
  def check_rate_limit(bucket, limit, window_ms \\ 60_000) do
    RateLimiter.check(bucket, limit, window_ms)
  end

  def record_login_attempt(attrs) do
    %LoginAttempt{}
    |> LoginAttempt.changeset(attrs)
    |> Repo.insert()
  end

  def record_event(event_type, attrs \\ %{}) do
    %SecurityEvent{}
    |> SecurityEvent.changeset(
      Map.merge(attrs, %{event_type: event_type, metadata: Map.get(attrs, :metadata, %{})})
    )
    |> Repo.insert()
  end

  def recent_registration_count(ip_address, minutes \\ 60) do
    since = DateTime.add(DateTime.utc_now(), -minutes * 60, :second)

    # Approximate using audit logs for register success from same IP
    from(a in MglId.Audit.AuditLog,
      where: a.action == "auth.register.success",
      where: a.ip_address == ^ip_address,
      where: a.inserted_at > ^since
    )
    |> Repo.aggregate(:count, :id)
  end

  def recent_failed_logins(username_normalized, minutes \\ 15) do
    since = DateTime.add(DateTime.utc_now(), -minutes * 60, :second)

    from(a in LoginAttempt,
      where: a.username_normalized == ^username_normalized,
      where: a.success == false,
      where: a.inserted_at > ^since
    )
    |> Repo.aggregate(:count, :id)
  end
end
