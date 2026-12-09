package oauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"time"
)

// LoadOrGenerateRSAKey loads PEM from OIDC_RSA_PRIVATE_KEY / path, or generates ephemeral RSA-2048.
func LoadOrGenerateRSAKey() (*rsa.PrivateKey, error) {
	if pemStr := os.Getenv("OIDC_RSA_PRIVATE_KEY"); pemStr != "" {
		return parseRSAPrivateKey([]byte(pemStr))
	}
	if path := os.Getenv("OIDC_RSA_PRIVATE_KEY_FILE"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read OIDC_RSA_PRIVATE_KEY_FILE: %w", err)
		}
		return parseRSAPrivateKey(b)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate rsa: %w", err)
	}
	return key, nil
}

// EncodeRSAPrivateKeyPEM returns PKCS#1 PEM for the private key.
func EncodeRSAPrivateKeyPEM(key *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
}

// RotateSigningKeyResult is returned by RotateSigningKey.
type RotateSigningKeyResult struct {
	OldKeyID  string
	NewKeyID  string
	NewPEMP   string
	KeyFile   string
	ExpiresAt time.Time
}

// RotateSigningKey archives the current public key into jwks_retired_keys, generates a new
// RSA key, and writes it to keyOut (or OIDC_RSA_PRIVATE_KEY_FILE). Restart the server afterward.
func RotateSigningKey(ctx context.Context, db *sql.DB, overlap time.Duration, keyOut string) (RotateSigningKeyResult, error) {
	if overlap <= 0 {
		overlap = time.Hour
	}
	oldKey, err := LoadOrGenerateRSAKey()
	if err != nil {
		return RotateSigningKeyResult{}, err
	}
	oldKid := keyIDFromPublic(&oldKey.PublicKey)
	oldJWK := JWK{
		Kty: "RSA",
		Use: "sig",
		Kid: oldKid,
		Alg: "RS256",
		N:   base64.RawURLEncoding.EncodeToString(oldKey.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(oldKey.E)).Bytes()),
	}
	expiresAt := time.Now().UTC().Add(overlap)
	if err := ArchivePublicJWK(ctx, db, oldJWK, expiresAt); err != nil {
		return RotateSigningKeyResult{}, fmt.Errorf("archive jwk: %w", err)
	}

	newKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return RotateSigningKeyResult{}, fmt.Errorf("generate rsa: %w", err)
	}
	pemBytes := EncodeRSAPrivateKeyPEM(newKey)
	if keyOut == "" {
		keyOut = os.Getenv("OIDC_RSA_PRIVATE_KEY_FILE")
	}
	if keyOut != "" {
		if err := os.WriteFile(keyOut, pemBytes, 0o600); err != nil {
			return RotateSigningKeyResult{}, fmt.Errorf("write key file: %w", err)
		}
	}

	return RotateSigningKeyResult{
		OldKeyID:  oldKid,
		NewKeyID:  keyIDFromPublic(&newKey.PublicKey),
		NewPEMP:   string(pemBytes),
		KeyFile:   keyOut,
		ExpiresAt: expiresAt,
	}, nil
}

func parseRSAPrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, fmt.Errorf("no PEM block found")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA private key")
	}
	return key, nil
}
