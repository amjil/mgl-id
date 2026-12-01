defmodule MglIdWeb.Auth.ForgotPasswordLive do
  use MglIdWeb, :live_view

  import MglIdWeb.MnComponents

  alias MglId.Authentication

  @impl true
  def mount(_params, _session, socket) do
    client_ip =
      if connected?(socket) do
        MglIdWeb.Plugs.TrustedProxyIp.from_connect_info(
          get_connect_info(socket, :peer_data),
          get_connect_info(socket, :x_headers)
        )
      else
        nil
      end

    {:ok, assign(socket, page_title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠡᠷᠭᠡᠭᠡᠬᠦ", sent: false, client_ip: client_ip)}
  end

  @impl true
  def handle_event("submit", %{"username" => username}, socket) do
    meta = %{ip_address: socket.assigns.client_ip}
    _ = Authentication.forgot_password(username, meta)
    {:noreply, assign(socket, sent: true)}
  end

  @impl true
  def render(assigns) do
    ~H"""
    <.mn_shell title="Mgl ID" flash={@flash}>
      <article class="mn-doc">
        <.mn_page_head kicker="Mgl ID" title="ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠡᠨ ᠮᠠᠷᠲᠠᠪᠠ ᠤᠤ？" />
        <%= if @sent do %>
          <p class="mn-p mn-text">
            ᠪᠦᠷᠢᠳᠬᠡᠯ ᠪᠤᠢ ᠪᠤᠯ ᠰᠡᠷᠭᠡᠭᠡᠬᠦ ᠢᠮᠡᠯ ᠢᠯᠡᠭᠡᠪᠡ᠃
          </p>
        <% else %>
          <form phx-submit="submit" class="mn-form">
            <label class="mn-field">
              <span class="mn-text">ᠬᠡᠷᠡᠭᠯᠡᠭᠴᠢ᠎ᠶᠢᠨ ᠨᠡᠷ᠎ᠡ</span>
              <input class="mn-input mn-input-latin" type="text" name="username" required />
            </label>
            <button type="submit" class="mn-text btn btn-primary">ᠢᠯᠡᠭᠡᠬᠦ</button>
          </form>
        <% end %>
        <p class="mn-p mn-text">
          <.link navigate={~p"/login"}>ᠨᠡᠪᠲᠡᠷᠡᠬᠦ ᠨᠢᠭᠤᠷ᠎ᠲᠤ ᠪᠤᠴᠠᠬᠤ</.link>
        </p>
      </article>
    </.mn_shell>
    """
  end
end
