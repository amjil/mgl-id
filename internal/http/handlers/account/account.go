package account

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/domain/accountlink"
	"github.com/amjil/mgl-id/internal/domain/mfa"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/amjil/mgl-id/internal/domain/session"
	mw "github.com/amjil/mgl-id/internal/http/middleware"
	"github.com/amjil/mgl-id/internal/http/web"
	"github.com/amjil/mgl-id/internal/mail"
	"github.com/amjil/mgl-id/internal/security/ratelimit"
	"github.com/amjil/mgl-id/internal/worker"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	qrcode "github.com/skip2/go-qrcode"
)

type Handler struct {
	Accounts *account.Service
	Sessions *session.Service
	MFA      *mfa.Service
	Consents *oauth.ConsentRepo
	LinkSvc  *accountlink.Service
	Mail     mail.Mailer
	Jobs     worker.MailQueue
	Issuer   string
	Secure   bool
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	web.Render(w, r, "account_home.html", web.PageData{
		Title:  "ᠪᠦᠷᠢᠳᠬᠡᠯ",
		User:   u,
		Active: "home",
	})
}

func (h *Handler) ProfileForm(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	flash := ""
	switch r.URL.Query().Get("flash") {
	case "saved":
		flash = "ᠬᠠᠳᠠᠭᠠᠯᠠᠭᠳᠠᠪᠠ᠃"
	case "resent":
		flash = "ᠪᠠᠲᠤᠯᠠᠮᠵᠢ ᠢᠮᠡᠯ ᠢᠯᠡᠭᠡᠪᠡ᠃"
	case "verified":
		flash = "ᠢᠮᠡᠯ ᠬᠠᠶᠢᠭ ᠠᠯᠢ ᠪᠠᠲᠤᠯᠠᠭᠳᠠᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ᠃"
	}
	web.Render(w, r, "account_profile.html", web.PageData{
		Title:  "ᠮᠡᠳᠡᠭᠡᠯᠡᠯ",
		User:   u,
		Active: "profile",
		Flash:  flash,
	})
}

func (h *Handler) ResendEmailVerification(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	raw, email, err := h.Accounts.RequestEmailVerification(r.Context(), u.ID)
	if errors.Is(err, account.ErrAlreadyVerified) {
		http.Redirect(w, r, "/account/profile?flash=verified", http.StatusSeeOther)
		return
	}
	if err != nil || raw == "" {
		web.Render(w, r, "account_profile.html", web.PageData{
			Title:  "ᠮᠡᠳᠡᠭᠡᠯᠡᠯ",
			User:   u,
			Active: "profile",
			Error:  "ᠢᠮᠡᠯ ᠢᠯᠡᠭᠡᠵᠦ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃",
		})
		return
	}
	msg := mail.Message{
		To:      email,
		Subject: "Verify your email — Mgl ID",
		Body:    mail.EmailVerificationBody(h.Issuer, raw),
	}
	if h.Jobs != nil {
		_ = h.Jobs.EnqueueMail(r.Context(), msg)
	} else if h.Mail != nil {
		_ = h.Mail.Send(r.Context(), msg)
	}
	http.Redirect(w, r, "/account/profile?flash=resent", http.StatusSeeOther)
}

func (h *Handler) Profile(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := h.Accounts.UpdateProfile(r.Context(), u.ID, r.FormValue("display_name")); err != nil {
		web.Render(w, r, "account_profile.html", web.PageData{
			Title:  "ᠮᠡᠳᠡᠭᠡᠯᠡᠯ",
			User:   u,
			Active: "profile",
			Error:  "ᠮᠡᠳᠡᠭᠡᠯᠡᠯ ᠬᠠᠳᠠᠭᠠᠯᠠᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ",
		})
		return
	}
	http.Redirect(w, r, "/account/profile?flash=saved", http.StatusSeeOther)
}

