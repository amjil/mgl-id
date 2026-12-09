package middleware

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

var (
	errForbidden   = errors.New("forbidden")
	errUnsupported = errors.New("unsupported media type")
)

const (
	CSRFCookieName = "mgl_id_csrf"
	CSRFFormField  = "_csrf_token"
	CSRFHeader     = "X-CSRF-Token"
)

type csrfCtxKey int

const csrfTokenKey csrfCtxKey = 1

// CSRFTokenFrom returns the request CSRF token (empty if middleware not applied).
func CSRFTokenFrom(ctx context.Context) string {
	v, _ := ctx.Value(csrfTokenKey).(string)
	return v
}

// ProtectCSRF validates synchronizer tokens on unsafe methods.
// Browser HTML forms use _csrf_token; cookie JSON APIs also check Origin / Sec-Fetch-Site.
func ProtectCSRF(secure bool, issuer string) func(http.Handler) http.Handler {
	expectedOrigin := originOf(issuer)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ensureCSRFCookie(w, r, secure)
			ctx := context.WithValue(r.Context(), csrfTokenKey, token)
			r = r.WithContext(ctx)

			if safeMethod(r.Method) || skipCSRFPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			api := isCookieJSONAPI(r.URL.Path)
			if api {
				if err := verifyFetchSite(r); err != nil {
					writeCSRFForbidden(w, api)
					return
				}
				if err := verifyOrigin(r, expectedOrigin); err != nil {
					writeCSRFForbidden(w, api)
					return
				}
				if err := verifyJSONContentType(r); err != nil {
					writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{
						"error": map[string]string{"code": "invalid_params"},
					})
					return
				}
			}

			submitted := r.Header.Get(CSRFHeader)
			if submitted == "" {
				_ = r.ParseForm()
				submitted = r.FormValue(CSRFFormField)
			}
			if !csrfEqual(submitted, token) {
				writeCSRFForbidden(w, api)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RotateCSRF issues a fresh CSRF cookie (call after login/logout).
func RotateCSRF(w http.ResponseWriter, secure bool) string {
	token := newCSRFToken()
	setCSRFCookie(w, token, secure)
	return token
}

// CSRFTokenJSON returns the current token for SPA / API clients.
func CSRFTokenJSON(w http.ResponseWriter, r *http.Request) {
	token := CSRFTokenFrom(r.Context())
	if token == "" {
		token = ensureCSRFCookie(w, r, false)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]string{"csrf_token": token},
		"meta": map[string]any{},
	})
}

func ensureCSRFCookie(w http.ResponseWriter, r *http.Request, secure bool) string {
	if c, err := r.Cookie(CSRFCookieName); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	token := newCSRFToken()
	setCSRFCookie(w, token, secure)
	return token
}

func setCSRFCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   60 * 60 * 24 * 30,
	})
}

func newCSRFToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func csrfEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func skipCSRFPath(path string) bool {
	switch path {
	case "/oauth/token", "/oauth/revoke", "/oauth/introspect",
		"/api/v1/account-links/confirm":
		return true
	default:
		return false
	}
}

func isCookieJSONAPI(path string) bool {
	return strings.HasPrefix(path, "/api/v1/")
}

func verifyFetchSite(r *http.Request) error {
	site := r.Header.Get("Sec-Fetch-Site")
	if site == "" || site == "same-origin" || site == "none" {
		return nil
	}
	return errForbidden
}

func verifyOrigin(r *http.Request, expected string) error {
	if expected == "" {
		return nil
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if origin == expected {
			return nil
		}
		return errForbidden
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		if originOf(ref) == expected {
			return nil
		}
		return errForbidden
	}
	return nil
}

func verifyJSONContentType(r *http.Request) error {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return nil
	}
	return errUnsupported
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func writeCSRFForbidden(w http.ResponseWriter, api bool) {
	if api {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": map[string]string{"code": "forbidden"},
		})
		return
	}
	http.Error(w, "forbidden", http.StatusForbidden)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
