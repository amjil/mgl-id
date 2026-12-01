defmodule MglIdWeb.Account.PrivacyLive do
  use MglIdWeb, :live_view

  import MglIdWeb.AccountComponents
  import MglIdWeb.MnComponents

  alias MglId.Accounts

  @impl true
  def mount(_params, _session, socket) do
    {:ok, assign(socket, page_title: "ᠨᠢᠭᠤᠴᠠᠯᠠᠯ", message: nil)}
  end

  @impl true
  def handle_event("delete", %{"password" => password}, socket) do
    case Accounts.request_deletion(socket.assigns.current_user, password) do
      {:ok, user} ->
        {:noreply,
         socket
         |> assign(current_user: user)
         |> put_flash(:info, "ᠪᠦᠷᠢᠳᠬᠡᠯ ᠤᠰᠠᠳᠬᠠᠬᠤ ᠬᠦᠰᠡᠯᠲᠡ ᠢᠯᠡᠭᠡᠭᠳᠡᠪᠡ᠃")
         |> redirect(to: ~p"/login")}

      {:error, :invalid_credentials} ->
        {:noreply, assign(socket, message: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ ᠪᠠᠢᠨ᠎ᠠ᠃")}

      {:error, :rate_limited} ->
        {:noreply, assign(socket, message: "ᠬᠦᠰᠡᠯᠲᠡ ᠬᠡᠲᠦᠷᠡᠭᠰᠡᠨ ᠪᠠᠢᠨ᠎ᠠ᠃")}

      {:error, _} ->
        {:noreply, assign(socket, message: "ᠬᠦᠰᠡᠯᠲᠡ ᠢᠯᠡᠭᠡᠵᠦ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃")}
    end
  end

  @impl true
  def render(assigns) do
    ~H"""
    <.account_shell current_user={@current_user} active="privacy" flash={@flash}>
      <article class="mn-doc">
        <.mn_page_head kicker="Account" title="ᠨᠢᠭᠤᠴᠠᠯᠠᠯ">
          <p class="mn-lead mn-text">
            ᠪᠦᠷᠢᠳᠬᠡᠯ ᠤᠰᠠᠳᠬᠠᠬᠤ ᠬᠦᠰᠡᠯᠲᠡ ᠢᠯᠡᠭᠡᠬᠦ᠃ ᠢᠩᠭᠢᠭᠰᠡᠨ᠎ᠢᠶᠡᠷ ᠪᠦᠷᠢᠳᠬᠡᠯ ᠰᠢᠭᠤᠳ ᠤᠰᠠᠳᠬᠠᠭᠳᠠᠬᠤ ᠦᠭᠡᠢ ᠬᠠᠷᠢᠨ ᠤᠷᠢᠳᠴᠢᠯᠠᠨ ᠬᠢᠨᠠᠨ ᠰᠢᠯᠭᠠᠬᠤ ᠦᠢᠯᠡ ᠶᠠᠪᠤᠴᠠ ᠡᠬᠢᠯᠡᠬᠦ ᠪᠣᠯᠤᠨ᠎ᠠ᠃
          </p>
        </.mn_page_head>
        <form phx-submit="delete" class="mn-form">
          <label class="mn-field">
            <span class="mn-text">ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ</span>
            <input
              class="mn-input mn-input-latin"
              type="password"
              name="password"
              required
              autocomplete="current-password"
            />
          </label>
          <button
            type="submit"
            data-confirm="ᠪᠦᠷᠢᠳᠬᠡᠯ ᠤᠰᠠᠳᠬᠠᠬᠤ ᠬᠦᠰᠡᠯᠲᠡ ᠢᠯᠡᠭᠡᠬᠦ ᠦᠦ？"
            class="mn-text btn btn-ghost"
          >
            ᠪᠦᠷᠢᠳᠬᠡᠯ ᠤᠰᠠᠳᠬᠠᠬᠤ
          </button>
        </form>
        <%= if @message do %>
          <p class="mn-p mn-text">{@message}</p>
        <% end %>
      </article>
    </.account_shell>
    """
  end
end