func (h *Handler) SecurityForm(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.MFA != nil {
		if refreshed, err := h.MFA.Reload(r.Context(), u.ID); err == nil {
			u = refreshed
		}
	}
	data := map[string]any{
		"MFAEnabled": u.MFAEnabled(),
		"MFAURI":     "",
		"MFAQR":      template.URL(""),
	}
	if u.TotpPendingSecret.Valid && u.TotpPendingSecret.String != "" && !u.MFAEnabled() {
		issuer := "Mgl ID"
		if h.MFA != nil && h.MFA.Issuer != "" {
			issuer = h.MFA.Issuer
		}
		// Match pquerna/otp URL shape so authenticator apps parse the label correctly.
		uri := "otpauth://totp/" + url.PathEscape(issuer+":"+u.Username) +
			"?secret=" + url.QueryEscape(u.TotpPendingSecret.String) +
			"&issuer=" + url.QueryEscape(issuer)
		data["MFAURI"] = uri
		if png, err := qrcode.Encode(uri, qrcode.Medium, 240); err == nil {
			// html/template strips data: URLs in src unless typed as template.URL.
			data["MFAQR"] = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
		}
	}
	flash := ""
	if r.URL.Query().Get("flash") == "saved" {
		flash = "ᠬᠠᠳᠠᠭᠠᠯᠠᠪᠠ᠃"
	}
	web.Render(w, r, "account_security.html", web.PageData{
		Title:  "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ",
		User:   u,
		Active: "security",
		Flash:  flash,
		Data:   data,
	})
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := ratelimit.Default.Check("change_password_user:"+u.ID.String(), 5, 10*time.Minute); err != nil {
		web.Render(w, r, "account_security.html", web.PageData{
			Title:  "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ",
			User:   u,
			Active: "security",
			Error:  "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Data:   map[string]any{"MFAEnabled": u.MFAEnabled()},
		})
		return
	}
	err := h.Accounts.ChangePassword(r.Context(), u.ID, r.FormValue("current_password"), r.FormValue("new_password"))
	if err != nil {
		msg := "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ"
		if errors.Is(err, account.ErrUnauthorized) {
			msg = "ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ"
		}
		web.Render(w, r, "account_security.html", web.PageData{
			Title:  "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ",
			User:   u,
			Active: "security",
			Error:  msg,
			Data:   map[string]any{"MFAEnabled": u.MFAEnabled()},
		})
		return
	}
	http.Redirect(w, r, "/account/security?flash=saved", http.StatusSeeOther)
}

