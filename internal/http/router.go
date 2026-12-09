package httpapi

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/amjil/mgl-id/internal/config"
	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/account"
	"github.com/amjil/mgl-id/internal/domain/accountlink"
	"github.com/amjil/mgl-id/internal/domain/audit"
	"github.com/amjil/mgl-id/internal/domain/mfa"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/amjil/mgl-id/internal/domain/policy"
	"github.com/amjil/mgl-id/internal/domain/registration"
	"github.com/amjil/mgl-id/internal/domain/session"
	accounthandler "github.com/amjil/mgl-id/internal/http/handlers/account"
	adminhandler "github.com/amjil/mgl-id/internal/http/handlers/admin"
	"github.com/amjil/mgl-id/internal/http/handlers/auth"
	"github.com/amjil/mgl-id/internal/http/handlers/health"
	"github.com/amjil/mgl-id/internal/http/handlers/oidc"
	mw "github.com/amjil/mgl-id/internal/http/middleware"
	"github.com/amjil/mgl-id/internal/mail"
	"github.com/amjil/mgl-id/internal/worker"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Deps struct {
	Cfg      config.Config
	DB       *sql.DB
	Store    *db.Store
	Accounts *account.Service
	Sessions *session.Service
	MFA      *mfa.Service
	Audit    *audit.Service
	Reviews  *registration.Service
	Policies *policy.Service
	OAuth    *oauth.Provider
	Mail     mail.Mailer
	Jobs     worker.MailQueue
	RiverOK  bool
	StaticFS http.FileSystem
}

