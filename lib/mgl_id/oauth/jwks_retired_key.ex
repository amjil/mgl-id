defmodule MglId.Oauth.JwksRetiredKey do
  use Ecto.Schema
  import Ecto.Changeset

  @primary_key {:id, :binary_id, autogenerate: true}
  @foreign_key_type :binary_id
  @timestamps_opts [type: :utc_datetime_usec]

  schema "jwks_retired_keys" do
    field :kid, :string
    field :client_id, :string
    field :jwk, :map
    field :expires_at, :utc_datetime_usec

    timestamps(updated_at: false)
  end

  def changeset(record, attrs) do
    record
    |> cast(attrs, [:kid, :client_id, :jwk, :expires_at])
    |> validate_required([:kid, :client_id, :jwk, :expires_at])
    |> unique_constraint(:kid)
  end
end
