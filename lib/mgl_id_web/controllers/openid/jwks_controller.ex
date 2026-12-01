defmodule MglIdWeb.Openid.JwksController do
  @behaviour Boruta.Openid.JwksApplication

  use MglIdWeb, :controller

  alias MglIdWeb.OpenidView

  def openid_module, do: Application.get_env(:mgl_id, :openid_module, Boruta.Openid)

  def jwks_index(conn, _params) do
    openid_module().jwks(conn, __MODULE__)
  end

  @impl Boruta.Openid.JwksApplication
  def jwk_list(conn, jwk_keys) do
    active_kids = MapSet.new(jwk_keys, &(&1["kid"] || &1[:kid]))

    retired =
      MglId.Ops.active_retired_jwks()
      |> Enum.reject(fn jwk -> MapSet.member?(active_kids, jwk["kid"]) end)

    conn
    |> put_view(OpenidView)
    |> render("jwks.json", jwk_keys: jwk_keys ++ retired)
  end
end
