defmodule MglIdWeb.Plugs.SecurityHeaders do
  @moduledoc """
  Hardened browser security headers for production traffic.
  """
  import Plug.Conn

  @oauth_form_paths ~w(/login /mfa /oauth/consent /oauth/authorize /openid/authorize)

  def init(opts), do: opts

  def call(conn, _opts) do
    conn
    |> put_resp_header("x-content-type-options", "nosniff")
    |> put_resp_header("x-frame-options", "DENY")
    |> put_resp_header("referrer-policy", "strict-origin-when-cross-origin")
    |> put_resp_header(
      "permissions-policy",
      "camera=(), microphone=(), geolocation=(), payment=()"
    )
    |> put_resp_header("cross-origin-opener-policy", "same-origin")
    |> put_csp()
  end

  defp put_csp(conn) do
    csp =
      [
        "default-src 'self'",
        "img-src 'self' data: https:",
        "font-src 'self' data:",
        "style-src 'self' 'unsafe-inline'",
        "script-src 'self'",
        "connect-src 'self' wss: https:",
        "frame-ancestors 'none'",
        "base-uri 'self'",
        form_action_directive(conn)
      ]
      |> Enum.join("; ")

    put_resp_header(conn, "content-security-policy", csp)
  end

  # Chromium and Safari enforce form-action across redirect chains triggered by form POSTs
  # (e.g. POST /oauth/consent -> 302 /oauth/authorize -> 302 client redirect_uri).
  defp form_action_directive(%Plug.Conn{request_path: path}) when path in @oauth_form_paths do
    origins = registered_client_origins()
    Enum.join(["form-action", "'self'" | origins], " ")
  end

  defp form_action_directive(_conn), do: "form-action 'self'"

  defp registered_client_origins do
    MglId.Clients.list_clients()
    |> Enum.flat_map(&(&1.redirect_uris || []))
    |> Enum.map(&extract_origin/1)
    |> Enum.reject(&is_nil/1)
    |> Enum.uniq()
  rescue
    _ -> []
  end

  defp extract_origin(uri_str) when is_binary(uri_str) do
    case URI.parse(uri_str) do
      %URI{scheme: scheme, host: host, port: port}
      when scheme in ["http", "https"] and is_binary(host) and host != "" ->
        default_port? =
          (scheme == "http" and port in [nil, 80]) or
            (scheme == "https" and port in [nil, 443])

        if default_port?, do: "#{scheme}://#{host}", else: "#{scheme}://#{host}:#{port}"

      _ ->
        nil
    end
  end

  defp extract_origin(_), do: nil
end
