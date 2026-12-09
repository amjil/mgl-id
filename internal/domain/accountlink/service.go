package accountlink

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidProvider = errors.New("invalid provider")
	ErrAlreadyLinked   = errors.New("already linked")
	ErrNotFound        = errors.New("not found")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrInvalidToken    = errors.New("invalid token")
	ErrConflict        = errors.New("conflict")
)

type Provider struct {
	ID           string
	Name         string
	LinkStartURL string
	ClientName   string
}

type Link struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	Provider       string
	ExternalUserID string
	OAuthClientID  sql.NullString
	UnlinkedAt     sql.NullTime
	CreatedAt      time.Time
}

type InitiationResult struct {
	Token       string
	Nonce       string
	Provider    string
	RedirectURL string
	ExpiresAt   time.Time
}

type ProviderView struct {
	ID     string
	Name   string
	Linked bool
	Link   *Link
}

type Service struct {
	DB      *sql.DB
	Clients *oauth.ClientRepo
}

func DefaultProviders() []Provider {
	return []Provider{
		{
			ID:           "xamt",
			Name:         "Xamt",
			ClientName:   "Xamt",
			LinkStartURL: getenv("XAMT_LINK_START_URL", "http://100.64.0.8:4002/account/link"),
		},
		{
			ID:           "nomio",
			Name:         "Nomio",
			ClientName:   "Nomio",
			LinkStartURL: getenv("NOMIO_LINK_START_URL", "http://100.64.0.6:4000/account/link"),
		},
	}
}

func (s *Service) Provider(id string) (Provider, bool) {
	for _, p := range DefaultProviders() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Link, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, user_id, provider, external_user_id, oauth_client_id, unlinked_at, created_at
		FROM account_links
		WHERE user_id = $1 AND unlinked_at IS NULL
		ORDER BY provider`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.ID, &l.UserID, &l.Provider, &l.ExternalUserID, &l.OAuthClientID, &l.UnlinkedAt, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) ProviderViews(ctx context.Context, userID uuid.UUID) ([]ProviderView, error) {
	links, err := s.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	byProv := map[string]Link{}
	for _, l := range links {
		byProv[l.Provider] = l
	}
	var out []ProviderView
	for _, p := range DefaultProviders() {
		v := ProviderView{ID: p.ID, Name: p.Name}
		if l, ok := byProv[p.ID]; ok {
			cp := l
			v.Linked = true
			v.Link = &cp
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) Initiate(ctx context.Context, userID uuid.UUID, providerID string) (InitiationResult, error) {
	p, ok := s.Provider(providerID)
	if !ok {
		return InitiationResult{}, ErrInvalidProvider
	}
	existing, err := s.activeLink(ctx, userID, providerID)
	if err != nil {
		return InitiationResult{}, err
	}
	if existing != nil {
		return InitiationResult{}, ErrAlreadyLinked
	}

	raw, hash, err := crypto.NewToken(32)
	if err != nil {
		return InitiationResult{}, err
	}
	nonceRaw, _, err := crypto.NewToken(16)
	if err != nil {
		return InitiationResult{}, err
	}
	expires := time.Now().Add(10 * time.Minute)

	var clientID sql.NullString
	if s.Clients != nil {
		if rec, err := s.Clients.GetByName(ctx, p.ClientName); err == nil {
			clientID = sql.NullString{String: rec.ID, Valid: true}
		}
	}

	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO account_link_initiations (user_id, provider, token_hash, nonce, oauth_client_id, redirect_url, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		userID, providerID, hash, nonceRaw, clientID, p.LinkStartURL, expires,
	)
	if err != nil {
		return InitiationResult{}, err
	}

	u, err := url.Parse(p.LinkStartURL)
	if err != nil {
		return InitiationResult{}, err
	}
	q := u.Query()
	q.Set("token", raw)
	q.Set("provider", providerID)
	u.RawQuery = q.Encode()

	return InitiationResult{
		Token:       raw,
		Nonce:       nonceRaw,
		Provider:    providerID,
		RedirectURL: u.String(),
		ExpiresAt:   expires,
	}, nil
}

func (s *Service) Confirm(ctx context.Context, clientID, clientSecret, initiationToken, externalUserID, nonce string) (Link, error) {
	if strings.TrimSpace(initiationToken) == "" || strings.TrimSpace(externalUserID) == "" {
		return Link{}, ErrInvalidToken
	}
	rec, err := s.Clients.GetByID(ctx, clientID)
	if err != nil {
		return Link{}, ErrUnauthorized
	}
	if bcrypt.CompareHashAndPassword([]byte(rec.SecretHash), []byte(clientSecret)) != nil {
		return Link{}, ErrUnauthorized
	}
	provider := strings.ToLower(strings.TrimSpace(rec.Provider))
	if _, ok := s.Provider(provider); !ok {
		for _, p := range DefaultProviders() {
			if strings.EqualFold(p.ClientName, rec.Name) {
				provider = p.ID
				break
			}
		}
	}
	if _, ok := s.Provider(provider); !ok {
		return Link{}, ErrInvalidProvider
	}

	var (
		initID      uuid.UUID
		userID      uuid.UUID
		prov        string
		storedNonce string
		oauthCID    sql.NullString
		expires     time.Time
		consumed    sql.NullTime
	)
	err = s.DB.QueryRowContext(ctx, `
		SELECT id, user_id, provider, nonce, oauth_client_id, expires_at, consumed_at
		FROM account_link_initiations WHERE token_hash = $1`, crypto.HashToken(initiationToken),
	).Scan(&initID, &userID, &prov, &storedNonce, &oauthCID, &expires, &consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrInvalidToken
	}
	if err != nil {
		return Link{}, err
	}
	if consumed.Valid || time.Now().After(expires) {
		return Link{}, ErrInvalidToken
	}
	if prov != provider {
		return Link{}, ErrConflict
	}
	if nonce != "" && nonce != storedNonce {
		return Link{}, ErrUnauthorized
	}
	if oauthCID.Valid && oauthCID.String != "" && oauthCID.String != clientID {
		return Link{}, ErrUnauthorized
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE account_link_initiations SET consumed_at = now() WHERE id = $1`, initID); err != nil {
		return Link{}, err
	}

	linkID := uuid.New()
	var link Link
	err = tx.QueryRowContext(ctx, `
		INSERT INTO account_links (id, user_id, provider, external_user_id, oauth_client_id)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id, user_id, provider, external_user_id, oauth_client_id, unlinked_at, created_at`,
		linkID, userID, provider, externalUserID, clientID,
	).Scan(&link.ID, &link.UserID, &link.Provider, &link.ExternalUserID, &link.OAuthClientID, &link.UnlinkedAt, &link.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return Link{}, ErrAlreadyLinked
		}
		return Link{}, err
	}
	if err := tx.Commit(); err != nil {
		return Link{}, err
	}
	return link, nil
}

func (s *Service) Unlink(ctx context.Context, userID, linkID uuid.UUID) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE account_links SET unlinked_at = now(), updated_at = now()
		WHERE id = $1 AND user_id = $2 AND unlinked_at IS NULL`, linkID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) activeLink(ctx context.Context, userID uuid.UUID, provider string) (*Link, error) {
	var l Link
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, user_id, provider, external_user_id, oauth_client_id, unlinked_at, created_at
		FROM account_links WHERE user_id = $1 AND provider = $2 AND unlinked_at IS NULL`,
		userID, provider,
	).Scan(&l.ID, &l.UserID, &l.Provider, &l.ExternalUserID, &l.OAuthClientID, &l.UnlinkedAt, &l.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
