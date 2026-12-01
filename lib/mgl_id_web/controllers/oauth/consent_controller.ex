defmodule MglIdWeb.Oauth.ConsentController do
  use MglIdWeb, :controller

  alias MglId.AuthorizedApplications
  alias MglIdWeb.Oauth.AuthorizeController

  plug MglIdWeb.Plugs.RequireAuthenticated

  def new(conn, _params) do
    case get_session(conn, :oauth_consent_pending) do
      %{"client_id" => client_id, "scope" => scope} = pending ->
        render(conn, :new,
          page_title: "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠬᠦ",
          client_name: pending["client_name"] || client_id,
          scopes: String.split(scope || "", " ", trim: true)
        )

      _ ->
        conn
        |> put_flash(:error, "ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠯ᠎ᠦᠨ ᠬᠦᠰᠡᠯᠲᠡ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ")
        |> redirect(to: ~p"/account")
    end
  end

  def create(conn, %{"decision" => "allow"}) do
    case get_session(conn, :oauth_consent_pending) do
      %{"client_id" => client_id, "scope" => scope, "return_to" => return_to} ->
        {:ok, _} =
          AuthorizedApplications.grant_consent(
            conn.assigns.current_user.id,
            client_id,
            scope || ""
          )

        conn
        |> delete_session(:oauth_consent_pending)
        |> redirect(to: return_to)

      _ ->
        conn
        |> put_flash(:error, "ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠯ᠎ᠦᠨ ᠬᠦᠰᠡᠯᠲᠡ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ")
        |> redirect(to: ~p"/account")
    end
  end

  def create(conn, _params) do
    pending = get_session(conn, :oauth_consent_pending)
    conn = delete_session(conn, :oauth_consent_pending)

    case pending do
      %{"redirect_uri" => redirect_uri} when is_binary(redirect_uri) ->
        AuthorizeController.redirect_with_oauth_error(
          conn,
          redirect_uri,
          "access_denied",
          pending["state"]
        )

      _ ->
        conn
        |> put_flash(:error, "ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠯ ᠲᠠᠲᠠᠭᠠᠯᠵᠠᠭᠳᠠᠪᠠ")
        |> redirect(to: ~p"/account")
    end
  end
end

defmodule MglIdWeb.Oauth.ConsentHTML do
  use MglIdWeb, :html

  import MglIdWeb.MnComponents

  embed_templates "consent_html/*"

  def scope_label("openid"), do: "ᠨᠡᠪᠲᠡᠷᠡᠯᠲᠡ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ"
  def scope_label("profile"), do: "ᠨᠡᠢᠲᠡ ᠮᠡᠳᠡᠭᠡᠯᠡᠯ ᠢ ᠦᠵᠡᠬᠦ"
  def scope_label("email"), do: "ᠢᠮᠡᠯ ᠬᠠᠶᠢᠭ ᠢ ᠦᠵᠡᠬᠦ"
  def scope_label("offline_access"), do: "ᠳᠠᠬᠢᠨ ᠨᠡᠪᠲᠡᠷᠡᠬᠦ ᠡᠷᠬᠡ"
  def scope_label(scope) when is_binary(scope), do: scope
  def scope_label(_), do: ""
end