// NewRouter builds the HTTP router for mgl-id.
func NewRouter(deps Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	h := &health.Handler{DB: deps.DB, RiverOK: deps.RiverOK}
	r.Get("/health", h.Show)
	r.Get("/health/live", h.Live)
	r.Get("/health/ready", h.Ready)

	if deps.StaticFS != nil {
		fileServer := http.StripPrefix("/static/", http.FileServer(deps.StaticFS))
		r.Handle("/static/*", fileServer)
		// Vendor @font-face and Elixir-aligned preload use /fonts/...
		r.Handle("/fonts/*", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			name := strings.TrimPrefix(req.URL.Path, "/fonts/")
			if name == "" || strings.Contains(name, "..") {
				http.NotFound(w, req)
				return
			}
			f, err := deps.StaticFS.Open("fonts/" + name)
			if err != nil {
				http.NotFound(w, req)
				return
			}
			defer f.Close()
			stat, err := f.Stat()
			if err != nil || stat.IsDir() {
				http.NotFound(w, req)
				return
			}
			http.ServeContent(w, req, stat.Name(), stat.ModTime(), f)
		}))
	}

	authH := &auth.Handler{
		Cfg:      deps.Cfg,
		Accounts: deps.Accounts,
		Sessions: deps.Sessions,
		MFA:      deps.MFA,
		Audit:    deps.Audit,
		Reviews:  deps.Reviews,
		Mail:     deps.Mail,
		Jobs:     deps.Jobs,
		Secure:   deps.Cfg.SecureCookie,
	}
	var consents *oauth.ConsentRepo
	if deps.OAuth != nil {
		consents = deps.OAuth.Consents
	}
	var links *accountlink.Service
	if deps.DB != nil {
		links = &accountlink.Service{DB: deps.DB}
		if deps.OAuth != nil {
			links.Clients = deps.OAuth.Clients
		}
	}
	accountH := &accounthandler.Handler{
		Accounts: deps.Accounts,
		Sessions: deps.Sessions,
		MFA:      deps.MFA,
		Consents: consents,
		LinkSvc:  links,
		Mail:     deps.Mail,
		Jobs:     deps.Jobs,
		Issuer:   deps.Cfg.Issuer,
		Secure:   deps.Cfg.SecureCookie,
	}

	if deps.OAuth != nil {
		oidcH := &oidc.Handler{Provider: deps.OAuth}
		r.Get("/.well-known/openid-configuration", oidcH.Discovery)
		r.Get("/.well-known/jwks.json", oidcH.JWKS)
		r.Get("/openid/jwks", oidcH.JWKS)
		r.Post("/oauth/token", oidcH.Token)
		r.Post("/oauth/revoke", oidcH.Revoke)
		r.Post("/oauth/introspect", oidcH.Introspect)
		r.Get("/oauth/userinfo", oidcH.UserInfo)
		r.Post("/oauth/userinfo", oidcH.UserInfo)
		r.Get("/dev/callback", oidcH.DevCallback)
		r.Post("/api/v1/account-links/confirm", accountH.ConfirmLinkAPI)
	}

	r.Group(func(r chi.Router) {
		if deps.Sessions != nil {
			r.Use(mw.LoadSession(deps.Sessions, deps.Policies))
		}
		r.Use(mw.ProtectCSRF(deps.Cfg.SecureCookie, deps.Cfg.Issuer))
		r.Use(mw.RestrictPendingDeletion)

		r.Get("/api/v1/csrf-token", mw.CSRFTokenJSON)
		r.Get("/", authH.Home)
		r.Get("/login", authH.LoginForm)
		r.Post("/login", authH.Login)
		r.Get("/mfa", authH.MFAForm)
		r.Post("/mfa", authH.MFAVerify)
		r.Get("/register", authH.RegisterForm)
		r.Post("/register", authH.Register)
		r.Post("/logout", authH.Logout)
		r.Get("/password/forgot", authH.ForgotForm)
		r.Post("/password/forgot", authH.Forgot)
		r.Get("/password/reset", authH.ResetForm)
		r.Post("/password/reset", authH.Reset)
		r.Get("/account/verify-email", authH.VerifyEmailForm)
		r.Post("/account/verify-email", authH.VerifyEmail)

		if deps.OAuth != nil {
			oidcH := &oidc.Handler{Provider: deps.OAuth}
			r.Get("/oauth/authorize", oidcH.Authorize)
			r.Post("/oauth/authorize", oidcH.Authorize)
		}

		r.Group(func(r chi.Router) {
			r.Use(mw.RequireUser)
			r.Get("/account", accountH.Home)
			r.Get("/account/profile", accountH.ProfileForm)
			r.Post("/account/profile", accountH.Profile)
			r.Post("/account/email/resend", accountH.ResendEmailVerification)
			r.Get("/account/security", accountH.SecurityForm)
			r.Post("/account/password", accountH.ChangePassword)
			r.Post("/account/mfa/setup", accountH.MFASetup)
			r.Post("/account/mfa/confirm", accountH.MFAConfirm)
			r.Post("/account/mfa/disable", accountH.MFADisable)
			r.Get("/account/sessions", accountH.ListSessions)
			r.Post("/account/sessions/{id}/revoke", accountH.RevokeSession)
			r.Get("/account/applications", accountH.Applications)
			r.Post("/account/applications/{clientID}/revoke", accountH.RevokeApplication)
			r.Get("/account/links", accountH.Links)
			r.Post("/account/links/initiate", accountH.InitiateLink)
			r.Post("/account/links/{id}/unlink", accountH.Unlink)
			r.Post("/api/v1/account-links/initiations", accountH.CreateInitiationAPI)
			r.Get("/account/privacy", accountH.PrivacyForm)
			r.Post("/account/privacy/delete", accountH.DeleteAccount)
			r.Post("/account/privacy/cancel", accountH.CancelDeletion)
		})

		if deps.Store != nil {
			adminH := &adminhandler.Handler{
				Store:   deps.Store,
				Reviews: deps.Reviews,
				Audit:   deps.Audit,
			}
			if deps.OAuth != nil {
				adminH.ClientRepo = deps.OAuth.Clients
				adminH.Provider = deps.OAuth
			}
			r.Group(func(r chi.Router) {
				r.Use(mw.RequireUser)
				r.Use(mw.RequireAdmin)
				r.Get("/admin", adminH.Home)

				r.Group(func(r chi.Router) {
					r.Use(mw.RequirePermission(policy.UsersRead))
					r.Get("/admin/users", adminH.Users)
				})
				r.Group(func(r chi.Router) {
					r.Use(mw.RequirePermission(policy.UsersManage))
					r.Post("/admin/users/{id}/disable", adminH.DisableUser)
					r.Post("/admin/users/{id}/enable", adminH.EnableUser)
				})
				r.Group(func(r chi.Router) {
					r.Use(mw.RequirePermission(policy.RegistrationsReview))
					r.Get("/admin/registrations", adminH.Registrations)
					r.Post("/admin/registrations/{id}/approve", adminH.ApproveRegistration)
					r.Post("/admin/registrations/{id}/reject", adminH.RejectRegistration)
				})
				r.Group(func(r chi.Router) {
					r.Use(mw.RequirePermission(policy.SecurityAudit))
					r.Get("/admin/audit", adminH.AuditLogs)
				})
				if deps.OAuth != nil {
					r.Group(func(r chi.Router) {
						r.Use(mw.RequirePermission(policy.ApplicationsRead))
						r.Get("/admin/clients", adminH.ListClients)
					})
					r.Group(func(r chi.Router) {
						r.Use(mw.RequirePermission(policy.ApplicationsManage))
						r.Post("/admin/clients", adminH.CreateClient)
						r.Post("/admin/clients/sync", adminH.SyncClients)
						r.Post("/admin/clients/{id}/redirects", adminH.UpdateClientRedirects)
						r.Post("/admin/clients/{id}/rotate", adminH.RotateClient)
					})
				}
			})
		}
	})

	return r
}

// NewServices wires domain services when a database is available.
func NewServices(sqlDB *sql.DB, cfg config.Config) (*db.Store, *account.Service, *session.Service, *mfa.Service, *audit.Service, *registration.Service, *policy.Service) {
	if sqlDB == nil {
		return nil, nil, nil, nil, nil, nil, nil
	}
	store := &db.Store{DB: sqlDB}
	mfaSvc := &mfa.Service{
		Store:  store,
		Key:    crypto.DeriveKey(cfg.HMACSecret),
		Issuer: "Mgl ID",
	}
	auditSvc := &audit.Service{Store: store}
	reviews := &registration.Service{
		Store: store,
		Audit: auditSvc,
		Mode:  cfg.RegistrationReviewMode,
	}
	policies := &policy.Service{Store: store}
	return store, &account.Service{Store: store, GraceDays: cfg.DeletionGraceDays}, &session.Service{Store: store}, mfaSvc, auditSvc, reviews, policies
}
