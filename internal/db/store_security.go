package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type AuditLogInput struct {
	ActorID      *uuid.UUID
	Action       string
	ResourceType string
	ResourceID   *uuid.UUID
	IP           string
	Metadata     []byte
}

type AuditLog struct {
	ID           uuid.UUID
	ActorID      uuid.NullUUID
	Action       string
	ResourceType sql.NullString
	ResourceID   uuid.NullUUID
	IP           sql.NullString
	Metadata     json.RawMessage
	CreatedAt    time.Time
}

type RegistrationReviewRow struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Username     string
	Email        string
	DisplayName  string
	Status       string
	RiskSignals  []byte
	Reason       sql.NullString
	ReviewedByID uuid.NullUUID
	ReviewedAt   sql.NullTime
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type AdminRole struct {
	ID          uuid.UUID
	Name        string
	Permissions []string
}

func (s *Store) InsertAuditLog(ctx context.Context, in AuditLogInput) error {
	meta := in.Metadata
	if len(meta) == 0 {
		meta = []byte("{}")
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO audit_logs (actor_id, action, resource_type, resource_id, ip_address, metadata)
		VALUES ($1,$2,NULLIF($3,''),$4,NULLIF($5,''),$6::jsonb)`,
		nullUUID(in.ActorID), in.Action, in.ResourceType, nullUUID(in.ResourceID), in.IP, string(meta),
	)
	return err
}

func (s *Store) CountRecentRegisterAudits(ctx context.Context, ip string, window time.Duration) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action = 'auth.register.success'
		  AND ip_address = $1
		  AND created_at > now() - ($2 * interval '1 millisecond')`,
		ip, window.Milliseconds(),
	).Scan(&n)
	return n, err
}

func (s *Store) ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, actor_id, action, resource_type, resource_id, ip_address, metadata, created_at
		FROM audit_logs
		ORDER BY created_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Action, &a.ResourceType, &a.ResourceID, &a.IP, &a.Metadata, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) InsertLoginAttempt(ctx context.Context, usernameNorm, ip, ua string, success bool) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO login_attempts (username_normalized, ip_address, success, user_agent)
		VALUES (NULLIF($1,''), NULLIF($2,''), $3, NULLIF($4,''))`,
		usernameNorm, ip, success, ua)
	return err
}

func (s *Store) InsertSecurityEvent(ctx context.Context, eventType string, userID *uuid.UUID, ip string, metadata []byte) error {
	if len(metadata) == 0 {
		metadata = []byte("{}")
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO security_events (user_id, event_type, ip_address, metadata)
		VALUES ($1,$2,NULLIF($3,''),$4::jsonb)`,
		nullUUID(userID), eventType, ip, string(metadata))
	return err
}

