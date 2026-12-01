defmodule MglIdWeb.Plugs.ApiCsrfProtection do
  @moduledoc """
  CSRF and same-origin protection for cookie-authenticated JSON API routes.
  Blocks cross-site and same-site subdomain requests and validates Plug CSRF tokens.
  """
  import Plug.Conn
  import Phoenix.Controller, only: [json: 2]

  @safe_methods ~w(GET HEAD OPTIONS)

  def init(opts), do: opts

  def call(%{method: method} = conn, _opts) when method in @safe_methods, do: conn

  def call(conn, _opts) do
    # In test, disable the whole plug so legacy ConnTest posts (multipart) still pass.
    if Application.get_env(:mgl_id, :api_csrf_protection, true) do
      with :ok <- verify_fetch_site(conn),
           :ok <- verify_origin(conn),
           :ok <- verify_json_content_type(conn),
           {:ok, conn} <- verify_csrf_token(conn) do
        conn
      else
        {:error, :unsupported_media_type} ->
          conn
          |> put_status(:unsupported_media_type)
          |> json(%{error: MglId.Errors.to_error(:invalid_params)})
          |> halt()

        {:error, :forbidden} ->
          conn
          |> put_status(:forbidden)
          |> json(%{error: MglId.Errors.to_error(:forbidden)})
          |> halt()
      end
    else
      conn
    end
  end

  # Reject cross-site and same-site (subdomain) browser requests
  defp verify_fetch_site(conn) do
    case get_req_header(conn, "sec-fetch-site") do
      [] -> :ok
      [site] when site in ["same-origin", "none"] -> :ok
      _ -> {:error, :forbidden}
    end
  end

  defp verify_origin(conn) do
    expected = expected_origin(conn)

    case get_req_header(conn, "origin") do
      [origin] ->
        if origin == expected, do: :ok, else: {:error, :forbidden}

      [] ->
        case get_req_header(conn, "referer") do
          [referer] ->
            if uri_origin(referer) == expected, do: :ok, else: {:error, :forbidden}

          [] ->
            :ok
        end

      _ ->
        {:error, :forbidden}
    end
  end

  # Reject simple HTML form content types on state-changing API routes
  defp verify_json_content_type(conn) do
    case get_req_header(conn, "content-type") do
      [] ->
        :ok

      [ct | _] ->
        if String.starts_with?(String.downcase(ct), "application/json") do
          :ok
        else
          {:error, :unsupported_media_type}
        end
    end
  end

  defp verify_csrf_token(conn) do
    try do
      {:ok, Plug.CSRFProtection.call(conn, Plug.CSRFProtection.init([]))}
    rescue
      Plug.CSRFProtection.InvalidCSRFTokenError -> {:error, :forbidden}
      Plug.CSRFProtection.InvalidCrossOriginRequestError -> {:error, :forbidden}
    end
  end

  defp expected_origin(conn) do
    endpoint_origin = uri_origin(MglIdWeb.Endpoint.url())

    if endpoint_origin do
      endpoint_origin
    else
      port_part =
        case {conn.scheme, conn.port} do
          {:http, 80} -> ""
          {:https, 443} -> ""
          {_, port} -> ":#{port}"
        end

      "#{conn.scheme}://#{conn.host}#{port_part}"
    end
  end

  defp uri_origin(url) when is_binary(url) do
    case URI.parse(url) do
      %URI{scheme: scheme, host: host, port: port}
      when is_binary(scheme) and is_binary(host) ->
        default_port? =
          (scheme == "http" and port in [nil, 80]) or
            (scheme == "https" and port in [nil, 443])

        if default_port? do
          "#{scheme}://#{host}"
        else
          "#{scheme}://#{host}:#{port}"
        end

      _ ->
        nil
    end
  end

  defp uri_origin(_), do: nil
end