func (h *Handler) MFASetup(w http.ResponseWriter, r *http.Request) {
	if h.MFA == nil {
		http.Error(w, "mfa unavailable", http.StatusServiceUnavailable)
		return
	}
	u, _ := mw.UserFrom(r.Context())
	if _, _, err := h.MFA.BeginSetup(r.Context(), u); err != nil {
		http.Error(w, "setup failed", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/account/security", http.StatusSeeOther)
}

func (h *Handler) MFAConfirm(w http.ResponseWriter, r *http.Request) {
	if h.MFA == nil {
		http.Error(w, "mfa unavailable", http.StatusServiceUnavailable)
		return
	}
	u, _ := mw.UserFrom(r.Context())
	u, _ = h.MFA.Reload(r.Context(), u.ID)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := h.MFA.ConfirmSetup(r.Context(), u, r.FormValue("code")); err != nil {
		http.Redirect(w, r, "/account/security", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account/security?flash=saved", http.StatusSeeOther)
}

func (h *Handler) MFADisable(w http.ResponseWriter, r *http.Request) {
	if h.MFA == nil {
		http.Error(w, "mfa unavailable", http.StatusServiceUnavailable)
		return
	}
	u, _ := mw.UserFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if _, err := h.Accounts.Authenticate(r.Context(), u.Username, r.FormValue("current_password")); err != nil {
		web.Render(w, r, "account_security.html", web.PageData{
			Title:  "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ",
			User:   u,
			Active: "security",
			Error:  "ᠣᠳᠣ᠎ᠶᠢᠨ ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ",
			Data:   map[string]any{"MFAEnabled": true},
		})
		return
	}
	u, _ = h.MFA.Reload(r.Context(), u.ID)
	if err := h.MFA.Disable(r.Context(), u, r.FormValue("code")); err != nil {
		web.Render(w, r, "account_security.html", web.PageData{
			Title:  "ᠠᠶᠤᠯ ᠦᠭᠡᠢ ᠪᠠᠢᠳᠠᠯ",
			User:   u,
			Active: "security",
			Error:  "ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋ ᠪᠤᠷᠤᠤ",
			Data:   map[string]any{"MFAEnabled": true},
		})
		return
	}
	http.Redirect(w, r, "/account/security?flash=saved", http.StatusSeeOther)
}

func (h *Handler) ListSessions(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	list, err := h.Sessions.List(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	cur, _ := mw.SessionFrom(r.Context())
	web.Render(w, r, "account_sessions.html", web.PageData{
		Title:         "ᠨᠡᠪᠲᠡᠷᠡᠯᠲᠡ",
		User:          u,
		Active:        "sessions",
		Data:          list,
		CurrentSessID: cur.ID.String(),
		Flash:         r.URL.Query().Get("flash"),
	})
}

func (h *Handler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = h.Sessions.Revoke(r.Context(), u.ID, id)
	http.Redirect(w, r, "/account/sessions", http.StatusSeeOther)
}

func (h *Handler) Applications(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.Consents == nil {
		web.Render(w, r, "account_applications.html", web.PageData{
			Title:  "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
			User:   u,
			Active: "applications",
			Data:   []oauth.ConsentRecord{},
		})
		return
	}
	list, err := h.Consents.ListForUser(r.Context(), u.ID.String())
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	web.Render(w, r, "account_applications.html", web.PageData{
		Title:  "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
		User:   u,
		Active: "applications",
		Data:   list,
	})
}

func (h *Handler) RevokeApplication(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	clientID := chi.URLParam(r, "clientID")
	if h.Consents != nil {
		_ = h.Consents.Delete(r.Context(), u.ID.String(), clientID)
	}
	http.Redirect(w, r, "/account/applications", http.StatusSeeOther)
}

func (h *Handler) Links(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	var views []accountlink.ProviderView
	if h.LinkSvc != nil {
		var err error
		views, err = h.LinkSvc.ProviderViews(r.Context(), u.ID)
		if err != nil {
			http.Error(w, "error", http.StatusInternalServerError)
			return
		}
	}
	web.Render(w, r, "account_links.html", web.PageData{
		Title:  "ᠬᠣᠯᠪᠤᠭᠰᠠᠨ ᠪᠦᠷᠢᠳᠬᠡᠯ",
		User:   u,
		Active: "links",
		Flash:  linksFlash(r.URL.Query().Get("flash")),
		Error:  linksError(r.URL.Query().Get("error")),
		Data:   views,
	})
}

func (h *Handler) InitiateLink(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.LinkSvc == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	result, err := h.LinkSvc.Initiate(r.Context(), u.ID, r.FormValue("provider"))
	if err != nil {
		code := "failed"
		if errors.Is(err, accountlink.ErrAlreadyLinked) {
			code = "exists"
		} else if errors.Is(err, accountlink.ErrInvalidProvider) {
			code = "provider"
		}
		http.Redirect(w, r, "/account/links?error="+code, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, result.RedirectURL, http.StatusSeeOther)
}

func (h *Handler) Unlink(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.LinkSvc == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := h.Accounts.VerifyPassword(r.Context(), u.ID, r.FormValue("password")); err != nil {
		http.Redirect(w, r, "/account/links?error=password", http.StatusSeeOther)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := h.LinkSvc.Unlink(r.Context(), u.ID, id); err != nil {
		http.Redirect(w, r, "/account/links?error=unlink", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account/links?flash=unlinked", http.StatusSeeOther)
}

func linksFlash(code string) string {
	if code == "unlinked" {
		return "ᠬᠣᠯᠪᠤᠭ᠎ᠠ ᠰᠠᠯᠭᠠᠭᠳᠠᠪᠠ"
	}
	return ""
}

func linksError(code string) string {
	switch code {
	case "exists":
		return "ᠨᠢᠭᠡᠨᠲᠡ ᠬᠣᠯᠪᠤᠭᠳᠠᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ"
	case "provider":
		return "ᠲᠣᠳᠤᠷᠬᠠᠢ ᠦᠭᠡᠢ ᠬᠡᠷᠡᠭᠯᠡᠭᠡ"
	case "password":
		return "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ"
	case "unlink":
		return "ᠬᠣᠯᠪᠤᠭ᠎ᠠ ᠰᠠᠯᠭᠠᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ"
	case "failed":
		return "ᠬᠣᠯᠪᠤᠬᠤ ᠶᠠᠪᠤᠴᠠ ᠡᠬᠢᠯᠡᠭᠦᠯᠵᠦ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ"
	default:
		return ""
	}
}

func (h *Handler) ConfirmLinkAPI(w http.ResponseWriter, r *http.Request) {
	if h.LinkSvc == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	_ = r.ParseForm()
	clientID, clientSecret := clientCredentials(r)
	token := firstNonEmpty(r.FormValue("token"), r.FormValue("initiation_token"))
	external := firstNonEmpty(r.FormValue("external_user_id"), r.FormValue("user_id"))
	nonce := r.FormValue("nonce")

	// Also accept JSON body.
	if r.Header.Get("Content-Type") != "" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			if clientID == "" {
				clientID = body["client_id"]
			}
			if clientSecret == "" {
				clientSecret = body["client_secret"]
			}
			if token == "" {
				token = firstNonEmpty(body["token"], body["initiation_token"])
			}
			if external == "" {
				external = firstNonEmpty(body["external_user_id"], body["user_id"])
			}
			if nonce == "" {
				nonce = body["nonce"]
			}
		}
	}

	link, err := h.LinkSvc.Confirm(r.Context(), clientID, clientSecret, token, external, nonce)
	if err != nil {
		status := http.StatusUnprocessableEntity
		code := "unprocessable"
		switch {
		case errors.Is(err, accountlink.ErrUnauthorized):
			status, code = http.StatusUnauthorized, "unauthorized"
		case errors.Is(err, accountlink.ErrInvalidToken):
			status, code = http.StatusGone, "account_link_expired"
		case errors.Is(err, accountlink.ErrAlreadyLinked), errors.Is(err, accountlink.ErrConflict):
			status, code = http.StatusConflict, "account_link_conflict"
		case errors.Is(err, accountlink.ErrInvalidProvider):
			status, code = http.StatusUnprocessableEntity, "invalid_provider"
		}
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": err.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"link": map[string]any{
				"id":               link.ID.String(),
				"provider":         link.Provider,
				"external_user_id": link.ExternalUserID,
				"linked_at":        link.CreatedAt.UTC().Format(time.RFC3339),
			},
			"user_id":       link.UserID.String(),
			"amjil_user_id": link.UserID.String(),
		},
		"meta": map[string]any{},
	})
}

func (h *Handler) CreateInitiationAPI(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.LinkSvc == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	_ = r.ParseForm()
	provider := r.FormValue("provider")
	if provider == "" && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) == nil {
			provider = body["provider"]
		}
	}
	result, err := h.LinkSvc.Initiate(r.Context(), u.ID, provider)
	if err != nil {
		status := http.StatusUnprocessableEntity
		code := "unprocessable"
		if errors.Is(err, accountlink.ErrAlreadyLinked) {
			status, code = http.StatusConflict, "account_link_exists"
		} else if errors.Is(err, accountlink.ErrInvalidProvider) {
			code = "invalid_provider"
		}
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"provider":     result.Provider,
			"token":        result.Token,
			"nonce":        result.Nonce,
			"redirect_url": result.RedirectURL,
			"expires_at":   result.ExpiresAt.UTC().Format(time.RFC3339),
		},
		"meta": map[string]any{},
	})
}

