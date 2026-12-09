package oauth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v3"
	"github.com/ory/fosite"
	"github.com/ory/fosite/handler/openid"
)

const (
	kindAuthorizeCode = "authorize_code"
	kindAccessToken   = "access_token"
	kindRefreshToken  = "refresh_token"
	kindPKCE          = "pkce"
	kindOIDC          = "oidc"
	kindPAR           = "par"
)

// SQLStore persists fosite OAuth2/OIDC sessions in Postgres.
type SQLStore struct {
	DB      *sql.DB
	Clients *ClientRepo
}

func NewSQLStore(db *sql.DB, clients *ClientRepo) *SQLStore {
	return &SQLStore{DB: db, Clients: clients}
}

func (s *SQLStore) GetClient(ctx context.Context, id string) (fosite.Client, error) {
	rec, err := s.Clients.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Clients.ToFosite(rec), nil
}

func (s *SQLStore) ClientAssertionJWTValid(ctx context.Context, jti string) error {
	var exp time.Time
	err := s.DB.QueryRowContext(ctx, `
		SELECT expires_at FROM oauth_jti_blacklist WHERE jti = $1`, jti,
	).Scan(&exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if exp.After(time.Now()) {
		return fosite.ErrJTIKnown
	}
	return nil
}

func (s *SQLStore) SetClientAssertionJWT(ctx context.Context, jti string, exp time.Time) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM oauth_jti_blacklist WHERE expires_at < now()`); err != nil {
		return err
	}
	var existing time.Time
	err := s.DB.QueryRowContext(ctx, `SELECT expires_at FROM oauth_jti_blacklist WHERE jti = $1`, jti).Scan(&existing)
	if err == nil && existing.After(time.Now()) {
		return fosite.ErrJTIKnown
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO oauth_jti_blacklist (jti, expires_at) VALUES ($1,$2)
		ON CONFLICT (jti) DO UPDATE SET expires_at = EXCLUDED.expires_at`,
		jti, exp.UTC())
	return err
}

func (s *SQLStore) CreateAuthorizeCodeSession(ctx context.Context, code string, req fosite.Requester) error {
	return s.createSession(ctx, kindAuthorizeCode, code, req, "", fosite.AuthorizeCode, 10*time.Minute)
}

func (s *SQLStore) GetAuthorizeCodeSession(ctx context.Context, code string, session fosite.Session) (fosite.Requester, error) {
	row, err := s.findSession(ctx, kindAuthorizeCode, code)
	if err != nil {
		return nil, err
	}
	req, err := s.toRequest(ctx, row, session)
	if err != nil {
		return nil, err
	}
	if !row.Active {
		return req, fosite.ErrInvalidatedAuthorizeCode
	}
	return req, nil
}

func (s *SQLStore) InvalidateAuthorizeCodeSession(ctx context.Context, code string) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE oauth_sessions SET active = FALSE WHERE kind = $1 AND signature = $2`,
		kindAuthorizeCode, code)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fosite.ErrNotFound
	}
	return nil
}

func (s *SQLStore) CreateAccessTokenSession(ctx context.Context, signature string, req fosite.Requester) error {
	return s.createSession(ctx, kindAccessToken, signature, req, "", fosite.AccessToken, time.Hour)
}

func (s *SQLStore) GetAccessTokenSession(ctx context.Context, signature string, session fosite.Session) (fosite.Requester, error) {
	row, err := s.findSession(ctx, kindAccessToken, signature)
	if err != nil {
		return nil, err
	}
	return s.toRequest(ctx, row, session)
}

func (s *SQLStore) DeleteAccessTokenSession(ctx context.Context, signature string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kindAccessToken, signature)
	return err
}

func (s *SQLStore) CreateRefreshTokenSession(ctx context.Context, signature, accessTokenSignature string, req fosite.Requester) error {
	return s.createSession(ctx, kindRefreshToken, signature, req, accessTokenSignature, fosite.RefreshToken, 30*24*time.Hour)
}

func (s *SQLStore) GetRefreshTokenSession(ctx context.Context, signature string, session fosite.Session) (fosite.Requester, error) {
	row, err := s.findSession(ctx, kindRefreshToken, signature)
	if err != nil {
		return nil, err
	}
	req, err := s.toRequest(ctx, row, session)
	if err != nil {
		return nil, err
	}
	if !row.Active {
		return req, fosite.ErrInactiveToken
	}
	return req, nil
}

func (s *SQLStore) DeleteRefreshTokenSession(ctx context.Context, signature string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kindRefreshToken, signature)
	return err
}

func (s *SQLStore) RotateRefreshToken(ctx context.Context, requestID, _ string) error {
	if err := s.RevokeRefreshToken(ctx, requestID); err != nil {
		return err
	}
	return s.RevokeAccessToken(ctx, requestID)
}

func (s *SQLStore) RevokeRefreshToken(ctx context.Context, requestID string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE oauth_sessions SET active = FALSE
		WHERE kind = $1 AND request_id = $2 AND active = TRUE`,
		kindRefreshToken, requestID)
	return err
}

