defmodule MglId.Oauth.Consent do
  use Ecto.Schema
  import Ecto.Changeset

  @primary_key {:id, :binary_id, autogenerate: true}
  @foreign_key_type :binary_id
  @timestamps_opts [type: :utc_datetime_usec]

  schema "oauth_consents" do
    field :client_id, :string
    field :scopes, {:array, :string}, default: []
    field :granted_at, :utc_datetime_usec
    belongs_to :user, MglId.Accounts.User

    timestamps()
  end

  def changeset(consent, attrs) do
    consent
    |> cast(attrs, [:user_id, :client_id, :scopes, :granted_at])
    |> validate_required([:user_id, :client_id, :scopes, :granted_at])
    |> unique_constraint([:user_id, :client_id])
  end
end
