package account

import (
	"context"
	"os"

	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/db"
)

type SeededAdmin struct {
	Username string
	Password string
	Created  bool
}

func SeedAdminUser(ctx context.Context, store *db.Store) (SeededAdmin, error) {
	username := getenv("ADMIN_USERNAME", "admin")
	email := getenv("ADMIN_EMAIL", "admin@localhost")
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		password = "admin-change-me-now"
	}
	hash, err := crypto.HashPassword(password)
	if err != nil {
		return SeededAdmin{}, err
	}
	u, isNew, err := store.EnsureAdminUser(ctx, username, email, "Admin", hash)
	if err != nil {
		return SeededAdmin{}, err
	}
	out := SeededAdmin{Username: u.Username, Created: isNew}
	if isNew {
		out.Password = password
	} else {
		out.Password = "(unchanged)"
	}
	return out, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
