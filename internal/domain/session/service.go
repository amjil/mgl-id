package session

import (
	"context"
	"errors"
	"time"

	"github.com/amjil/mgl-id/internal/crypto"
	"github.com/amjil/mgl-id/internal/db"
	"github.com/google/uuid"
)

const (
	CookieName = "mgl_id_session"
	TTL        = 30 * 24 * time.Hour
)

var ErrInvalid = errors.New("invalid session")

type Service struct {
	Store *db.Store
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, ip, ua string) (rawToken string, sess db.Session, err error) {
	raw, hash, err := crypto.NewToken(32)
	if err != nil {
		return "", db.Session{}, err
	}
	sess, err = s.Store.CreateSession(ctx, userID, hash, ip, ua, time.Now().Add(TTL))
	if err != nil {
		return "", db.Session{}, err
	}
	return raw, sess, nil
}

func (s *Service) Resolve(ctx context.Context, rawToken string) (db.Session, db.User, error) {
	if rawToken == "" {
		return db.Session{}, db.User{}, ErrInvalid
	}
	sess, user, err := s.Store.GetSessionByTokenHash(ctx, crypto.HashToken(rawToken))
	if errors.Is(err, db.ErrNotFound) {
		return db.Session{}, db.User{}, ErrInvalid
	}
	if err != nil {
		return db.Session{}, db.User{}, err
	}
	if sess.RevokedAt.Valid || time.Now().After(sess.ExpiresAt) {
		return db.Session{}, db.User{}, ErrInvalid
	}
	// Allow deletion_pending (cool-off) and pending (registration review).
	if user.Status != "active" && user.Status != "deletion_pending" && user.Status != "pending" {
		return db.Session{}, db.User{}, ErrInvalid
	}
	return sess, user, nil
}

func (s *Service) Destroy(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.Store.RevokeSessionByTokenHash(ctx, crypto.HashToken(rawToken))
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]db.Session, error) {
	return s.Store.ListSessions(ctx, userID)
}

func (s *Service) Revoke(ctx context.Context, userID, sessionID uuid.UUID) error {
	return s.Store.RevokeSession(ctx, userID, sessionID)
}

func (s *Service) RevokeAll(ctx context.Context, userID uuid.UUID) error {
	return s.Store.RevokeAllSessions(ctx, userID)
}
