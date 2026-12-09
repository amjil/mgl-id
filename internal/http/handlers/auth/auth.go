package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/amjil/mgl-id/internal/config"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/domain/audit"
	"github.com/amjil/mgl-id/internal/domain/mfa"
	"github.com/amjil/mgl-id/internal/domain/registration"
	"github.com/amjil/mgl-id/internal/domain/session"
	mw "github.com/amjil/mgl-id/internal/http/middleware"
	"github.com/amjil/mgl-id/internal/http/web"
	"github.com/amjil/mgl-id/internal/mail"
	"github.com/amjil/mgl-id/internal/security/ratelimit"
	"github.com/google/uuid"
)

// MailEnqueuer schedules outbound email (River). Optional; falls back to sync Mailer.
type MailEnqueuer interface {
	EnqueueMail(ctx context.Context, msg mail.Message) error
}

type Handler struct {
	Cfg      config.Config
	Accounts *account.Service
	Sessions *session.Service
	MFA      *mfa.Service
	Audit    *audit.Service
	Reviews  *registration.Service
	Mail     mail.Mailer
	Jobs     MailEnqueuer
	Secure   bool
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, "home.html", web.PageData{
		Title:  "ᠨᠢᠭᠡᠳᠦᠮᠡᠯ ᠪᠦᠷᠢᠳᠬᠡᠯ",
		Issuer: h.Cfg.Issuer,
		User:   userPtr(r),
	})
}

func (h *Handler) LoginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := mw.UserFrom(r.Context()); ok {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	flash := ""
	if r.URL.Query().Get("flash") == "ok" {
		flash = "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠭᠳᠡᠪᠡ᠃"
	}
	web.Render(w, r, "login.html", web.PageData{
		Title: "ᠨᠡᠪᠲᠡᠷᠡᠬᠦ",
		Form:  map[string]string{"next": r.URL.Query().Get("next"), "login": ""},
		Flash: flash,
		User:  nil,
	})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	login := r.FormValue("username")
	if login == "" {
		login = r.FormValue("login")
	}
	password := r.FormValue("password")
	next := safeNext(r.FormValue("next"))
	ip := clientIP(r)
	norm := strings.ToLower(strings.TrimSpace(login))

	if err := ratelimit.Default.Check("login_ip:"+ip, 30, time.Minute); err != nil {
		web.Render(w, r, "login.html", web.PageData{
			Title: "ᠨᠡᠪᠲᠡᠷᠡᠬᠦ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Form:  map[string]string{"login": login, "next": next},
		})
		return
	}
	if err := ratelimit.Default.Check("login_user:"+norm, 10, time.Minute); err != nil {
		web.Render(w, r, "login.html", web.PageData{
			Title: "ᠨᠡᠪᠲᠡᠷᠡᠬᠦ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Form:  map[string]string{"login": login, "next": next},
		})
		return
	}

	u, err := h.Accounts.Authenticate(r.Context(), login, password)
	if err != nil {
		if h.Audit != nil {
			h.Audit.RecordLoginAttempt(r.Context(), norm, ip, r.UserAgent(), false)
			h.Audit.RecordEvent(r.Context(), "auth.login.failure", nil, ip, map[string]any{"login": norm})
		}
		web.Render(w, r, "login.html", web.PageData{
			Title: "ᠨᠡᠪᠲᠡᠷᠡᠬᠦ",
			Error: "ᠨᠡᠪᠲᠡᠷᠡᠬᠦ ᠠᠮᠵᠢᠲᠠᠯ ᠦᠭᠡᠢ",
			Form:  map[string]string{"login": login, "next": next},
		})
		return
	}

	if u.MFAEnabled() && h.MFA != nil {
		token := mfa.MakePendingToken(h.Cfg.HMACSecret, u.ID, next, time.Now())
		http.SetCookie(w, &http.Cookie{
			Name:     mfa.PendingCookie,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			Secure:   h.Secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(mfa.PendingTTL.Seconds()),
		})
		http.Redirect(w, r, "/mfa", http.StatusSeeOther)
		return
	}

	h.finishLogin(w, r, u.ID, next)
}