func (h *Handler) PrivacyForm(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	flash := ""
	if r.URL.Query().Get("flash") == "cancelled" {
		flash = "ᠪᠦᠷᠢᠳᠬᠡᠯ ᠤᠰᠠᠳᠬᠠᠬᠤ ᠬᠦᠰᠡᠯᠲᠡ ᠪᠣᠯᠢᠤᠯᠤᠭᠳᠠᠪᠠ᠃"
	}
	web.Render(w, r, "account_privacy.html", web.PageData{
		Title:  "ᠨᠢᠭᠤᠴᠠᠯᠠᠯ",
		User:   u,
		Active: "privacy",
		Flash:  flash,
		Data:   privacyData(u),
	})
}

func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := h.Accounts.RequestDeletion(r.Context(), u.ID, r.FormValue("password")); err != nil {
		msg := "ᠬᠦᠰᠡᠯᠲᠡ ᠢᠯᠡᠭᠡᠵᠦ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃"
		if errors.Is(err, account.ErrUnauthorized) {
			msg = "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠤᠷᠤᠤ ᠪᠠᠢᠨ᠎ᠠ᠃"
		}
		web.Render(w, r, "account_privacy.html", web.PageData{
			Title:  "ᠨᠢᠭᠤᠴᠠᠯᠠᠯ",
			User:   u,
			Active: "privacy",
			Error:  msg,
			Data:   privacyData(u),
		})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	mw.RotateCSRF(w, h.Secure)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *Handler) CancelDeletion(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if err := h.Accounts.CancelDeletion(r.Context(), u.ID); err != nil {
		web.Render(w, r, "account_privacy.html", web.PageData{
			Title:  "ᠨᠢᠭᠤᠴᠠᠯᠠᠯ",
			User:   u,
			Active: "privacy",
			Error:  "ᠪᠣᠯᠢᠤᠯᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃",
			Data:   privacyData(u),
		})
		return
	}
	http.Redirect(w, r, "/account/privacy?flash=cancelled", http.StatusSeeOther)
}

func privacyData(u db.User) map[string]any {
	pending := u.Status == "deletion_pending"
	out := map[string]any{"Pending": pending}
	if pending && u.DeletionScheduledAt.Valid {
		out["PurgeAt"] = u.DeletionScheduledAt.Time.UTC().Format(time.RFC3339)
	}
	return out
}

func clientCredentials(r *http.Request) (id, secret string) {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Basic ") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
		if err == nil {
			parts := strings.SplitN(string(raw), ":", 2)
			if len(parts) == 2 {
				return parts[0], parts[1]
			}
		}
	}
	return r.FormValue("client_id"), r.FormValue("client_secret")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"message": msg}})
}
