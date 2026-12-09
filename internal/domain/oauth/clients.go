package oauth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/ory/fosite"
	"golang.org/x/crypto/bcrypt"
)

func uuidNew() string { return uuid.NewString() }

type ClientRecord struct {
	ID            string
	Name          string
	SecretHash    string
	RedirectURIs  []string
	GrantTypes    []string
	ResponseTypes []string
	Scopes        []string
	Public        bool
	Provider      string
}

type ClientRepo struct {
	DB *sql.DB
}

func (r *ClientRepo) Upsert(ctx context.Context, rec ClientRecord, plaintextSecret string) (ClientRecord, error) {
	hash := rec.SecretHash
	if plaintextSecret != "" {
		b, err := bcrypt.GenerateFromPassword([]byte(plaintextSecret), bcrypt.DefaultCost)
		if err != nil {
			return ClientRecord{}, err
		}
		hash = string(b)
	}
	if hash == "" {
		return ClientRecord{}, fmt.Errorf("secret required")
	}
	rec.SecretHash = hash
	if len(rec.GrantTypes) == 0 {
		rec.GrantTypes = []string{"authorization_code", "refresh_token"}
	}
	if len(rec.ResponseTypes) == 0 {
		rec.ResponseTypes = []string{"code"}
	}
	if len(rec.Scopes) == 0 {
		rec.Scopes = []string{"openid", "profile", "email", "offline_access"}
	}

	_, err := r.DB.ExecContext(ctx, `
		INSERT INTO oauth_clients (id, name, secret_hash, redirect_uris, grant_types, response_types, scopes, public, provider)
		VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6::jsonb,$7::jsonb,$8,$9)
		ON CONFLICT (name) DO UPDATE SET
			redirect_uris = EXCLUDED.redirect_uris,
			grant_types = EXCLUDED.grant_types,
			response_types = EXCLUDED.response_types,
			scopes = EXCLUDED.scopes,
			public = EXCLUDED.public,
			provider = EXCLUDED.provider,
			updated_at = now()`,
		rec.ID, rec.Name, rec.SecretHash,
		mustJSON(rec.RedirectURIs), mustJSON(rec.GrantTypes),
		mustJSON(rec.ResponseTypes), mustJSON(rec.Scopes),
		rec.Public, rec.Provider,
	)
	if err != nil {
		return ClientRecord{}, err
	}
	return r.GetByName(ctx, rec.Name)
}

func (r *ClientRepo) GetByName(ctx context.Context, name string) (ClientRecord, error) {
	return r.scanOne(ctx, `SELECT id, name, secret_hash, redirect_uris, grant_types, response_types, scopes, public, provider
		FROM oauth_clients WHERE name = $1`, name)
}

func (r *ClientRepo) GetByID(ctx context.Context, id string) (ClientRecord, error) {
	return r.scanOne(ctx, `SELECT id, name, secret_hash, redirect_uris, grant_types, response_types, scopes, public, provider
		FROM oauth_clients WHERE id = $1`, id)
}

