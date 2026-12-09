package account

import (
	"testing"
	"time"

	"github.com/amjil/mgl-id/internal/crypto"
)

func TestEmailVerifyExpiry(t *testing.T) {
	exp := emailVerifyExpiry()
	if time.Until(exp) < 23*time.Hour || time.Until(exp) > 25*time.Hour {
		t.Fatalf("unexpected expiry distance: %v", time.Until(exp))
	}
}

func TestHashEmailStable(t *testing.T) {
	a := crypto.HashEmail("user@example.com")
	b := crypto.HashEmail("user@example.com")
	if a == "" || a != b {
		t.Fatalf("hash unstable: %q %q", a, b)
	}
	if crypto.HashEmail("other@example.com") == a {
		t.Fatal("different emails hashed equal")
	}
}
