defmodule MglId.Security.RateLimiter do
  @moduledoc """
  ETS-backed fixed-window rate limiter with periodic sweep to prevent memory growth.
  """
  use GenServer

  @table :mgl_id_rate_limits
  @sweep_interval_ms 60_000

  def start_link(opts \\ []) do
    GenServer.start_link(__MODULE__, opts, name: __MODULE__)
  end

  def check(bucket, limit, window_ms \\ 60_000) do
    ensure_table!()
    now = System.system_time(:millisecond)
    window_id = div(now, window_ms)
    key = {bucket, window_id}
    expires_at = (window_id + 1) * window_ms

    count = :ets.update_counter(@table, key, {2, 1}, {key, 0, expires_at})
    if count > limit, do: {:error, :rate_limited}, else: :ok
  end

  def reset! do
    ensure_table!()
    :ets.delete_all_objects(@table)
    :ok
  end

  def ensure_table! do
    case :ets.whereis(@table) do
      :undefined ->
        :ets.new(@table, [
          :named_table,
          :public,
          :set,
          read_concurrency: true,
          write_concurrency: true
        ])

      _ ->
        @table
    end
  rescue
    ArgumentError -> @table
  end

  @impl true
  def init(_opts) do
    ensure_table!()
    schedule_sweep()
    {:ok, %{}}
  end

  @impl true
  def handle_info(:sweep, state) do
    now = System.system_time(:millisecond)

    if :ets.whereis(@table) != :undefined do
      # Delete entries whose window expiration timestamp is in the past
      :ets.select_delete(@table, [{{:_, :_, :"$1"}, [{:<, :"$1", now}], [true]}])
    end

    schedule_sweep()
    {:noreply, state}
  end

  defp schedule_sweep do
    Process.send_after(self(), :sweep, @sweep_interval_ms)
  end
end
