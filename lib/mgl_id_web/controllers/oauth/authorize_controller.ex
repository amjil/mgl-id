defmodule MglIdWeb.Oauth.AuthorizeController do
  @behaviour Boruta.Oauth.AuthorizeApplication

  use MglIdWeb, :controller

  alias Boruta.Oauth.AuthorizationSuccess
  alias Boruta.Oauth.AuthorizeResponse
  alias Boruta.Oauth.Error
  alias Boruta.Oauth.ResourceOwner
  alias MglId.AuthorizedApplications
  alias MglId.Oauth.ResourceOwners
  alias MglIdWeb.UserAuth

  def oauth_module, do: Application.get_env(:mgl_id, :oauth_module, Boruta.Oauth)

  def authorize(%Plug.Conn{} = conn, _params) do
    conn = store_user_return_to(conn)
    resource_owner = get_resource_owner(conn)

    with {:unchanged, conn} <- prompt_redirection(conn),
         {:unchanged, conn} <- max_age_redirection(conn, resource_owner),
         {:unchanged, conn} <- login_redirection(conn) do
      # Validate client, redirect_uri, scopes, and PKCE before checking consent
      oauth_module().preauthorize(conn, resource_owner, __MODULE__)
    end
  end

  @impl Boruta.Oauth.AuthorizeApplication
  def preauthorize_success(conn, %AuthorizationSuccess{} = response) do
    resource_owner = get_resource_owner(conn)
    current_user = conn.assigns[:current_user]
    client = response.client
    scope = response.scope || ""
    redirect_uri = Map.get(response, :redirect_uri) || conn.query_params["redirect_uri"]
    state = Map.get(response, :state) || conn.query_params["state"]

    cond do
      current_user && current_user.status != "active" ->
        authorize_error(conn, %Error{
          status: :forbidden,
          error: :access_denied,
          error_description: "Account is pending review and cannot authorize applications yet."
        })

      is_nil(current_user) ->
        oauth_module().authorize(conn, resource_owner, __MODULE__)

      AuthorizedApplications.has_consent?(current_user.id, client.id, scope) ->
        oauth_module().authorize(conn, resource_owner, __MODULE__)

      conn.query_params["prompt"] == "none" ->
        redirect_with_oauth_error(conn, redirect_uri, "consent_required", state)

      true ->
        pending = %{
          "client_id" => client.id,
          "client_name" => client.name,
          "scope" => scope,
          "redirect_uri" => redirect_uri,
          "state" => state,
          "return_to" => current_path(conn)
        }

        conn
        |> put_session(:oauth_consent_pending, pending)
        |> redirect(to: ~p"/oauth/consent")
    end
  end

  @impl Boruta.Oauth.AuthorizeApplication
  def preauthorize_error(conn, %Error{} = error) do
    authorize_error(conn, error)
  end

  @impl Boruta.Oauth.AuthorizeApplication
  def authorize_success(conn, %AuthorizeResponse{} = response) do
    conn
    |> delete_session(:user_return_to)
    |> delete_session(:oauth_consent_pending)
    |> redirect(external: AuthorizeResponse.redirect_to_url(response))
  end

  @impl Boruta.Oauth.AuthorizeApplication
  def authorize_error(
        %Plug.Conn{} = conn,
        %Error{status: :unauthorized, error: :login_required} = error
      ) do
    redirect(conn, external: Error.redirect_to_url(error))
  end

  def authorize_error(%Plug.Conn{} = conn, %Error{
        status: :unauthorized,
        error: :invalid_resource_owner
      }) do
    redirect_to_login(conn)
  end

  def authorize_error(conn, %Error{format: format} = error) when not is_nil(format) do
    redirect(conn, external: Error.redirect_to_url(error))
  end

  def authorize_error(conn, %Error{
        status: status,
        error: error,
        error_description: error_description
      }) do
    esc = fn v ->
      v |> to_string() |> Phoenix.HTML.html_escape() |> Phoenix.HTML.safe_to_string()
    end

    body = """
    <!DOCTYPE html>
    <html lang="mn-Mong" dir="ltr">
      <head>
        <meta charset="utf-8" />
        <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
        <link rel="preload" href="#{~p"/fonts/OyunQaganTig.ttf"}" as="font" type="font/ttf" crossorigin />
        <link rel="stylesheet" href="#{~p"/assets/css/app.css"}" />
        <title>Mgl ID</title>
      </head>
      <body>
        <div class="mn-shell mn-shell--standalone">
          <aside class="mn-rail">
            <a class="mn-brand" href="#{~p"/"}">
              <span class="mn-brand-seal" aria-hidden="true">ᠮ</span>
              <span class="mn-brand-name">Mgl ID</span>
            </a>
          </aside>
          <main class="mn-surface">
            <div class="mn-surface-inner mn-columns">
              <article class="mn-doc">
                <h1 class="mn-h1 mn-text">ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠯ ᠦᠨ ᠠᠯᠳᠠᠭ᠎ᠠ</h1>
                <p class="mn-p mn-sideways">#{esc.(error)}</p>
                <p class="mn-p mn-sideways">#{esc.(error_description)}</p>
                <p class="mn-p mn-text"><a href="#{~p"/"}">ᠨᠢᠭᠤᠷ ᠬᠠᠭᠤᠳᠠᠰᠤ ᠳᠤ ᠪᠤᠴᠠᠬᠤ</a></p>
              </article>
            </div>
          </main>
        </div>
      </body>
    </html>
    """

    conn
    |> put_resp_content_type("text/html")
    |> send_resp(status, body)
  end

  def redirect_with_oauth_error(conn, redirect_uri, error_code, state)
      when is_binary(redirect_uri) do
    uri = URI.parse(redirect_uri)

    params =
      (uri.query || "")
      |> URI.decode_query()
      |> Map.put("error", error_code)
      |> then(fn q ->
        if is_binary(state) and state != "", do: Map.put(q, "state", state), else: q
      end)

    target = URI.to_string(%{uri | query: URI.encode_query(params)})
    redirect(conn, external: target)
  end

  def redirect_with_oauth_error(conn, _redirect_uri, _error_code, _state) do
    redirect(conn, to: ~p"/account")
  end

  defp store_user_return_to(conn) do
    uri = URI.parse(current_path(conn))

    cleaned_query =
      (uri.query || "")
      |> URI.decode_query()
      |> Map.drop(["prompt", "max_age"])
      |> case do
        empty when map_size(empty) == 0 -> nil
        params -> URI.encode_query(params)
      end

    put_session(conn, :user_return_to, URI.to_string(%{uri | query: cleaned_query}))
  end

  defp prompt_redirection(%Plug.Conn{query_params: %{"prompt" => "login"}} = conn) do
    log_out_user(conn)
  end

  defp prompt_redirection(%Plug.Conn{} = conn), do: {:unchanged, conn}

  defp max_age_redirection(
         %Plug.Conn{query_params: %{"max_age" => max_age}} = conn,
         %ResourceOwner{} = resource_owner
       ) do
    if login_expired?(resource_owner, max_age), do: log_out_user(conn), else: {:unchanged, conn}
  end

  defp max_age_redirection(%Plug.Conn{} = conn, _resource_owner), do: {:unchanged, conn}

  defp login_expired?(%ResourceOwner{last_login_at: nil}, _max_age), do: true

  defp login_expired?(%ResourceOwner{last_login_at: last_login_at}, max_age)
       when is_binary(max_age) do
    now = DateTime.utc_now() |> DateTime.to_unix()

    case Integer.parse(max_age) do
      {seconds, ""} when seconds >= 0 ->
        now - DateTime.to_unix(last_login_at) >= seconds

      _ ->
        false
    end
  end

  defp login_expired?(_, _), do: false

  defp login_redirection(%Plug.Conn{assigns: %{current_user: %_{}}} = conn) do
    {:unchanged, conn}
  end

  defp login_redirection(%Plug.Conn{query_params: %{"prompt" => "none"}} = conn) do
    {:unchanged, conn}
  end

  defp login_redirection(%Plug.Conn{} = conn), do: redirect_to_login(conn)

  defp get_resource_owner(conn) do
    case conn.assigns[:current_user] do
      nil -> %ResourceOwner{sub: nil}
      user -> ResourceOwners.to_resource_owner(user)
    end
  end

  defp redirect_to_login(conn) do
    redirect(conn, to: ~p"/login")
  end

  defp log_out_user(conn) do
    # Preserve return_to across session renewal so prompt=login/max_age resumes OAuth flow
    return_to = get_session(conn, :user_return_to)

    if session = conn.assigns[:current_session] do
      _ = MglId.Sessions.revoke_session(session)
    end

    conn
    |> UserAuth.log_out_user()
    |> put_session(:user_return_to, return_to)
    |> redirect(to: ~p"/login")
  end
end