func (s *SQLStore) RevokeAccessToken(ctx context.Context, requestID string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND request_id = $2`,
		kindAccessToken, requestID)
	return err
}

func (s *SQLStore) CreatePKCERequestSession(ctx context.Context, signature string, req fosite.Requester) error {
	return s.createSession(ctx, kindPKCE, signature, req, "", fosite.AuthorizeCode, 10*time.Minute)
}

func (s *SQLStore) GetPKCERequestSession(ctx context.Context, signature string, session fosite.Session) (fosite.Requester, error) {
	row, err := s.findSession(ctx, kindPKCE, signature)
	if err != nil {
		return nil, err
	}
	return s.toRequest(ctx, row, session)
}

func (s *SQLStore) DeletePKCERequestSession(ctx context.Context, signature string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kindPKCE, signature)
	return err
}

func (s *SQLStore) CreateOpenIDConnectSession(ctx context.Context, authorizeCode string, req fosite.Requester) error {
	return s.createSession(ctx, kindOIDC, authorizeCode, req, "", fosite.AuthorizeCode, time.Hour)
}

func (s *SQLStore) GetOpenIDConnectSession(ctx context.Context, authorizeCode string, requester fosite.Requester) (fosite.Requester, error) {
	row, err := s.findSession(ctx, kindOIDC, authorizeCode)
	if err != nil {
		return nil, err
	}
	var session fosite.Session
	if requester != nil {
		session = requester.GetSession()
	}
	return s.toRequest(ctx, row, session)
}

func (s *SQLStore) DeleteOpenIDConnectSession(ctx context.Context, authorizeCode string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kindOIDC, authorizeCode)
	return err
}

func (s *SQLStore) CreatePARSession(ctx context.Context, requestURI string, request fosite.AuthorizeRequester) error {
	return s.createAuthorizeSession(ctx, kindPAR, requestURI, request, fosite.PushedAuthorizeRequestContext, time.Hour)
}

func (s *SQLStore) GetPARSession(ctx context.Context, requestURI string) (fosite.AuthorizeRequester, error) {
	row, err := s.findSession(ctx, kindPAR, requestURI)
	if err != nil {
		return nil, err
	}
	req, err := s.toAuthorizeRequest(ctx, row, nil)
	if err != nil {
		return nil, err
	}
	return req, nil
}

func (s *SQLStore) DeletePARSession(ctx context.Context, requestURI string) error {
	_, err := s.DB.ExecContext(ctx, `
		DELETE FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kindPAR, requestURI)
	return err
}

func (s *SQLStore) Authenticate(_ context.Context, _, _ string) (string, error) {
	// Password grant is not offered; discovery lists authorization_code + refresh_token only.
	return "", fosite.ErrNotFound
}

func (s *SQLStore) GetPublicKey(context.Context, string, string, string) (*jose.JSONWebKey, error) {
	return nil, fosite.ErrNotFound
}

func (s *SQLStore) GetPublicKeys(context.Context, string, string) (*jose.JSONWebKeySet, error) {
	return nil, fosite.ErrNotFound
}

func (s *SQLStore) GetPublicKeyScopes(context.Context, string, string, string) ([]string, error) {
	return nil, fosite.ErrNotFound
}