func (r *ClientRepo) List(ctx context.Context) ([]ClientRecord, error) {
	rows, err := r.DB.QueryContext(ctx, `
		SELECT id, name, secret_hash, redirect_uris, grant_types, response_types, scopes, public, provider
		FROM oauth_clients ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientRecord
	for rows.Next() {
		rec, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *ClientRepo) scanOne(ctx context.Context, q string, arg any) (ClientRecord, error) {
	row := r.DB.QueryRowContext(ctx, q, arg)
	rec, err := scanClient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ClientRecord{}, fosite.ErrNotFound
	}
	return rec, err
}

type scannable interface {
	Scan(dest ...any) error
}

func scanClient(row scannable) (ClientRecord, error) {
	var rec ClientRecord
	var redirect, grants, responses, scopes []byte
	err := row.Scan(&rec.ID, &rec.Name, &rec.SecretHash, &redirect, &grants, &responses, &scopes, &rec.Public, &rec.Provider)
	if err != nil {
		return ClientRecord{}, err
	}
	_ = json.Unmarshal(redirect, &rec.RedirectURIs)
	_ = json.Unmarshal(grants, &rec.GrantTypes)
	_ = json.Unmarshal(responses, &rec.ResponseTypes)
	_ = json.Unmarshal(scopes, &rec.Scopes)
	return rec, nil
}

func (r *ClientRepo) ToFosite(rec ClientRecord) *fosite.DefaultClient {
	return &fosite.DefaultClient{
		ID:            rec.ID,
		Secret:        []byte(rec.SecretHash),
		RedirectURIs:  rec.RedirectURIs,
		ResponseTypes: rec.ResponseTypes,
		GrantTypes:    rec.GrantTypes,
		Scopes:        rec.Scopes,
		Public:        rec.Public,
	}
}

func (r *ClientRepo) UpdateRedirectURIs(ctx context.Context, id string, uris []string) error {
	res, err := r.DB.ExecContext(ctx, `
		UPDATE oauth_clients SET redirect_uris = $2::jsonb, updated_at = now() WHERE id = $1`,
		id, mustJSON(uris))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fosite.ErrNotFound
	}
	return nil
}

func (r *ClientRepo) RotateSecret(ctx context.Context, id, plaintextSecret string) error {
	b, err := bcrypt.GenerateFromPassword([]byte(plaintextSecret), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	res, err := r.DB.ExecContext(ctx, `
		UPDATE oauth_clients SET secret_hash = $2, updated_at = now() WHERE id = $1`, id, string(b))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fosite.ErrNotFound
	}
	return nil
}

func (r *ClientRepo) Create(ctx context.Context, name string, uris []string, plaintextSecret string) (ClientRecord, error) {
	return r.Upsert(ctx, ClientRecord{
		ID:           uuidNew(),
		Name:         name,
		RedirectURIs: uris,
		Provider:     "custom",
	}, plaintextSecret)
}

type ConsentRepo struct {
	DB *sql.DB
}

func (r *ConsentRepo) Has(ctx context.Context, userID, clientID string, scopes []string) (bool, error) {
	var raw []byte
	err := r.DB.QueryRowContext(ctx, `
		SELECT scopes FROM oauth_consents WHERE user_id = $1 AND client_id = $2`, userID, clientID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var stored []string
	_ = json.Unmarshal(raw, &stored)
	set := map[string]struct{}{}
	for _, s := range stored {
		set[s] = struct{}{}
	}
	for _, s := range scopes {
		if s == "" {
			continue
		}
		if _, ok := set[s]; !ok {
			return false, nil
		}
	}
	return true, nil
}

func (r *ConsentRepo) Save(ctx context.Context, userID, clientID string, scopes []string) error {
	_, err := r.DB.ExecContext(ctx, `
		INSERT INTO oauth_consents (user_id, client_id, scopes)
		VALUES ($1::uuid, $2, $3::jsonb)
		ON CONFLICT (user_id, client_id) DO UPDATE SET scopes = EXCLUDED.scopes, updated_at = now()`,
		userID, clientID, mustJSON(scopes),
	)
	return err
}

type ConsentRecord struct {
	ID        string
	UserID    string
	ClientID  string
	ClientName string
	Scopes    []string
	UpdatedAt time.Time
}

func (r *ConsentRepo) ListForUser(ctx context.Context, userID string) ([]ConsentRecord, error) {
	rows, err := r.DB.QueryContext(ctx, `
		SELECT c.id::text, c.user_id::text, c.client_id, coalesce(cl.name, c.client_id), c.scopes, c.updated_at
		FROM oauth_consents c
		LEFT JOIN oauth_clients cl ON cl.id = c.client_id
		WHERE c.user_id = $1::uuid
		ORDER BY c.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConsentRecord
	for rows.Next() {
		var rec ConsentRecord
		var raw []byte
		if err := rows.Scan(&rec.ID, &rec.UserID, &rec.ClientID, &rec.ClientName, &raw, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &rec.Scopes)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *ConsentRepo) Delete(ctx context.Context, userID, clientID string) error {
	res, err := r.DB.ExecContext(ctx, `
		DELETE FROM oauth_consents WHERE user_id = $1::uuid AND client_id = $2`, userID, clientID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fosite.ErrNotFound
	}
	return nil
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}
