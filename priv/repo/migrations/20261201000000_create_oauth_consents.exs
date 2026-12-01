defmodule MglId.Repo.Migrations.CreateOauthConsents do
  use Ecto.Migration

  def change do
    create table(:oauth_consents, primary_key: false) do
      add :id, :binary_id, primary_key: true
      add :user_id, references(:users, type: :binary_id, on_delete: :delete_all), null: false
      add :client_id, :string, size: 64, null: false
      add :scopes, {:array, :string}, null: false, default: []
      add :granted_at, :utc_datetime_usec, null: false

      timestamps(type: :utc_datetime_usec)
    end

    create unique_index(:oauth_consents, [:user_id, :client_id])
    create index(:oauth_consents, [:user_id])
  end
end
