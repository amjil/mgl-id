package oauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
)

type SeededClient struct {
	Name   string
	ID     string
	Secret string
}

func SeedProductClients(ctx context.Context, repo *ClientRepo) ([]SeededClient, error) {
	defs := []struct {
		Name     string
		Provider string
		URIs     []string
		EnvKey   string
	}{
		{
			Name:     "Xamt",
			Provider: "xamt",
			EnvKey:   "XAMT_REDIRECT_URIS",
			URIs: []string{
				"http://100.64.0.8:4002/auth/mgl/callback",
				"http://100.64.0.8:4002/settings/account/identities/mgl/callback",
				"http://localhost:4002/auth/mgl/callback",
				"http://localhost:4002/settings/account/identities/mgl/callback",
				"http://127.0.0.1:4002/auth/mgl/callback",
				"http://127.0.0.1:4002/settings/account/identities/mgl/callback",
			},
		},
		{
			Name:     "Nomio",
			Provider: "nomio",
			EnvKey:   "NOMIO_REDIRECT_URIS",
			URIs: []string{
				"http://100.64.0.6:4000/oauth/callback",
				"http://localhost:4000/oauth/callback",
				"http://127.0.0.1:4000/oauth/callback",
			},
		},
		{
			Name:     "Dev",
			Provider: "dev",
			EnvKey:   "DEV_REDIRECT_URIS",
			URIs: []string{
				"http://127.0.0.1:14004/dev/callback",
				"http://localhost:14004/dev/callback",
			},
		},
	}

	var out []SeededClient
	for _, d := range defs {
		uris := d.URIs
		if v := os.Getenv(d.EnvKey); v != "" {
			uris = splitCSV(v)
		}
		existing, err := repo.GetByName(ctx, d.Name)
		if err == nil {
			existing.RedirectURIs = uris
			existing.Provider = d.Provider
			rec, err := repo.Upsert(ctx, existing, "")
			if err != nil {
				return nil, err
			}
			out = append(out, SeededClient{Name: rec.Name, ID: rec.ID, Secret: "(unchanged)"})
			continue
		}

		secret, err := randomSecret(24)
		if err != nil {
			return nil, err
		}
		rec, err := repo.Upsert(ctx, ClientRecord{
			ID:           uuid.NewString(),
			Name:         d.Name,
			RedirectURIs: uris,
			Provider:     d.Provider,
		}, secret)
		if err != nil {
			return nil, fmt.Errorf("seed %s: %w", d.Name, err)
		}
		out = append(out, SeededClient{Name: rec.Name, ID: rec.ID, Secret: secret})
	}
	return out, nil
}

func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func randomSecret(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
