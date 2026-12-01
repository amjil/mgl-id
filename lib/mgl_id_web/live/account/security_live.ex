defmodule MglIdWeb.Account.SecurityLive do
  use MglIdWeb, :live_view

  import MglIdWeb.AccountComponents
  import MglIdWeb.MnComponents

  alias MglId.{Authentication, Mfa}

  @impl true
  def mount(_params, _session, socket) do
    user = socket.assigns.current_user

    {:ok,
     socket
     |> assign(page_title: "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ")
     |> assign(mfa_enabled: Mfa.enabled?(user))
     |> assign(mfa_required: Mfa.required_for?(user))
     |> assign(mfa_uri: nil)
     |> assign(mfa_qr: nil)
     |> assign(password_message: nil)
     |> assign(mfa_message: nil)}
  end

  @impl true
  def handle_event("change_password", params, socket) do
    case Authentication.change_password(
           socket.assigns.current_user,
           params["current_password"],
           params["new_password"]
         ) do
      :ok ->
        {:noreply,
         assign(socket,
           password_message: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠣᠯᠢᠭᠳᠠᠪᠠ᠃ ᠳᠠᠬᠢᠨ ᠨᠡᠪᠲᠡᠷᠡᠭᠡᠷᠡᠢ᠃"
         )}

      {:error, _} ->
        {:noreply, assign(socket, password_message: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠣᠯᠢᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃")}
    end
  end

  def handle_event("mfa_setup", _params, socket) do
    {:ok, user, _secret, uri} = Mfa.begin_setup(socket.assigns.current_user)

    {:noreply,
     socket
     |> assign(current_user: user)
     |> assign(mfa_uri: uri)
     |> assign(mfa_qr: qr_data_uri(uri))
     |> assign(mfa_message: "ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠬᠡᠷᠡᠭᠯᠡᠭᠡ ᠪᠡᠷ ᠤᠩᠰᠢᠭᠤᠯᠵᠤ ᠺᠣᠳ᠋᠎ᠢ ᠪᠠᠲᠤᠯᠠᠭᠠᠷᠠᠢ᠃")}
  end

  def handle_event("mfa_confirm", %{"code" => code}, socket) do
    case Mfa.confirm_setup(socket.assigns.current_user, code) do
      {:ok, user} ->
        {:noreply,
         socket
         |> assign(current_user: user)
         |> assign(mfa_enabled: true)
         |> assign(mfa_uri: nil)
         |> assign(mfa_qr: nil)
         |> assign(mfa_message: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠨᠡᠭᠡᠭᠡᠭᠳᠡᠪᠡ᠃")}

      {:error, _} ->
        {:noreply, assign(socket, mfa_message: "ᠺᠣᠳ᠋ ᠪᠤᠷᠤᠤ ᠪᠠᠢᠨ᠎ᠠ᠃")}
    end
  end

  def handle_event("mfa_disable", %{"current_password" => password, "code" => code}, socket) do
    case Mfa.disable(socket.assigns.current_user, password, code) do
      {:ok, user} ->
        {:noreply,
         socket
         |> assign(current_user: user)
         |> assign(mfa_enabled: false)
         |> assign(mfa_uri: nil)
         |> assign(mfa_qr: nil)
         |> assign(mfa_message: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠬᠠᠭᠠᠭᠳᠠᠪᠠ᠃")}

      {:error, :mfa_required_for_role} ->
        {:noreply,
         assign(socket, mfa_message: "ᠤᠳᠤᠷᠢᠳᠤᠯᠭ᠎ᠠ᠎ᠶᠢᠨ ᠪᠦᠷᠢᠳᠬᠡᠯ ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠬᠠᠭᠠᠵᠤ ᠪᠣᠯᠬᠤ ᠦᠭᠡᠢ᠃")}

      {:error, :invalid_credentials} ->
        {:noreply, assign(socket, mfa_message: "ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ ᠪᠠᠢᠨ᠎ᠠ᠃")}

      {:error, _} ->
        {:noreply, assign(socket, mfa_message: "ᠺᠣᠳ᠋ ᠪᠤᠷᠤᠤ ᠪᠠᠢᠨ᠎ᠠ᠃")}
    end
  end

  defp qr_data_uri(uri) when is_binary(uri) do
    png =
      uri
      |> EQRCode.encode()
      |> EQRCode.png(width: 240)

    "data:image/png;base64," <> Base.encode64(png)
  end

  @impl true
  def render(assigns) do
    ~H"""
    <.account_shell current_user={@current_user} active="security" flash={@flash}>
      <article class="mn-doc">
        <.mn_page_head kicker="Account" title="ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ" />

        <h2 class="mn-h2 mn-text">ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠣᠯᠢᠬᠤ</h2>
        <form phx-submit="change_password" class="mn-form">
          <label class="mn-field">
            <span class="mn-text">ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ</span>
            <input class="mn-input mn-input-latin" type="password" name="current_password" required />
          </label>
          <label class="mn-field">
            <span class="mn-text">ᠰᠢᠨ᠎ᠡ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ</span>
            <input
              class="mn-input mn-input-latin"
              type="password"
              name="new_password"
              required
              minlength="12"
            />
          </label>
          <button type="submit" class="mn-text btn btn-primary">ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ</button>
        </form>
        <%= if @password_message do %>
          <p class="mn-p mn-text">{@password_message}</p>
        <% end %>

        <hr class="mn-hr" />

        <h2 class="mn-h2 mn-text">ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ</h2>
        <%= if @mfa_enabled do %>
          <p class="mn-p mn-text">ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠨᠡᠭᠡᠭᠡᠯᠲᠡᠲᠡᠢ ᠪᠠᠢᠨ᠎ᠠ᠃</p>
          <%= if @mfa_required do %>
            <p class="mn-p mn-text">
              ᠤᠳᠤᠷᠢᠳᠤᠯᠭ᠎ᠠ᠎ᠶᠢᠨ ᠡᠷᠬᠡᠲᠡᠢ ᠪᠦᠷᠢᠳᠬᠡᠯ ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢ ᠥᠪᠡᠷ᠎ᠢᠶᠡᠨ ᠬᠠᠭᠠᠵᠤ ᠪᠣᠯᠬᠤ ᠦᠭᠡᠢ᠃
            </p>
          <% else %>
            <form phx-submit="mfa_disable" class="mn-form">
              <label class="mn-field">
                <span class="mn-text">ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ</span>
                <input
                  class="mn-input mn-input-latin"
                  type="password"
                  name="current_password"
                  required
                  autocomplete="current-password"
                />
              </label>
              <label class="mn-field">
                <span class="mn-text">ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋</span>
                <input
                  class="mn-input mn-input-latin"
                  type="text"
                  name="code"
                  inputmode="numeric"
                  placeholder="123456"
                  required
                  autocomplete="one-time-code"
                />
              </label>
              <button type="submit" class="mn-text btn btn-ghost">ᠬᠠᠭᠠᠬᠤ</button>
            </form>
          <% end %>
        <% else %>
          <button phx-click="mfa_setup" class="mn-text btn btn-primary">ᠲᠣᠬᠢᠷᠠᠭᠤᠯᠬᠤ</button>
          <%= if @mfa_uri do %>
            <div class="mn-qr">
              <img src={@mfa_qr} width="240" height="240" alt="MFA QR" />
            </div>
            <%!-- Keep otpauth URI readable for copy/paste fallback --%>
            <p class="mn-p mn-sideways">{@mfa_uri}</p>
            <form phx-submit="mfa_confirm" class="mn-form">
              <label class="mn-field">
                <span class="mn-text">ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋</span>
                <input
                  class="mn-input mn-input-latin"
                  type="text"
                  name="code"
                  inputmode="numeric"
                  placeholder="123456"
                  required
                  autocomplete="one-time-code"
                />
              </label>
              <button type="submit" class="mn-text btn btn-primary">ᠪᠠᠲᠤᠯᠠᠬᠤ</button>
            </form>
          <% end %>
        <% end %>
        <%= if @mfa_message do %>
          <p class="mn-p mn-text">{@mfa_message}</p>
        <% end %>
      </article>
    </.account_shell>
    """
  end
end
