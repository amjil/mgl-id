package mfa

import (
	"context"
	"fmt"
	"time"

	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/db"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
)

type Service struct {
	Store *db.Store
	Key   []byte
	Issuer string
}

func (s *Service) BeginSetup(ctx context.Context, user db.User) (secret, otpauthURL string, err error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      s.Issuer,
		AccountName: user.Username,
	})
	if err != nil {
		return "", "", err
	}
	if err := s.Store.SetTOTPPending(ctx, user.ID, key.Secret()); err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

func (s *Service) ConfirmSetup(ctx context.Context, user db.User, code string) error {
	if !user.TotpPendingSecret.Valid || user.TotpPendingSecret.String == "" {
		return fmt.Errorf("no pending mfa setup")
	}
	secret := user.TotpPendingSecret.String
	if !totp.Validate(code, secret) {
		return fmt.Errorf("invalid code")
	}
	enc, err := crypto.EncryptString(s.Key, secret)
	if err != nil {
		return err
	}
	return s.Store.EnableTOTP(ctx, user.ID, enc)
}

func (s *Service) Disable(ctx context.Context, user db.User, code string) error {
	ok, err := s.ValidateUser(user, code)
	if err != nil || !ok {
		return fmt.Errorf("invalid code")
	}
	return s.Store.DisableTOTP(ctx, user.ID)
}

func (s *Service) ValidateUser(user db.User, code string) (bool, error) {
	if !user.MFAEnabled() {
		return false, fmt.Errorf("mfa not enabled")
	}
	secret, err := crypto.DecryptString(s.Key, user.TotpSecretEncrypted.String)
	if err != nil {
		return false, err
	}
	return totp.Validate(code, secret), nil
}

func (s *Service) Reload(ctx context.Context, id uuid.UUID) (db.User, error) {
	return s.Store.GetUserByID(ctx, id)
}

const PendingCookie = "mgl_mfa_pending"
const PendingTTL = 5 * time.Minute
