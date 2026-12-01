defmodule MglIdWeb.MfaController do
  use MglIdWeb, :controller

  alias MglId.Mfa

  plug MglIdWeb.Plugs.RequireAuthenticated

  def new(conn, _params) do
    user = conn.assigns.current_user

    cond do
      not Mfa.required_for?(user) ->
        redirect(conn, to: ~p"/account")

      not Mfa.enabled?(user) ->
        conn
        |> put_flash(:error, "ᠤᠳᠤᠷᠢᠳᠤᠯᠭ᠎ᠠ ᠬᠡᠷᠡᠭᠯᠡᠬᠦ ᠡᠴᠡ ᠡᠮᠦᠨ᠎ᠡ ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠲᠣᠬᠢᠷᠠᠭᠤᠯᠤᠭᠠᠷᠠᠢ")
        |> redirect(to: ~p"/account/security")

      true ->
        render(conn, :new, page_title: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ")
    end
  end

  def create(conn, %{"code" => code}) do
    user = conn.assigns.current_user
    meta = %{ip_address: conn.remote_ip && :inet.ntoa(conn.remote_ip) |> to_string()}

    case Mfa.verify(user, code, meta) do
      :ok ->
        return_to = get_session(conn, :mfa_return_to) || ~p"/admin"

        conn
        |> put_session(:mfa_ok, true)
        |> delete_session(:mfa_return_to)
        |> redirect(to: return_to)

      {:error, :rate_limited} ->
        conn
        |> put_flash(:error, "ᠬᠦᠰᠡᠯᠲᠡ ᠬᠡᠲᠦᠷᠡᠭᠰᠡᠨ ᠪᠠᠢᠨ᠎ᠠ")
        |> redirect(to: ~p"/mfa")

      {:error, _} ->
        conn
        |> put_flash(:error, "ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋ ᠪᠤᠷᠤᠤ")
        |> redirect(to: ~p"/mfa")
    end
  end
end

defmodule MglIdWeb.MfaHTML do
  use MglIdWeb, :html
  import MglIdWeb.MnComponents

  embed_templates "mfa_html/*"
end
