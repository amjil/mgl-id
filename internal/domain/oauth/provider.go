package oauth

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"time"

	"github.com/ory/fosite"
	"github.com/ory/fosite/compose"
)

type Provider struct {
	OAuth2   fosite.OAuth2Provider
	Store    *SQLStore
	Clients  *ClientRepo
	Consents *ConsentRepo
	DB       *sql.DB
	Key      *rsa.PrivateKey
	KeyID    string
	Issuer   string
	Config   *fosite.Config
}

func NewProvider(issuer string, key *rsa.PrivateKey, db *sql.DB, clients *ClientRepo, consents *ConsentRepo, globalSecret []byte) (*Provider, error) {
	if len(globalSecret) < 32 {
		return nil, fmt.Errorf("HMAC global secret must be at least 32 bytes")
	}
	cfg := &fosite.Config{
		AccessTokenLifespan:        time.Hour,
		RefreshTokenLifespan:       30 * 24 * time.Hour,
		AuthorizeCodeLifespan:      10 * time.Minute,
		IDTokenLifespan:            time.Hour,
		GlobalSecret:               globalSecret,
		SendDebugMessagesToClients: true,
		// Fosite's default only allows http:// for *.localhost. Dev RPs on
		// Tailscale/LAN (e.g. http://100.64.0.8:4002/...) need a wider check.
		RedirectSecureChecker: allowPrivateHTTPRedirects,
	}
	store := NewSQLStore(db, clients)
	oauth2 := compose.ComposeAllEnabled(cfg, store, key)

	kid := keyIDFromPublic(&key.PublicKey)
	p := &Provider{
		OAuth2:   oauth2,
		Store:    store,
		Clients:  clients,
		Consents: consents,
		DB:       db,
		Key:      key,
		KeyID:    kid,
		Issuer:   issuer,
		Config:   cfg,
	}
	return p, nil
}

// ReloadClients is a no-op for correctness: clients are loaded from Postgres on each GetClient.
// Kept so admin handlers can call it after mutations without changing call sites.
func (p *Provider) ReloadClients(ctx context.Context) error {
	_, err := p.Clients.List(ctx)
	return err
}

func (p *Provider) ClientCount(ctx context.Context) (int, error) {
	list, err := p.Clients.List(ctx)
	if err != nil {
		return 0, err
	}
	return len(list), nil
}

type JWKSet struct {
	Keys []JWK `json:"keys"`
}

type JWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

func (p *Provider) CurrentPublicJWK() JWK {
	pub := &p.Key.PublicKey
	return JWK{
		Kty: "RSA",
		Use: "sig",
		Kid: p.KeyID,
		Alg: "RS256",
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func (p *Provider) JWKS(ctx context.Context) JWKSet {
	keys := []JWK{p.CurrentPublicJWK()}
	if p.DB != nil {
		retired, err := ListActiveRetiredJWKs(ctx, p.DB)
		if err == nil {
			seen := map[string]struct{}{p.KeyID: {}}
			for _, j := range retired {
				if _, ok := seen[j.Kid]; ok {
					continue
				}
				seen[j.Kid] = struct{}{}
				keys = append(keys, j)
			}
		}
	}
	return JWKSet{Keys: keys}
}

func keyIDFromPublic(pub *rsa.PublicKey) string {
	sum := sha256.Sum256(pub.N.Bytes())
	return base64.RawURLEncoding.EncodeToString(sum[:8])
}

// allowPrivateHTTPRedirects extends fosite.IsRedirectURISecure so http redirect
// URIs are also accepted for private / CGNAT hosts used on LAN and Tailscale.
func allowPrivateHTTPRedirects(ctx context.Context, redirectURI *url.URL) bool {
	if fosite.IsRedirectURISecure(ctx, redirectURI) {
		return true
	}
	if redirectURI == nil || redirectURI.Scheme != "http" {
		return false
	}
	return isPrivateOrCGNATHost(redirectURI.Hostname())
}

func isPrivateOrCGNATHost(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Tailscale / CGNAT: 100.64.0.0/10 (IsPrivate does not cover this range).
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}
	return false
}
