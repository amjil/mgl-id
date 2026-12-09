package audit

import (
	"context"
	"encoding/json"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/google/uuid"
)

// Service writes scrubbed audit / security records.
type Service struct {
	Store *db.Store
}

type Attrs struct {
	ActorID      *uuid.UUID
	ResourceType string
	ResourceID   *uuid.UUID
	IP           string
	Metadata     map[string]any
}

func (s *Service) Log(ctx context.Context, action string, attrs Attrs) error {
	if s == nil || s.Store == nil || action == "" {
		return nil
	}
	meta := scrub(attrs.Metadata)
	raw, err := json.Marshal(meta)
	if err != nil {
		raw = []byte("{}")
	}
	return s.Store.InsertAuditLog(ctx, db.AuditLogInput{
		ActorID:      attrs.ActorID,
		Action:       action,
		ResourceType: attrs.ResourceType,
		ResourceID:   attrs.ResourceID,
		IP:           attrs.IP,
		Metadata:     raw,
	})
}

func (s *Service) RecordLoginAttempt(ctx context.Context, usernameNorm, ip, ua string, success bool) {
	if s == nil || s.Store == nil {
		return
	}
	_ = s.Store.InsertLoginAttempt(ctx, usernameNorm, ip, ua, success)
}

func (s *Service) RecordEvent(ctx context.Context, eventType string, userID *uuid.UUID, ip string, metadata map[string]any) {
	if s == nil || s.Store == nil || eventType == "" {
		return
	}
	raw, err := json.Marshal(scrub(metadata))
	if err != nil {
		raw = []byte("{}")
	}
	_ = s.Store.InsertSecurityEvent(ctx, eventType, userID, ip, raw)
}

func scrub(meta map[string]any) map[string]any {
	if meta == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(meta))
	for k, v := range meta {
		switch k {
		case "password", "password_confirmation", "token", "secret", "client_secret", "authorization":
			continue
		default:
			out[k] = v
		}
	}
	return out
}

func UUIDPtr(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
