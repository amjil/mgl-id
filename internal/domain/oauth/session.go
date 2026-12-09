package oauth

import (
	"time"

	"github.com/ory/fosite"
	"github.com/ory/fosite/handler/openid"
	"github.com/ory/fosite/token/jwt"
)

// Session is the OpenID Connect session attached to authorize/token requests.
type Session struct {
	*openid.DefaultSession
}

func NewSession(subject, username, email, displayName string, authTime time.Time, emailVerified bool) *Session {
	return &Session{
		DefaultSession: &openid.DefaultSession{
			Claims: &jwt.IDTokenClaims{
				Subject:     subject,
				Issuer:      "", // filled by strategy from config
				IssuedAt:    time.Now().UTC(),
				AuthTime:    authTime.UTC(),
				RequestedAt: time.Now().UTC(),
				Extra: map[string]interface{}{
					"preferred_username": username,
					"email":              email,
					"name":               displayName,
					"email_verified":     emailVerified,
				},
			},
			Headers: &jwt.Headers{
				Extra: map[string]interface{}{},
			},
			Subject: subject,
		},
	}
}

func (s *Session) Clone() fosite.Session {
	if s == nil {
		return nil
	}
	cp := *s
	if s.DefaultSession != nil {
		ds := *s.DefaultSession
		if s.Claims != nil {
			c := *s.Claims
			ds.Claims = &c
		}
		if s.Headers != nil {
			h := *s.Headers
			ds.Headers = &h
		}
		cp.DefaultSession = &ds
	}
	return &cp
}
