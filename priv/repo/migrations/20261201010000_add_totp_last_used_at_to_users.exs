defmodule MglId.Repo.Migrations.AddTotpLastUsedAtToUsers do
  use Ecto.Migration

  def change do
    alter table(:users) do
      add :totp_last_used_at, :utc_datetime_usec
    end
  end
end