func (s *Store) CreateRegistrationReview(ctx context.Context, userID uuid.UUID, riskSignals []byte) error {
	if len(riskSignals) == 0 {
		riskSignals = []byte(`{"signals":[]}`)
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO registration_reviews (user_id, status, risk_signals)
		VALUES ($1, 'pending_review', $2::jsonb)`, userID, string(riskSignals))
	return err
}

func (s *Store) ListPendingRegistrationReviews(ctx context.Context) ([]RegistrationReviewRow, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT r.id, r.user_id, u.username, u.email, u.display_name, r.status, r.risk_signals,
		       r.reason, r.reviewed_by_id, r.reviewed_at, r.created_at, r.updated_at
		FROM registration_reviews r
		JOIN users u ON u.id = r.user_id
		WHERE r.status = 'pending_review'
		ORDER BY r.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RegistrationReviewRow
	for rows.Next() {
		var r RegistrationReviewRow
		if err := rows.Scan(
			&r.ID, &r.UserID, &r.Username, &r.Email, &r.DisplayName, &r.Status, &r.RiskSignals,
			&r.Reason, &r.ReviewedByID, &r.ReviewedAt, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRegistrationReview(ctx context.Context, id uuid.UUID) (RegistrationReviewRow, error) {
	var r RegistrationReviewRow
	err := s.DB.QueryRowContext(ctx, `
		SELECT r.id, r.user_id, COALESCE(u.username,''), COALESCE(u.email,''), COALESCE(u.display_name,''),
		       r.status, r.risk_signals, r.reason, r.reviewed_by_id, r.reviewed_at, r.created_at, r.updated_at
		FROM registration_reviews r
		LEFT JOIN users u ON u.id = r.user_id
		WHERE r.id = $1`, id,
	).Scan(
		&r.ID, &r.UserID, &r.Username, &r.Email, &r.DisplayName, &r.Status, &r.RiskSignals,
		&r.Reason, &r.ReviewedByID, &r.ReviewedAt, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RegistrationReviewRow{}, ErrNotFound
	}
	return r, err
}

// DecideRegistrationReview approves or rejects a pending review and updates the user.
func (s *Store) DecideRegistrationReview(ctx context.Context, reviewID, adminID uuid.UUID, decision, reason string) error {
	if decision != "approved" && decision != "rejected" {
		return errors.New("invalid decision")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var userID uuid.UUID
	var status string
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, status FROM registration_reviews WHERE id = $1 FOR UPDATE`, reviewID,
	).Scan(&userID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "pending_review" {
		return ErrConflict
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE registration_reviews
		SET status = $2, reviewed_by_id = $3, reviewed_at = now(), reason = NULLIF($4,''), updated_at = now()
		WHERE id = $1 AND status = 'pending_review'`,
		reviewID, decision, adminID, reason)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return ErrConflict
	}

	userStatus := "active"
	reviewStatus := "approved"
	if decision == "rejected" {
		userStatus = "disabled"
		reviewStatus = "rejected"
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET status = $2, review_status = $3, updated_at = now() WHERE id = $1`,
		userID, userStatus, reviewStatus); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) EnsureAdminRole(ctx context.Context, name string, permissions []string) (AdminRole, error) {
	var role AdminRole
	var perms textArray
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, name, permissions FROM admin_roles WHERE name = $1`, name,
	).Scan(&role.ID, &role.Name, &perms)
	if err == nil {
		role.Permissions = []string(perms)
		_, _ = s.DB.ExecContext(ctx, `
			UPDATE admin_roles SET permissions = $2, updated_at = now() WHERE id = $1`,
			role.ID, textArray(permissions))
		role.Permissions = permissions
		return role, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AdminRole{}, err
	}
	role.ID = uuid.New()
	role.Name = name
	role.Permissions = permissions
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO admin_roles (id, name, permissions)
		VALUES ($1,$2,$3)
		RETURNING id, name, permissions`,
		role.ID, role.Name, textArray(permissions),
	).Scan(&role.ID, &role.Name, &perms)
	if err != nil {
		return AdminRole{}, err
	}
	role.Permissions = []string(perms)
	return role, nil
}

// textArray encodes/decodes Postgres TEXT[] for database/sql + pgx.
type textArray []string

func (a textArray) Value() (driver.Value, error) {
	if a == nil {
		return "{}", nil
	}
	parts := make([]string, len(a))
	for i, s := range a {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		parts[i] = `"` + s + `"`
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func (a *textArray) Scan(src any) error {
	if src == nil {
		*a = nil
		return nil
	}
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("unsupported textArray type %T", src)
	}
	s = strings.TrimSpace(s)
	if s == "{}" || s == "" {
		*a = textArray{}
		return nil
	}
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return fmt.Errorf("invalid text array: %q", s)
	}
	inner := s[1 : len(s)-1]
	var out []string
	var cur strings.Builder
	inQuote := false
	escape := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escape {
			cur.WriteByte(ch)
			escape = false
			continue
		}
		if ch == '\\' {
			escape = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if ch == ',' && !inQuote {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	out = append(out, cur.String())
	*a = textArray(out)
	return nil
}

func (s *Store) AssignUserRole(ctx context.Context, userID, roleID uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO admin_user_roles (user_id, role_id)
		VALUES ($1,$2)
		ON CONFLICT DO NOTHING`, userID, roleID)
	return err
}

func (s *Store) ListUserPermissions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT DISTINCT unnest(r.permissions)
		FROM admin_user_roles ur
		JOIN admin_roles r ON r.id = ur.role_id
		WHERE ur.user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func (s *Store) ListAdminUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userSelectCols+` FROM users WHERE is_admin = true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func nullUUID(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return *id
}
