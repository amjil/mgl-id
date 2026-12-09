package oauth

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// ArchivePublicJWK stores a retired signing public key for the JWKS overlap window.
func ArchivePublicJWK(ctx context.Context, db *sql.DB, jwk JWK, expiresAt time.Time) error {
	raw, err := json.Marshal(jwk)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO jwks_retired_keys (kid, jwk, expires_at)
		VALUES ($1, $2::jsonb, $3)
		ON CONFLICT (kid) DO UPDATE SET expires_at = EXCLUDED.expires_at, jwk = EXCLUDED.jwk`,
		jwk.Kid, string(raw), expiresAt.UTC())
	return err
}

// ListActiveRetiredJWKs returns public keys still within the overlap window.
func ListActiveRetiredJWKs(ctx context.Context, db *sql.DB) ([]JWK, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT jwk FROM jwks_retired_keys WHERE expires_at > now() ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []JWK
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var j JWK
		if err := json.Unmarshal(raw, &j); err != nil {
			continue
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// CleanupExpiredRetiredJWKs deletes keys past the overlap window.
func CleanupExpiredRetiredJWKs(ctx context.Context, db *sql.DB) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM jwks_retired_keys WHERE expires_at <= now()`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
