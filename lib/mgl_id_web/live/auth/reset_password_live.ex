defmodule MglIdWeb.Auth.ResetPasswordLive do
  use MglIdWeb, :live_view

  import MglIdWeb.MnComponents

  alias MglId.Authentication

  @impl true
  def mount(params, _session, socket) do
    client_ip =
      if connected?(socket) do
        MglIdWeb.Plugs.TrustedProxyIp.from_connect_info(
          get_connect_info(socket, :peer_data),
          get_connect_info(socket, :x_headers)
        )
      else
        nil
      end

    {:ok,
     assign(socket,
       page_title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ",
       token: params["token"],
       client_ip: client_ip,
       done: false,
       error: nil
     )}
  end

  @impl true
  def handle_event("submit", %{"password" => password, "token" => token}, socket) do
    meta = %{ip_address: socket.assigns.client_ip}

    case Authentication.reset_password(token, password, meta) do
      :ok ->
        {:noreply, assign(socket, done: true, error: nil)}

      {:error, :rate_limited} ->
        {:noreply, assign(socket, error: "ᠬᠦᠰᠡᠯᠲᠡ ᠬᠡᠲᠦᠷᠡᠭᠰᠡᠨ ᠪᠠᠢᠨ᠎ᠠ")}

      {:error, _} ->
        {:noreply, assign(socket, error: "ᠬᠣᠯᠪᠤᠭᠠᠰᠤ ᠪᠤᠷᠤᠤ ᠪᠤᠶᠤ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠨᠢ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ")}
    end
  end

  @impl true
  def render(assigns) do
    ~H"""
    <.mn_shell title="Mgl ID" flash={@flash}>
      <article class="mn-doc">
        <.mn_page_head kicker="Mgl ID" title="ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ" />
        <%= if @done do %>
          <p class="mn-p mn-text">
            ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠭᠳᠡᠪᠡ᠃ <.link navigate={~p"/login"}>ᠨᠡᠪᠲᠡᠷᠡᠬᠦ</.link>
          </p>
        <% else %>
          <form phx-submit="submit" class="mn-form">
            <input type="hidden" name="token" value={@token} />
            <label class="mn-field">
              <span class="mn-text">ᠰᠢᠨ᠎ᠡ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ</span>
              <input
                class="mn-input mn-input-latin"
                type="password"
                name="password"
                required
                minlength="12"
                autocomplete="new-password"
              />
            </label>
            <%= if @error do %>
              <p class="mn-p mn-text text-error">{@error}</p>
            <% end %>
            <button type="submit" class="mn-text btn btn-primary">ᠬᠠᠳᠠᠭᠠᠯᠠᠬᠤ</button>
          </form>
        <% end %>
      </article>
    </.mn_shell>
    """
  end
end