func (s *SQLStore) IsJWTUsed(ctx context.Context, jti string) (bool, error) {
	if err := s.ClientAssertionJWTValid(ctx, jti); err != nil {
		return true, nil
	}
	return false, nil
}

func (s *SQLStore) MarkJWTUsedForTime(ctx context.Context, jti string, exp time.Time) error {
	return s.SetClientAssertionJWT(ctx, jti, exp)
}

type sessionRow struct {
	Kind                 string
	Signature            string
	RequestID            string
	ClientID             string
	Subject              string
	RequestedAt          time.Time
	RequestedScope       []byte
	GrantedScope         []byte
	RequestedAudience    []byte
	GrantedAudience      []byte
	FormData             string
	SessionData          []byte
	Active               bool
	AccessTokenSignature sql.NullString
	RedirectURI          sql.NullString
	ResponseTypes        []byte
	State                string
	ExpiresAt            sql.NullTime
}

func (s *SQLStore) createSession(ctx context.Context, kind, signature string, req fosite.Requester, accessSig string, tokenType fosite.TokenType, fallbackLifespan time.Duration) error {
	return s.insertSession(ctx, kind, signature, req, accessSig, "", nil, "", expiresAt(req, tokenType, fallbackLifespan))
}

func (s *SQLStore) createAuthorizeSession(ctx context.Context, kind, signature string, req fosite.AuthorizeRequester, tokenType fosite.TokenType, fallbackLifespan time.Duration) error {
	redirect := ""
	if u := req.GetRedirectURI(); u != nil {
		redirect = u.String()
	}
	return s.insertSession(ctx, kind, signature, req, "", redirect, []string(req.GetResponseTypes()), req.GetState(), expiresAt(req, tokenType, fallbackLifespan))
}

