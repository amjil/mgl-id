defmodule MglIdWeb.Plugs.ApiCsrfProtectionTest do
  use MglIdWeb.ConnCase, async: false

  alias MglId.Fixtures

  setup do
    previous = Application.get_env(:mgl_id, :api_csrf_protection)
    Application.put_env(:mgl_id, :api_csrf_protection, true)

    on_exit(fn ->
      Application.put_env(:mgl_id, :api_csrf_protection, previous)
    end)

    username = Fixtures.unique_username()
    password = Fixtures.valid_password()
    {:ok, _} = Fixtures.register_user(%{username: username, password: password})

    {:ok, username: username, password: password}
  end

  test "rejects state-changing API request without CSRF token", %{
    conn: conn,
    username: username,
    password: password
  } do
    # Phoenix.ConnTest.build_conn/0 sets plug_skip_csrf_protection; clear it for this check.
    conn =
      conn
      |> Map.update!(:private, &Map.delete(&1, :plug_skip_csrf_protection))
      |> init_test_session(%{})
      |> put_req_header("content-type", "application/json")
      |> put_req_header("origin", MglIdWeb.Endpoint.url())
      |> put_req_header("sec-fetch-site", "same-origin")
      |> post(~p"/api/v1/auth/login", %{username: username, password: password})

    assert json_response(conn, 403)["error"]["code"] == "FORBIDDEN"
  end

  test "rejects cross-site Sec-Fetch-Site", %{conn: conn, username: username, password: password} do
    conn =
      conn
      |> init_test_session(%{})
      |> put_req_header("content-type", "application/json")
      |> put_req_header("origin", MglIdWeb.Endpoint.url())
      |> put_req_header("sec-fetch-site", "same-site")
      |> put_req_header("x-csrf-token", "dummy")
      |> post(~p"/api/v1/auth/login", %{username: username, password: password})

    assert json_response(conn, 403)["error"]["code"] == "FORBIDDEN"
  end

  test "rejects mismatched Origin", %{conn: conn, username: username, password: password} do
    conn =
      conn
      |> init_test_session(%{})
      |> put_req_header("content-type", "application/json")
      |> put_req_header("origin", "https://evil.example")
      |> put_req_header("sec-fetch-site", "same-origin")
      |> put_req_header("x-csrf-token", "dummy")
      |> post(~p"/api/v1/auth/login", %{username: username, password: password})

    assert json_response(conn, 403)["error"]["code"] == "FORBIDDEN"
  end
end
