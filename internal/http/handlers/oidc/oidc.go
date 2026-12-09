package oidc

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	mw "github.com/amjil/mgl-id/internal/http/middleware"
	"github.com/amjil/mgl-id/internal/http/web"
	"github.com/ory/fosite"
)

type Handler struct {
	Provider *oauth.Provider
}

func (h *Handler) Discovery(w http.ResponseWriter, r *http.Request) {
	issuer := h.Provider.Issuer
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                issuer + "/oauth/authorize",
		"token_endpoint":                        issuer + "/oauth/token",
		"userinfo_endpoint":                     issuer + "/oauth/userinfo",
		"revocation_endpoint":                   issuer + "/oauth/revoke",
		"introspection_endpoint":                issuer + "/oauth/introspect",
		"jwks_uri":                              issuer + "/.well-known/jwks.json",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "profile", "email", "offline_access"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"claims_supported":                      []string{"sub", "iss", "aud", "exp", "iat", "auth_time", "nonce", "name", "preferred_username", "email", "email_verified"},
		"code_challenge_methods_supported":      []string{"S256", "plain"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
	})
}

func (h *Handler) JWKS(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Provider.JWKS(r.Context()))
}

func (h *Handler) Authorize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ar, err := h.Provider.OAuth2.NewAuthorizeRequest(ctx, r)
	if err != nil {
		h.Provider.OAuth2.WriteAuthorizeError(ctx, w, ar, err)
		return
	}

	user, ok := mw.UserFrom(ctx)
	if !ok {
		next := r.URL.RequestURI()
		http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	if user.Status != "active" {
		http.Redirect(w, r, "/account/privacy", http.StatusSeeOther)
		return
	}

	decision := r.FormValue("decision")
	if decision == "" && r.Method == http.MethodGet {
		scopes := []string(ar.GetRequestedScopes())
		okConsent, err := h.Provider.Consents.Has(ctx, user.ID.String(), ar.GetClient().GetID(), scopes)
		if err != nil {
			http.Error(w, "consent lookup failed", http.StatusInternalServerError)
			return
		}
		if !okConsent {
			h.renderConsent(w, r, ar, user)
			return
		}
		decision = "allow"
	}

	if decision == "deny" {
		h.Provider.OAuth2.WriteAuthorizeError(ctx, w, ar, fosite.ErrAccessDenied)
		return
	}
	if decision != "allow" {
		h.renderConsent(w, r, ar, user)
		return
	}

	for _, scope := range ar.GetRequestedScopes() {
		ar.GrantScope(scope)
	}
	_ = h.Provider.Consents.Save(ctx, user.ID.String(), ar.GetClient().GetID(), []string(ar.GetGrantedScopes()))

	authTime := time.Now()
	if user.LastLoginAt.Valid {
		authTime = user.LastLoginAt.Time
	}
	sess := oauth.NewSession(user.ID.String(), user.Username, user.Email, user.DisplayName, authTime, user.EmailVerified())
	sess.Claims.Issuer = h.Provider.Issuer
	if sess.Headers.Extra == nil {
		sess.Headers.Extra = map[string]interface{}{}
	}
	sess.Headers.Extra["kid"] = h.Provider.KeyID

	response, err := h.Provider.OAuth2.NewAuthorizeResponse(ctx, ar, sess)
	if err != nil {
		h.Provider.OAuth2.WriteAuthorizeError(ctx, w, ar, err)
		return
	}
	h.Provider.OAuth2.WriteAuthorizeResponse(ctx, w, ar, response)
}

func (h *Handler) renderConsent(w http.ResponseWriter, r *http.Request, ar fosite.AuthorizeRequester, user db.User) {
	clientName := ar.GetClient().GetID()
	if rec, err := h.Provider.Clients.GetByID(r.Context(), clientName); err == nil {
		clientName = rec.Name
	}
	q := r.URL.Query()
	web.Render(w, r, "consent.html", web.PageData{
		Title:  "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ ᠵᠥᠪᠰᠢᠶᠡᠷᠡᠬᠦ",
		User:   user,
		Active: "",
		Data: map[string]any{
			"ClientName": clientName,
			"Scopes":     []string(ar.GetRequestedScopes()),
			"Query":      q,
		},
	})
}

func (h *Handler) Token(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess := oauth.NewSession("", "", "", "", time.Now(), false)
	accessRequest, err := h.Provider.OAuth2.NewAccessRequest(ctx, r, sess)
	if err != nil {
		h.Provider.OAuth2.WriteAccessError(ctx, w, accessRequest, err)
		return
	}
	for _, scope := range accessRequest.GetRequestedScopes() {
		accessRequest.GrantScope(scope)
	}
	response, err := h.Provider.OAuth2.NewAccessResponse(ctx, accessRequest)
	if err != nil {
		h.Provider.OAuth2.WriteAccessError(ctx, w, accessRequest, err)
		return
	}
	h.Provider.OAuth2.WriteAccessResponse(ctx, w, accessRequest, response)
}

func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := h.Provider.OAuth2.NewRevocationRequest(ctx, r)
	h.Provider.OAuth2.WriteRevocationResponse(ctx, w, err)
}

func (h *Handler) Introspect(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess := oauth.NewSession("", "", "", "", time.Now(), false)
	ar, err := h.Provider.OAuth2.NewIntrospectionRequest(ctx, r, sess)
	if err != nil {
		h.Provider.OAuth2.WriteIntrospectionError(ctx, w, err)
		return
	}
	h.Provider.OAuth2.WriteIntrospectionResponse(ctx, w, ar)
}

func (h *Handler) UserInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess := oauth.NewSession("", "", "", "", time.Now(), false)
	_, resp, err := h.Provider.OAuth2.IntrospectToken(ctx, fosite.AccessTokenFromRequest(r), fosite.AccessToken, sess)
	if err != nil {
		http.Error(w, `{"error":"invalid_token"}`, http.StatusUnauthorized)
		return
	}
	claims := map[string]any{"sub": resp.GetSession().GetSubject()}
	if s, ok := resp.GetSession().(*oauth.Session); ok && s.Claims != nil {
		if s.Claims.Extra != nil {
			for k, v := range s.Claims.Extra {
				claims[k] = v
			}
		}
	}
	writeJSON(w, http.StatusOK, claims)
}

func (h *Handler) DevCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("dev callback\n" + r.URL.RawQuery + "\n"))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
