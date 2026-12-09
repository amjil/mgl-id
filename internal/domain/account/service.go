package account

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/db"
	"github.com/google/uuid"
)

var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrDisabled        = errors.New("account disabled")
	ErrConflict        = errors.New("conflict")
	ErrNotPending      = errors.New("deletion not pending")
	ErrTokenExpired    = errors.New("token expired")
	ErrAlreadyVerified = errors.New("email already verified")
)

type Service struct {
	Store     *db.Store
	GraceDays int
}

type RegisterInput struct {
	Username    string
	Email       string
	Password    string
	DisplayName string
	// Optional registration review fields (set by auth handler).
	Status             string
	ReviewStatus       string
	RegistrationSource string
	RiskSignalsJSON    []byte
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (db.User, error) {
	username := strings.TrimSpace(in.Username)
	email := strings.TrimSpace(in.Email)
	display := strings.TrimSpace(in.DisplayName)

	if err := validateUsername(username); err != nil {
		return db.User{}, err
	}
	if err := validateEmail(email); err != nil {
		return db.User{}, err
	}
	if err := validatePassword(in.Password); err != nil {
		return db.User{}, err
	}

	hash, err := crypto.HashPassword(in.Password)
	if err != nil {
		return db.User{}, err
	}

	status := in.Status
	if status == "" {
		status = "active"
	}
	review := in.ReviewStatus
	if review == "" {
		review = "not_required"
	}

	u, err := s.Store.CreateUserFull(ctx, db.CreateUserInput{
		Username:           username,
		Email:              email,
		DisplayName:        display,
		PasswordHash:       hash,
		Status:             status,
		ReviewStatus:       review,
		TrustLevel:         "basic",
		RegistrationSource: in.RegistrationSource,
	})
	if errors.Is(err, db.ErrConflict) {
		return db.User{}, ErrConflict
	}
	if err != nil {
		return db.User{}, err
	}
	if review == "pending_review" && len(in.RiskSignalsJSON) > 0 {
		if err := s.Store.CreateRegistrationReview(ctx, u.ID, in.RiskSignalsJSON); err != nil {
			return db.User{}, err
		}
	} else if review == "pending_review" {
		if err := s.Store.CreateRegistrationReview(ctx, u.ID, []byte(`{"signals":[]}`)); err != nil {
			return db.User{}, err
		}
	}
	return u, nil
}

func (s *Service) Authenticate(ctx context.Context, login, password string) (db.User, error) {
	login = strings.TrimSpace(login)
	if login == "" || password == "" {
		return db.User{}, ErrUnauthorized
	}

	u, err := s.Store.GetUserByUsername(ctx, login)
	if errors.Is(err, db.ErrNotFound) {
		u, err = s.Store.GetUserByEmail(ctx, login)
	}
	if errors.Is(err, db.ErrNotFound) {
		return db.User{}, ErrUnauthorized
	}
	if err != nil {
		return db.User{}, err
	}
	// pending (awaiting registration review) may still authenticate.
	if u.Status != "active" && u.Status != "deletion_pending" && u.Status != "pending" {
		return db.User{}, ErrDisabled
	}

	hash, err := s.Store.GetPasswordHash(ctx, u.ID)
	if err != nil {
		return db.User{}, err
	}
	ok, err := crypto.VerifyPassword(hash, password)
	if err != nil || !ok {
		return db.User{}, ErrUnauthorized
	}
	_ = s.Store.TouchLastLogin(ctx, u.ID)
	return u, nil
}

func (s *Service) UpdateProfile(ctx context.Context, userID uuid.UUID, displayName string) error {
	displayName = strings.TrimSpace(displayName)
	if utf8.RuneCountInString(displayName) > 100 {
		return fmt.Errorf("%w: display name too long", ErrInvalidInput)
	}
	return s.Store.UpdateProfile(ctx, userID, displayName)
}

func (s *Service) grace() time.Duration {
	days := s.GraceDays
	if days <= 0 {
		days = 14
	}
	return time.Duration(days) * 24 * time.Hour
}

// RequestDeletion starts the cool-off window; the account is purged after GraceDays.
func (s *Service) RequestDeletion(ctx context.Context, userID uuid.UUID, password string) error {
	hash, err := s.Store.GetPasswordHash(ctx, userID)
	if err != nil {
		return err
	}
	ok, err := crypto.VerifyPassword(hash, password)
	if err != nil || !ok {
		return ErrUnauthorized
	}
	when := time.Now().UTC().Add(s.grace())
	if err := s.Store.ScheduleDeletion(ctx, userID, when); err != nil {
		return err
	}
	_ = s.Store.RevokeOAuthSessionsBySubject(ctx, userID.String())
	return s.Store.RevokeAllSessions(ctx, userID)
}

// CancelDeletion restores the account during the cool-off window.
func (s *Service) CancelDeletion(ctx context.Context, userID uuid.UUID) error {
	if err := s.Store.CancelDeletion(ctx, userID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotPending
		}
		return err
	}
	return nil
}

