package registration

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/audit"
	"github.com/google/uuid"
)

var (
	ErrAlreadyReviewed = errors.New("already reviewed")
	ErrNotFound        = errors.New("not found")
)

type Service struct {
	Store *db.Store
	Audit *audit.Service
	Mode  string // conditional | always | never
}

type RiskResult struct {
	RequireReview bool
	Signals       []string
}

func (s *Service) mode() string {
	switch s.Mode {
	case "always", "never", "conditional":
		return s.Mode
	default:
		return "conditional"
	}
}

func (s *Service) EvaluateRisk(ctx context.Context, ip string) RiskResult {
	signals := []string{}
	if ip != "" && s.Store != nil {
		n, err := s.Store.CountRecentRegisterAudits(ctx, ip, 60*time.Minute)
		if err == nil && n >= 5 {
			signals = append(signals, "high_registration_rate")
		}
	}
	require := false
	switch s.mode() {
	case "always":
		require = true
	case "never":
		require = false
	default:
		require = len(signals) > 0
	}
	return RiskResult{RequireReview: require, Signals: signals}
}

type PendingReview struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Username    string
	Email       string
	DisplayName string
	Status      string
	Signals     []string
	CreatedAt   time.Time
}

func (s *Service) ListPending(ctx context.Context) ([]PendingReview, error) {
	rows, err := s.Store.ListPendingRegistrationReviews(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PendingReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, PendingReview{
			ID:          r.ID,
			UserID:      r.UserID,
			Username:    r.Username,
			Email:       r.Email,
			DisplayName: r.DisplayName,
			Status:      r.Status,
			Signals:     parseSignals(r.RiskSignals),
			CreatedAt:   r.CreatedAt,
		})
	}
	return out, nil
}

func (s *Service) Approve(ctx context.Context, reviewID, adminID uuid.UUID, reason, ip string) error {
	err := s.Store.DecideRegistrationReview(ctx, reviewID, adminID, "approved", reason)
	if errors.Is(err, db.ErrConflict) {
		return ErrAlreadyReviewed
	}
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.Audit != nil {
		rev, _ := s.Store.GetRegistrationReview(ctx, reviewID)
		_ = s.Audit.Log(ctx, "registrations.approve", audit.Attrs{
			ActorID:      audit.UUIDPtr(adminID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(rev.UserID),
			IP:           ip,
			Metadata:     map[string]any{"reason": reason},
		})
	}
	return nil
}

func (s *Service) Reject(ctx context.Context, reviewID, adminID uuid.UUID, reason, ip string) error {
	err := s.Store.DecideRegistrationReview(ctx, reviewID, adminID, "rejected", reason)
	if errors.Is(err, db.ErrConflict) {
		return ErrAlreadyReviewed
	}
	if errors.Is(err, db.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.Audit != nil {
		rev, _ := s.Store.GetRegistrationReview(ctx, reviewID)
		_ = s.Audit.Log(ctx, "registrations.reject", audit.Attrs{
			ActorID:      audit.UUIDPtr(adminID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(rev.UserID),
			IP:           ip,
			Metadata:     map[string]any{"reason": reason},
		})
	}
	return nil
}

func parseSignals(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var wrap struct {
		Signals []string `json:"signals"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil
	}
	return wrap.Signals
}

func SignalsJSON(signals []string) []byte {
	if signals == nil {
		signals = []string{}
	}
	b, err := json.Marshal(map[string]any{"signals": signals})
	if err != nil {
		return []byte(`{"signals":[]}`)
	}
	return b
}
