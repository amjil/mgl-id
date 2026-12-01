defmodule MglIdWeb.Plugs.FetchCurrentUser do
  @moduledoc false
  import Plug.Conn

  alias MglId.Sessions

  @cookie "_mgl_id_session_token"

  def init(opts), do: opts

  def call(conn, _opts) do
    token = get_session(conn, :session_token) || conn.cookies[@cookie]

    case token && Sessions.get_user_by_session_token(token) do
      {user, session} ->
        conn
        |> assign(:current_user, user)
        |> assign(:current_session, session)
        |> put_session(:session_token, token)
        |> put_session(:live_socket_id, Sessions.live_socket_id(session))

      nil ->
        conn =
          if conn.cookies[@cookie] do
            delete_resp_cookie(conn, @cookie)
          else
            conn
          end

        conn
        |> assign(:current_user, nil)
        |> assign(:current_session, nil)
    end
  end

  def cookie_name, do: @cookie
end