func (s *SQLStore) insertSession(ctx context.Context, kind, signature string, req fosite.Requester, accessSig, redirect string, responseTypes []string, state string, expires time.Time) error {
	subject := ""
	var sessionJSON []byte
	if sess := req.GetSession(); sess != nil {
		subject = sess.GetSubject()
		var err error
		sessionJSON, err = json.Marshal(sess)
		if err != nil {
			return err
		}
	} else {
		sessionJSON = []byte("{}")
	}
	if responseTypes == nil {
		responseTypes = []string{}
	}

	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO oauth_sessions (
			kind, signature, request_id, client_id, subject, requested_at,
			requested_scope, granted_scope, requested_audience, granted_audience,
			form_data, session_data, active, access_token_signature,
			redirect_uri, response_types, state, expires_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,
			$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,
			$11,$12::jsonb,TRUE,$13,
			$14,$15::jsonb,$16,$17
		)
		ON CONFLICT (kind, signature) DO UPDATE SET
			request_id = EXCLUDED.request_id,
			client_id = EXCLUDED.client_id,
			subject = EXCLUDED.subject,
			requested_at = EXCLUDED.requested_at,
			requested_scope = EXCLUDED.requested_scope,
			granted_scope = EXCLUDED.granted_scope,
			requested_audience = EXCLUDED.requested_audience,
			granted_audience = EXCLUDED.granted_audience,
			form_data = EXCLUDED.form_data,
			session_data = EXCLUDED.session_data,
			active = TRUE,
			access_token_signature = EXCLUDED.access_token_signature,
			redirect_uri = EXCLUDED.redirect_uri,
			response_types = EXCLUDED.response_types,
			state = EXCLUDED.state,
			expires_at = EXCLUDED.expires_at`,
		kind, signature, req.GetID(), req.GetClient().GetID(), subject, req.GetRequestedAt().UTC(),
		mustJSON(req.GetRequestedScopes()), mustJSON(req.GetGrantedScopes()),
		mustJSON(req.GetRequestedAudience()), mustJSON(req.GetGrantedAudience()),
		req.GetRequestForm().Encode(), string(sessionJSON),
		nullStr(accessSig), nullStr(redirect), mustJSON(responseTypes), state, expires.UTC(),
	)
	return err
}

func (s *SQLStore) findSession(ctx context.Context, kind, signature string) (sessionRow, error) {
	var row sessionRow
	err := s.DB.QueryRowContext(ctx, `
		SELECT kind, signature, request_id, client_id, subject, requested_at,
		       requested_scope, granted_scope, requested_audience, granted_audience,
		       form_data, session_data, active, access_token_signature,
		       redirect_uri, response_types, state, expires_at
		FROM oauth_sessions WHERE kind = $1 AND signature = $2`, kind, signature,
	).Scan(
		&row.Kind, &row.Signature, &row.RequestID, &row.ClientID, &row.Subject, &row.RequestedAt,
		&row.RequestedScope, &row.GrantedScope, &row.RequestedAudience, &row.GrantedAudience,
		&row.FormData, &row.SessionData, &row.Active, &row.AccessTokenSignature,
		&row.RedirectURI, &row.ResponseTypes, &row.State, &row.ExpiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return sessionRow{}, fosite.ErrNotFound
	}
	return row, err
}

func (s *SQLStore) toRequest(ctx context.Context, row sessionRow, session fosite.Session) (*fosite.Request, error) {
	session, err := hydrateSession(row.SessionData, session)
	if err != nil {
		return nil, err
	}
	client, err := s.GetClient(ctx, row.ClientID)
	if err != nil {
		return nil, err
	}
	form, err := url.ParseQuery(row.FormData)
	if err != nil {
		return nil, err
	}
	return &fosite.Request{
		ID:                row.RequestID,
		RequestedAt:       row.RequestedAt,
		Client:            client,
		RequestedScope:    decodeArgs(row.RequestedScope),
		GrantedScope:      decodeArgs(row.GrantedScope),
		RequestedAudience: decodeArgs(row.RequestedAudience),
		GrantedAudience:   decodeArgs(row.GrantedAudience),
		Form:              form,
		Session:           session,
	}, nil
}

func (s *SQLStore) toAuthorizeRequest(ctx context.Context, row sessionRow, session fosite.Session) (*fosite.AuthorizeRequest, error) {
	base, err := s.toRequest(ctx, row, session)
	if err != nil {
		return nil, err
	}
	ar := &fosite.AuthorizeRequest{
		Request:       *base,
		ResponseTypes: decodeArgs(row.ResponseTypes),
		State:         row.State,
		ResponseMode:  fosite.ResponseModeDefault,
	}
	if row.RedirectURI.Valid && row.RedirectURI.String != "" {
		u, err := url.Parse(row.RedirectURI.String)
		if err != nil {
			return nil, err
		}
		ar.RedirectURI = u
	}
	return ar, nil
}

func hydrateSession(raw []byte, session fosite.Session) (fosite.Session, error) {
	if session == nil {
		session = &Session{DefaultSession: openid.NewDefaultSession()}
	} else if ss, ok := session.(*Session); ok && ss.DefaultSession == nil {
		ss.DefaultSession = openid.NewDefaultSession()
	}
	if len(raw) == 0 || string(raw) == "{}" {
		return session, nil
	}
	if err := json.Unmarshal(raw, session); err != nil {
		// Fallback: stored as openid.DefaultSession shape into our Session wrapper.
		if ss, ok := session.(*Session); ok {
			if ss.DefaultSession == nil {
				ss.DefaultSession = openid.NewDefaultSession()
			}
			if err2 := json.Unmarshal(raw, ss.DefaultSession); err2 != nil {
				return nil, err
			}
			return ss, nil
		}
		return nil, err
	}
	return session, nil
}

func expiresAt(req fosite.Requester, tokenType fosite.TokenType, fallback time.Duration) time.Time {
	if sess := req.GetSession(); sess != nil {
		if exp := sess.GetExpiresAt(tokenType); !exp.IsZero() {
			return exp.UTC()
		}
	}
	return time.Now().UTC().Add(fallback)
}

func decodeArgs(raw []byte) fosite.Arguments {
	if len(raw) == 0 {
		return fosite.Arguments{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		// legacy pipe-separated fallback
		s := strings.Trim(string(raw), `"`)
		if s == "" {
			return fosite.Arguments{}
		}
		return fosite.Arguments(strings.Split(s, "|"))
	}
	return fosite.Arguments(out)
}

func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