// PurgeDueDeletions hard-deletes accounts whose cool-off has elapsed.
func (s *Service) PurgeDueDeletions(ctx context.Context, limit int) (int, error) {
	users, err := s.Store.ListUsersDueForPurge(ctx, limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range users {
		_ = s.Store.RevokeOAuthSessionsBySubject(ctx, u.ID.String())
		if err := s.Store.PurgeUser(ctx, u.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Service) VerifyPassword(ctx context.Context, userID uuid.UUID, password string) error {
	hash, err := s.Store.GetPasswordHash(ctx, userID)
	if err != nil {
		return err
	}
	ok, err := crypto.VerifyPassword(hash, password)
	if err != nil || !ok {
		return ErrUnauthorized
	}
	return nil
}

func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, current, next string) error {
	if err := validatePassword(next); err != nil {
		return err
	}
	hash, err := s.Store.GetPasswordHash(ctx, userID)
	if err != nil {
		return err
	}
	ok, err := crypto.VerifyPassword(hash, current)
	if err != nil || !ok {
		return ErrUnauthorized
	}
	newHash, err := crypto.HashPassword(next)
	if err != nil {
		return err
	}
	return s.Store.UpdatePassword(ctx, userID, newHash)
}

func (s *Service) RequestPasswordReset(ctx context.Context, login string) (rawToken string, user db.User, err error) {
	login = strings.TrimSpace(login)
	u, err := s.Store.GetUserByUsername(ctx, login)
	if errors.Is(err, db.ErrNotFound) {
		u, err = s.Store.GetUserByEmail(ctx, login)
	}
	if errors.Is(err, db.ErrNotFound) {
		// Do not reveal whether the account exists.
		return "", db.User{}, nil
	}
	if err != nil {
		return "", db.User{}, err
	}
	raw, hash, err := crypto.NewToken(32)
	if err != nil {
		return "", db.User{}, err
	}
	if err := s.Store.CreatePasswordReset(ctx, u.ID, hash, resetExpiry()); err != nil {
		return "", db.User{}, err
	}
	return raw, u, nil
}

func (s *Service) ResetPassword(ctx context.Context, rawToken, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	userID, err := s.Store.ConsumePasswordReset(ctx, crypto.HashToken(rawToken))
	if errors.Is(err, db.ErrNotFound) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	hash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.Store.UpdatePassword(ctx, userID, hash)
}

// RequestEmailVerification creates a 24h token for the user's current email.
func (s *Service) RequestEmailVerification(ctx context.Context, userID uuid.UUID) (rawToken string, email string, err error) {
	u, err := s.Store.GetUserByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if u.EmailVerified() {
		return "", u.Email, ErrAlreadyVerified
	}
	raw, hash, err := crypto.NewToken(32)
	if err != nil {
		return "", "", err
	}
	emailHash := crypto.HashEmail(u.EmailNormalized)
	if err := s.Store.CreateEmailVerification(ctx, u.ID, hash, emailHash, emailVerifyExpiry()); err != nil {
		return "", "", err
	}
	return raw, u.Email, nil
}

// VerifyEmail consumes a token and marks the matching email verified.
func (s *Service) VerifyEmail(ctx context.Context, rawToken string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return ErrTokenExpired
	}
	userID, emailHash, err := s.Store.ConsumeEmailVerification(ctx, crypto.HashToken(rawToken))
	if errors.Is(err, db.ErrNotFound) {
		return ErrTokenExpired
	}
	if err != nil {
		return err
	}
	u, err := s.Store.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if crypto.HashEmail(u.EmailNormalized) != emailHash {
		return ErrTokenExpired
	}
	if u.EmailVerified() {
		return nil
	}
	if err := s.Store.MarkEmailVerifiedNormalized(ctx, userID, u.EmailNormalized); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrTokenExpired
		}
		return err
	}
	return nil
}

func validateUsername(u string) error {
	if len(u) < 3 || len(u) > 32 {
		return fmt.Errorf("%w: username length", ErrInvalidInput)
	}
	for _, r := range u {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			return fmt.Errorf("%w: username chars", ErrInvalidInput)
		}
	}
	return nil
}

func validateEmail(email string) error {
	if _, err := mail.ParseAddress(email); err != nil {
		return fmt.Errorf("%w: email", ErrInvalidInput)
	}
	return nil
}

func validatePassword(p string) error {
	if utf8.RuneCountInString(p) < 12 {
		return fmt.Errorf("%w: password too short", ErrInvalidInput)
	}
	return nil
}
