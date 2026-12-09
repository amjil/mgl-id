package middleware

import (
	"context"
	"net/http"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/policy"
	"github.com/amjil/mgl-id/internal/domain/session"
)

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	rawTokenKey
)

func UserFrom(ctx context.Context) (db.User, bool) {
	u, ok := ctx.Value(userKey).(db.User)
	return u, ok
}

func SessionFrom(ctx context.Context) (db.Session, bool) {
	s, ok := ctx.Value(sessionKey).(db.Session)
	return s, ok
}

func RawTokenFrom(ctx context.Context) string {
	t, _ := ctx.Value(rawTokenKey).(string)
	return t
}

// LoadSession attaches the current user/session when a valid cookie exists.
// When policies is non-nil, RBAC permissions are loaded onto the user.
func LoadSession(svc *session.Service, policies *policy.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(session.CookieName)
			if err != nil || c.Value == "" {
				next.ServeHTTP(w, r)
				return
			}
			sess, user, err := svc.Resolve(r.Context(), c.Value)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if policies != nil {
				if perms, err := policies.LoadPermissions(r.Context(), user.ID); err == nil {
					user.Permissions = perms
				}
			}
			ctx := context.WithValue(r.Context(), userKey, user)
			ctx = context.WithValue(ctx, sessionKey, sess)
			ctx = context.WithValue(ctx, rawTokenKey, c.Value)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireUser redirects anonymous users to /login.
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := UserFrom(r.Context()); !ok {
			http.Redirect(w, r, "/login?next="+r.URL.RequestURI(), http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RestrictPendingDeletion keeps cool-off accounts on the privacy page (except cancel/logout).
func RestrictPendingDeletion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if ok && u.Status == "deletion_pending" {
			path := r.URL.Path
			switch path {
			case "/account/privacy", "/account/privacy/cancel", "/account/privacy/delete",
				"/account/verify-email", "/logout":
				next.ServeHTTP(w, r)
				return
			default:
				http.Redirect(w, r, "/account/privacy", http.StatusSeeOther)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAdmin requires is_admin or any RBAC permission (admin shell entry).
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if !ok {
			http.Redirect(w, r, "/login?next="+r.URL.RequestURI(), http.StatusSeeOther)
			return
		}
		if !u.HasAdminAccess() {
			http.Redirect(w, r, "/account", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePermission requires is_admin or the named permission.
func RequirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := UserFrom(r.Context())
			if !ok {
				http.Redirect(w, r, "/login?next="+r.URL.RequestURI(), http.StatusSeeOther)
				return
			}
			if !u.Allow(permission) {
				http.Redirect(w, r, "/admin", http.StatusSeeOther)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
