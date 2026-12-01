defmodule MglId.Repo.Migrations.P5IndexesAndJwksHistory do
  use Ecto.Migration

  def change do
    # Prevent duplicate primary contacts per (user_id, type)
    create unique_index(:verified_contacts, [:user_id, :type],
             where: "is_primary = true",
             name: :verified_contacts_user_type_primary_index
           )

    # Speed up recent registration count by IP in Registrations.evaluate_risk/1
    create index(:audit_logs, [:action, :ip_address, :inserted_at],
             name: :audit_logs_action_ip_inserted_at_index
           )

    # Speed up AuthorizedApplications queries by subject
    create_if_not_exists index(:oauth_tokens, [:sub], name: :oauth_tokens_sub_index)

    # Retain retired JWKS public keys during key-rotation overlap window
    create table(:jwks_retired_keys, primary_key: false) do
      add :id, :binary_id, primary_key: true
      add :kid, :string, size: 128, null: false
      add :client_id, :string, size: 64, null: false
      add :jwk, :map, null: false
      add :expires_at, :utc_datetime_usec, null: false

      timestamps(type: :utc_datetime_usec, updated_at: false)
    end

    create unique_index(:jwks_retired_keys, [:kid])
    create index(:jwks_retired_keys, [:expires_at])
  end
end
