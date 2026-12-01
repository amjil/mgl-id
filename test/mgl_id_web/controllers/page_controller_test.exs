defmodule MglIdWeb.PageControllerTest do
  use MglIdWeb.ConnCase

  test "GET /", %{conn: conn} do
    conn = get(conn, ~p"/")
    assert html_response(conn, 200) =~ "ᠨᠢᠭᠡᠳᠦᠮᠡᠯ ᠪᠦᠷᠢᠳᠬᠡᠯ"
  end
end
