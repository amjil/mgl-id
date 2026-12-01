defmodule MglIdWeb.Auth.VerifyEmailLive do
  use MglIdWeb, :live_view

  import MglIdWeb.MnComponents

  alias MglId.Authentication

  @impl true
  def mount(params, _session, socket) do
    {:ok,
     assign(socket,
       page_title: "ᠢᠮᠡᠯ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠭᠤᠯᠬᠤ",
       token: params["token"] || "",
       status: :pending,
       error: nil
     )}
  end

  @impl true
  def handle_event("confirm", %{"token" => token}, socket) do
    case Authentication.verify_email(token) do
      :ok ->
        {:noreply, assign(socket, status: :verified, error: nil)}

      {:error, _} ->
        {:noreply,
         assign(socket,
           status: :error,
           error: "ᠬᠣᠯᠪᠤᠭᠠᠰᠤ ᠪᠤᠷᠤᠤ ᠪᠤᠶᠤ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠨᠢ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ"
         )}
    end
  end

  @impl true
  def render(assigns) do
    ~H"""
    <.mn_shell title="Mgl ID" flash={@flash}>
      <article class="mn-doc">
        <.mn_page_head kicker="Mgl ID" title="ᠢᠮᠡᠯ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠭᠤᠯᠬᠤ" />
        <%= if @status == :verified do %>
          <p class="mn-p mn-text">
            ᠢᠮᠡᠯ ᠬᠠᠶᠢᠭ ᠠᠮᠵᠢᠯᠲᠠᠲᠠᠢ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠪᠠ᠃ <.link navigate={~p"/account"}>ᠮᠢᠨᠤ ᠪᠦᠷᠢᠳᠬᠡᠯ</.link>
          </p>
        <% else %>
          <form phx-submit="confirm" class="mn-form">
            <%= if @token == "" do %>
              <label class="mn-field">
                <span class="mn-text">ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋</span>
                <input class="mn-input mn-input-latin" type="text" name="token" required />
              </label>
            <% else %>
              <input type="hidden" name="token" value={@token} />
            <% end %>
            <%= if @error do %>
              <p class="mn-p mn-text text-error">{@error}</p>
            <% end %>
            <button type="submit" class="mn-text btn btn-primary">ᠪᠠᠲᠤᠯᠠᠬᠤ</button>
          </form>
        <% end %>
      </article>
    </.mn_shell>
    """
  end
end