func (h *Handler) MFAForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := mw.UserFrom(r.Context()); ok {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	if _, err := r.Cookie(mfa.PendingCookie); err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	web.Render(w, r, "mfa.html", web.PageData{
		Title: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ",
		Form:  map[string]string{},
	})
}

func (h *Handler) MFAVerify(w http.ResponseWriter, r *http.Request) {
	if h.MFA == nil {
		http.Error(w, "mfa unavailable", http.StatusServiceUnavailable)
		return
	}
	c, err := r.Cookie(mfa.PendingCookie)
	if err != nil || c.Value == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	userID, next, err := mfa.ParsePendingToken(h.Cfg.HMACSecret, c.Value, time.Now())
	if err != nil {
		clearPendingMFA(w, h.Secure)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	u, err := h.MFA.Reload(r.Context(), userID)
	if err != nil {
		clearPendingMFA(w, h.Secure)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	ip := clientIP(r)
	if err := ratelimit.Default.Check("mfa_verify_user:"+userID.String(), 5, time.Minute); err != nil {
		web.Render(w, r, "mfa.html", web.PageData{
			Title: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
		})
		return
	}
	if err := ratelimit.Default.Check("mfa_verify_ip:"+ip, 15, time.Minute); err != nil {
		web.Render(w, r, "mfa.html", web.PageData{
			Title: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
		})
		return
	}
	ok, err := h.MFA.ValidateUser(u, strings.TrimSpace(r.FormValue("code")))
	if err != nil || !ok {
		web.Render(w, r, "mfa.html", web.PageData{
			Title: "ᠬᠣᠶᠠᠷ ᠠᠯᠬᠤᠮᠲᠤ ᠪᠠᠲᠤᠯᠠᠮᠵᠢ",
			Error: "ᠪᠠᠲᠤᠯᠠᠮᠵᠢ᠎ᠶᠢᠨ ᠺᠣᠳ᠋ ᠪᠤᠷᠤᠤ",
		})
		return
	}
	clearPendingMFA(w, h.Secure)
	h.finishLogin(w, r, u.ID, safeNext(next))
}

func (h *Handler) finishLogin(w http.ResponseWriter, r *http.Request, userID uuid.UUID, next string) {
	ip := clientIP(r)
	raw, _, err := h.Sessions.Create(r.Context(), userID, ip, r.UserAgent())
	if err != nil {
		http.Error(w, "session error", http.StatusInternalServerError)
		return
	}
	if h.Audit != nil {
		h.Audit.RecordLoginAttempt(r.Context(), "", ip, r.UserAgent(), true)
		h.Audit.RecordEvent(r.Context(), "auth.login.success", audit.UUIDPtr(userID), ip, nil)
		_ = h.Audit.Log(r.Context(), "auth.login.success", audit.Attrs{
			ActorID:      audit.UUIDPtr(userID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(userID),
			IP:           ip,
		})
	}
	setSessionCookie(w, raw, h.Secure)
	mw.RotateCSRF(w, h.Secure)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func clearPendingMFA(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     mfa.PendingCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (h *Handler) RegisterForm(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, "register.html", web.PageData{Title: "ᠪᠦᠷᠢᠳᠬᠡᠭᠦᠯᠬᠦ", Form: map[string]string{}})
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if err := ratelimit.Default.Check("register_ip:"+ip, 20, time.Minute); err != nil {
		web.Render(w, r, "register.html", web.PageData{
			Title: "ᠪᠦᠷᠢᠳᠬᠡᠭᠦᠯᠬᠦ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Form: map[string]string{
				"username":     r.FormValue("username"),
				"email":        r.FormValue("email"),
				"display_name": r.FormValue("display_name"),
			},
		})
		return
	}

	in := account.RegisterInput{
		Username:           r.FormValue("username"),
		Email:              r.FormValue("email"),
		Password:           r.FormValue("password"),
		DisplayName:        r.FormValue("display_name"),
		RegistrationSource: "web",
	}
	if h.Reviews != nil {
		risk := h.Reviews.EvaluateRisk(r.Context(), ip)
		if risk.RequireReview {
			in.Status = "pending"
			in.ReviewStatus = "pending_review"
			in.RiskSignalsJSON = registration.SignalsJSON(risk.Signals)
		}
	}
	u, err := h.Accounts.Register(r.Context(), in)
	if err != nil {
		msg := "ᠪᠦᠷᠢᠳᠬᠡᠭᠦᠯᠬᠦ ᠠᠮᠵᠢᠲᠠᠯ ᠦᠭᠡᠢ"
		if errors.Is(err, account.ErrConflict) {
			msg = "ᠬᠡᠷᠡᠭᠯᠡᠭᠴᠢ᠎ᠶᠢᠨ ᠨᠡᠷ᠎ᠡ ᠪᠤᠶᠤ ᠢᠮᠡᠯ ᠪᠤᠢ ᠪᠠᠢᠨ᠎ᠠ"
		} else if errors.Is(err, account.ErrInvalidInput) {
			msg = err.Error()
		}
		web.Render(w, r, "register.html", web.PageData{
			Title: "ᠪᠦᠷᠢᠳᠬᠡᠭᠦᠯᠬᠦ",
			Error: msg,
			Form: map[string]string{
				"username":     in.Username,
				"email":        in.Email,
				"display_name": in.DisplayName,
			},
		})
		return
	}
	if h.Audit != nil {
		_ = h.Audit.Log(r.Context(), "auth.register.success", audit.Attrs{
			ActorID:      audit.UUIDPtr(u.ID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(u.ID),
			IP:           ip,
			Metadata:     map[string]any{"review_status": u.ReviewStatus},
		})
	}
	raw, _, err := h.Sessions.Create(r.Context(), u.ID, ip, r.UserAgent())
	if err != nil {
		http.Error(w, "session error", http.StatusInternalServerError)
		return
	}
	setSessionCookie(w, raw, h.Secure)
	mw.RotateCSRF(w, h.Secure)
	h.enqueueEmailVerification(r, u.ID)
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (h *Handler) VerifyEmailForm(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	web.Render(w, r, "verify_email.html", web.PageData{
		Title: "ᠢᠮᠡᠯ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠭᠤᠯᠬᠤ",
		Form:  map[string]string{"token": token},
		Data:  map[string]any{"Status": "pending"},
		User:  userPtr(r),
	})
}

func (h *Handler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	token := strings.TrimSpace(r.FormValue("token"))
	if err := h.Accounts.VerifyEmail(r.Context(), token); err != nil {
		web.Render(w, r, "verify_email.html", web.PageData{
			Title: "ᠢᠮᠡᠯ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠭᠤᠯᠬᠤ",
			Error: "ᠬᠣᠯᠪᠤᠭᠠᠰᠤ ᠪᠤᠷᠤᠤ ᠪᠤᠶᠤ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠨᠢ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ",
			Form:  map[string]string{"token": token},
			Data:  map[string]any{"Status": "error"},
			User:  userPtr(r),
		})
		return
	}
	web.Render(w, r, "verify_email.html", web.PageData{
		Title: "ᠢᠮᠡᠯ ᠪᠠᠲᠤᠯᠠᠭᠠᠵᠢᠭᠤᠯᠬᠤ",
		Data:  map[string]any{"Status": "verified"},
		User:  userPtr(r),
	})
}

func (h *Handler) enqueueEmailVerification(r *http.Request, userID uuid.UUID) {
	raw, email, err := h.Accounts.RequestEmailVerification(r.Context(), userID)
	if err != nil || raw == "" || email == "" {
		return
	}
	msg := mail.Message{
		To:      email,
		Subject: "Verify your email — Mgl ID",
		Body:    mail.EmailVerificationBody(h.Cfg.Issuer, raw),
	}
	if h.Jobs != nil {
		_ = h.Jobs.EnqueueMail(r.Context(), msg)
	} else if h.Mail != nil {
		_ = h.Mail.Send(r.Context(), msg)
	}
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	_ = h.Sessions.Destroy(r.Context(), mw.RawTokenFrom(r.Context()))
	clearSessionCookie(w, h.Secure)
	mw.RotateCSRF(w, h.Secure)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *Handler) ForgotForm(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, "forgot.html", web.PageData{Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠡᠨ ᠮᠠᠷᠲᠠᠪᠠ ᠤᠤ？", Form: map[string]string{}})
}

func (h *Handler) Forgot(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	login := strings.TrimSpace(r.FormValue("username"))
	norm := strings.ToLower(login)
	if err := ratelimit.Default.Check("forgot_ip:"+ip, 10, 10*time.Minute); err != nil {
		web.Render(w, r, "forgot.html", web.PageData{
			Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠡᠨ ᠮᠠᠷᠲᠠᠪᠠ ᠤᠤ？",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Form:  map[string]string{},
		})
		return
	}
	if norm != "" {
		_ = ratelimit.Default.Check("forgot_user:"+norm, 3, 15*time.Minute)
	}
	raw, user, err := h.Accounts.RequestPasswordReset(r.Context(), login)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	if raw != "" && user.Email != "" {
		msg := mail.Message{
			To:      user.Email,
			Subject: "mgl-id password reset",
			Body:    mail.PasswordResetBody(h.Cfg.Issuer, raw),
		}
		if h.Jobs != nil {
			_ = h.Jobs.EnqueueMail(r.Context(), msg)
		} else if h.Mail != nil {
			_ = h.Mail.Send(r.Context(), msg)
		}
	}
	web.Render(w, r, "forgot.html", web.PageData{
		Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠪᠡᠨ ᠮᠠᠷᠲᠠᠪᠠ ᠤᠤ？",
		Flash: "ᠪᠦᠷᠢᠳᠬᠡᠯ ᠪᠤᠢ ᠪᠤᠯ ᠰᠡᠷᠭᠡᠭᠡᠬᠦ ᠢᠮᠡᠯ ᠢᠯᠡᠭᠡᠪᠡ᠃",
		Form:  map[string]string{},
	})
}

func (h *Handler) ResetForm(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, "reset.html", web.PageData{
		Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ",
		Form:  map[string]string{"token": r.URL.Query().Get("token")},
	})
}

func (h *Handler) Reset(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if err := ratelimit.Default.Check("reset_password_ip:"+ip, 10, 10*time.Minute); err != nil {
		web.Render(w, r, "reset.html", web.PageData{
			Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ",
			Error: "ᠬᠡᠲᠦᠷᠬᠡᠢ ᠣᠯᠠᠨ ᠣᠷᠣᠯᠳᠤᠭ᠎ᠠ — ᠳᠠᠬᠢᠨ ᠣᠷᠣᠯᠳᠤᠭᠠᠷᠠᠢ",
			Form:  map[string]string{"token": r.FormValue("token")},
		})
		return
	}
	token := r.FormValue("token")
	if err := h.Accounts.ResetPassword(r.Context(), token, r.FormValue("password")); err != nil {
		web.Render(w, r, "reset.html", web.PageData{
			Title: "ᠨᠢᠭᠤᠴᠠ ᠦᠭᠡ ᠰᠢᠨᠡᠴᠢᠯᠡᠬᠦ",
			Error: "ᠬᠣᠯᠪᠤᠭᠠᠰᠤ ᠪᠤᠷᠤᠤ ᠪᠤᠶᠤ ᠬᠤᠭᠤᠴᠠᠭ᠎ᠠ ᠨᠢ ᠳᠠᠭᠤᠰᠤᠭᠰᠠᠨ ᠪᠠᠢᠨ᠎ᠠ",
			Form:  map[string]string{"token": token},
		})
		return
	}
	if h.Audit != nil {
		_ = h.Audit.Log(r.Context(), "auth.reset_password", audit.Attrs{IP: ip})
	}
	http.Redirect(w, r, "/login?flash=ok", http.StatusSeeOther)
}

func setSessionCookie(w http.ResponseWriter, raw string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    raw,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(session.TTL.Seconds()),
	})
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i >= 0 {
		return host[:i]
	}
	return host
}

func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return "/account"
	}
	return next
}

func userPtr(r *http.Request) any {
	if u, ok := mw.UserFrom(r.Context()); ok {
		return u
	}
	return nil
}
