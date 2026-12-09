package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

type User struct {
	ID                   uuid.UUID
	Username             string
	UsernameNormalized   string
	DisplayName          string
	Email                string
	EmailNormalized      string
	Status               string
	IsAdmin              bool
	ReviewStatus         string
	TrustLevel           string
	RegistrationSource   sql.NullString
	LastLoginAt          sql.NullTime
	TotpSecretEncrypted  sql.NullString
	TotpEnabledAt        sql.NullTime
	TotpPendingSecret    sql.NullString
	EmailVerifiedAt      sql.NullTime
	DeletionScheduledAt  sql.NullTime
	DeletedAt            sql.NullTime
	CreatedAt            time.Time
	UpdatedAt            time.Time
	Permissions          []string // loaded for session; not a DB column
}

func (u User) MFAEnabled() bool {
	return u.TotpEnabledAt.Valid && u.TotpSecretEncrypted.Valid && u.TotpSecretEncrypted.String != ""
}

func (u User) EmailVerified() bool {
	return u.EmailVerifiedAt.Valid
}

func (u User) HasAdminAccess() bool {
	return u.IsAdmin || len(u.Permissions) > 0
}

func (u User) Allow(permission string) bool {
	if u.IsAdmin {
		return true
	}
	for _, p := range u.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	IP        sql.NullString
	UserAgent sql.NullString
	ExpiresAt time.Time
	RevokedAt sql.NullTime
	CreatedAt time.Time
}

type Store struct {
	DB *sql.DB
}

type CreateUserInput struct {
	Username           string
	Email              string
	DisplayName        string
	PasswordHash       string
	Status             string
	ReviewStatus       string
	TrustLevel         string
	RegistrationSource string
}

func (s *Store) CreateUser(ctx context.Context, username, email, displayName, passwordHash string) (User, error) {
	return s.CreateUserFull(ctx, CreateUserInput{
		Username:     username,
		Email:        email,
		DisplayName:  displayName,
		PasswordHash: passwordHash,
		Status:       "active",
		ReviewStatus: "not_required",
		TrustLevel:   "basic",
	})
}

func (s *Store) CreateUserFull(ctx context.Context, in CreateUserInput) (User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	status := in.Status
	if status == "" {
		status = "active"
	}
	review := in.ReviewStatus
	if review == "" {
		review = "not_required"
	}
	trust := in.TrustLevel
	if trust == "" {
		trust = "basic"
	}

	u := User{
		ID:                 uuid.New(),
		Username:           in.Username,
		UsernameNormalized: normalize(in.Username),
		DisplayName:        in.DisplayName,
		Email:              in.Email,
		EmailNormalized:    normalize(in.Email),
		Status:             status,
		ReviewStatus:       review,
		TrustLevel:         trust,
	}
	if u.DisplayName == "" {
		u.DisplayName = in.Username
	}
	if in.RegistrationSource != "" {
		u.RegistrationSource = sql.NullString{String: in.RegistrationSource, Valid: true}
	}

	err = tx.QueryRowContext(ctx, `
		INSERT INTO users (
			id, username, username_normalized, display_name, email, email_normalized,
			status, review_status, trust_level, registration_source
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING created_at, updated_at, totp_secret_encrypted, totp_enabled_at, totp_pending_secret, email_verified_at`,
		u.ID, u.Username, u.UsernameNormalized, u.DisplayName, u.Email, u.EmailNormalized,
		u.Status, u.ReviewStatus, u.TrustLevel, nullStr(in.RegistrationSource),
	).Scan(&u.CreatedAt, &u.UpdatedAt, &u.TotpSecretEncrypted, &u.TotpEnabledAt, &u.TotpPendingSecret, &u.EmailVerifiedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrConflict
		}
		return User{}, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO credentials (user_id, password_hash) VALUES ($1,$2)`,
		u.ID, in.PasswordHash,
	); err != nil {
		return User{}, err
	}

	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

const userSelectCols = `id, username, username_normalized, display_name, email, email_normalized,
		       status, is_admin, COALESCE(review_status,'not_required'), COALESCE(trust_level,'basic'), registration_source,
		       last_login_at, totp_secret_encrypted, totp_enabled_at, totp_pending_secret,
		       email_verified_at, deletion_scheduled_at, deleted_at, created_at, updated_at`

func (s *Store) GetUserByUsername(ctx context.Context, username string) (User, error) {
	return s.scanUser(ctx, `SELECT `+userSelectCols+` FROM users WHERE username_normalized = $1`, normalize(username))
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	return s.scanUser(ctx, `SELECT `+userSelectCols+` FROM users WHERE email_normalized = $1`, normalize(email))
}

func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (User, error) {
	return s.scanUser(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = $1`, id)
}

func (s *Store) GetPasswordHash(ctx context.Context, userID uuid.UUID) (string, error) {
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM credentials WHERE user_id = $1`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}

func (s *Store) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE credentials SET password_hash = $2, password_set_at = now() WHERE user_id = $1`,
		userID, passwordHash)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateProfile(ctx context.Context, userID uuid.UUID, displayName string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET display_name = $2, updated_at = now() WHERE id = $1`,
		userID, displayName)
	return err
}

func (s *Store) TouchLastLogin(ctx context.Context, userID uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET last_login_at = now(), updated_at = now() WHERE id = $1`, userID)
	return err
}

func (s *Store) ListUsers(ctx context.Context, q string) ([]User, error) {
	q = strings.TrimSpace(q)
	var (
		rows *sql.Rows
		err  error
	)
	if q == "" {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY created_at DESC LIMIT 200`)
	} else {
		like := "%" + normalize(q) + "%"
		rows, err = s.DB.QueryContext(ctx, `SELECT `+userSelectCols+` FROM users
			WHERE username_normalized LIKE $1 OR email_normalized LIKE $1 OR lower(display_name) LIKE $1
			ORDER BY created_at DESC LIMIT 200`, like)
	}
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

func (s *Store) SetUserStatus(ctx context.Context, userID uuid.UUID, status string) error {
	if status != "active" && status != "disabled" && status != "pending" && status != "deletion_pending" && status != "deleted" {
		return errors.New("invalid status")
	}
	res, err := s.DB.ExecContext(ctx, `
		UPDATE users SET status = $2, updated_at = now() WHERE id = $1`, userID, status)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ScheduleDeletion marks the account for cool-off deletion.
func (s *Store) ScheduleDeletion(ctx context.Context, userID uuid.UUID, when time.Time) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE users
		SET status = 'deletion_pending',
		    deletion_scheduled_at = $2,
		    updated_at = now()
		WHERE id = $1 AND status IN ('active', 'deletion_pending')`,
		userID, when.UTC())
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CancelDeletion restores an account during the cool-off window.
func (s *Store) CancelDeletion(ctx context.Context, userID uuid.UUID) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE users
		SET status = 'active',
		    deletion_scheduled_at = NULL,
		    updated_at = now()
		WHERE id = $1 AND status = 'deletion_pending'`, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListUsersDueForPurge returns accounts whose cool-off has elapsed.
func (s *Store) ListUsersDueForPurge(ctx context.Context, limit int) ([]User, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userSelectCols+`
		FROM users
		WHERE status = 'deletion_pending'
		  AND deletion_scheduled_at IS NOT NULL
		  AND deletion_scheduled_at <= now()
		ORDER BY deletion_scheduled_at
		LIMIT $1`, limit)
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

// PurgeUser hard-deletes the user row (CASCADE cleans related tables).
func (s *Store) PurgeUser(ctx context.Context, userID uuid.UUID) error {
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM oauth_sessions WHERE subject = $1`, userID.String())
	res, err := s.DB.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeOAuthSessionsBySubject deactivates OAuth tokens for a user subject.
func (s *Store) RevokeOAuthSessionsBySubject(ctx context.Context, subject string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE oauth_sessions SET active = FALSE
		WHERE subject = $1 AND active = TRUE`, subject)
	return err
}

func (s *Store) SetUserAdmin(ctx context.Context, userID uuid.UUID, isAdmin bool) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE users SET is_admin = $2, updated_at = now() WHERE id = $1`, userID, isAdmin)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) EnsureAdminUser(ctx context.Context, username, email, displayName, passwordHash string) (User, bool, error) {
	u, err := s.GetUserByUsername(ctx, username)
	if err == nil {
		if !u.IsAdmin {
			_ = s.SetUserAdmin(ctx, u.ID, true)
			u.IsAdmin = true
		}
		return u, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return User{}, false, err
	}
	u, err = s.CreateUser(ctx, username, email, displayName, passwordHash)
	if err != nil {
		return User{}, false, err
	}
	if err := s.SetUserAdmin(ctx, u.ID, true); err != nil {
		return User{}, false, err
	}
	u.IsAdmin = true
	return u, true, nil
}

func (s *Store) CreateSession(ctx context.Context, userID uuid.UUID, tokenHash, ip, ua string, expiresAt time.Time) (Session, error) {
	sess := Session{
		ID:        uuid.New(),
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	}
	if ip != "" {
		sess.IP = sql.NullString{String: ip, Valid: true}
	}
	if ua != "" {
		sess.UserAgent = sql.NullString{String: ua, Valid: true}
	}
	err := s.DB.QueryRowContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, ip, user_agent, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING created_at`,
		sess.ID, sess.UserID, sess.TokenHash, nullStr(ip), nullStr(ua), sess.ExpiresAt,
	).Scan(&sess.CreatedAt)
	return sess, err
}

func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (Session, User, error) {
	var sess Session
	var u User
	err := s.DB.QueryRowContext(ctx, `
		SELECT s.id, s.user_id, s.token_hash, s.ip, s.user_agent, s.expires_at, s.revoked_at, s.created_at,
		       u.id, u.username, u.username_normalized, u.display_name, u.email, u.email_normalized,
		       u.status, u.is_admin, COALESCE(u.review_status,'not_required'), COALESCE(u.trust_level,'basic'), u.registration_source,
		       u.last_login_at, u.totp_secret_encrypted, u.totp_enabled_at, u.totp_pending_secret,
		       u.email_verified_at, u.deletion_scheduled_at, u.deleted_at, u.created_at, u.updated_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1`, tokenHash,
	).Scan(
		&sess.ID, &sess.UserID, &sess.TokenHash, &sess.IP, &sess.UserAgent, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt,
		&u.ID, &u.Username, &u.UsernameNormalized, &u.DisplayName, &u.Email, &u.EmailNormalized,
		&u.Status, &u.IsAdmin, &u.ReviewStatus, &u.TrustLevel, &u.RegistrationSource,
		&u.LastLoginAt, &u.TotpSecretEncrypted, &u.TotpEnabledAt, &u.TotpPendingSecret,
		&u.EmailVerifiedAt, &u.DeletionScheduledAt, &u.DeletedAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, User{}, ErrNotFound
	}
	return sess, u, err
}

func (s *Store) ListSessions(ctx context.Context, userID uuid.UUID) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, user_id, token_hash, ip, user_agent, expires_at, revoked_at, created_at
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.TokenHash, &sess.IP, &sess.UserAgent, &sess.ExpiresAt, &sess.RevokedAt, &sess.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, sessionID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RevokeSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash)
	return err
}

func (s *Store) RevokeAllSessions(ctx context.Context, userID uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET revoked_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

// CleanupExpiredAuthData removes stale sessions, reset/verify tokens, and link initiations.
func (s *Store) CleanupExpiredAuthData(ctx context.Context) (sessions, resets, initiations int64, err error) {
	cutoff := time.Now().UTC().Add(-7 * 24 * time.Hour)
	res, err := s.DB.ExecContext(ctx, `
		DELETE FROM sessions
		WHERE expires_at < $1 OR (revoked_at IS NOT NULL AND revoked_at < $1)`, cutoff)
	if err != nil {
		return 0, 0, 0, err
	}
	sessions, _ = res.RowsAffected()

	res, err = s.DB.ExecContext(ctx, `
		DELETE FROM password_reset_tokens
		WHERE expires_at < $1 OR (used_at IS NOT NULL AND used_at < $1)`, cutoff)
	if err != nil {
		return sessions, 0, 0, err
	}
	resets, _ = res.RowsAffected()

	_, _ = s.DB.ExecContext(ctx, `
		DELETE FROM email_verification_tokens
		WHERE expires_at < $1 OR (used_at IS NOT NULL AND used_at < $1)`, cutoff)

	res, err = s.DB.ExecContext(ctx, `
		DELETE FROM account_link_initiations
		WHERE expires_at < $1 OR (consumed_at IS NOT NULL AND consumed_at < $1)`, cutoff)
	if err != nil {
		// Table may not exist on very old schemas; ignore missing relation.
		if !strings.Contains(err.Error(), "account_link_initiations") {
			return sessions, resets, 0, err
		}
		err = nil
	} else {
		initiations, _ = res.RowsAffected()
	}
	return sessions, resets, initiations, nil
}

// CreateEmailVerification stores a hashed verification token (24h).
func (s *Store) CreateEmailVerification(ctx context.Context, userID uuid.UUID, tokenHash, emailHash string, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO email_verification_tokens (user_id, token_hash, email_hash, expires_at)
		VALUES ($1,$2,$3,$4)`, userID, tokenHash, emailHash, expiresAt.UTC())
	return err
}

// ConsumeEmailVerification marks the token used and returns user id + email hash.
func (s *Store) ConsumeEmailVerification(ctx context.Context, tokenHash string) (userID uuid.UUID, emailHash string, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, "", err
	}
	defer func() { _ = tx.Rollback() }()

	var id uuid.UUID
	var expiresAt time.Time
	var usedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT id, user_id, email_hash, expires_at, used_at
		FROM email_verification_tokens WHERE token_hash = $1 FOR UPDATE`, tokenHash,
	).Scan(&id, &userID, &emailHash, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, "", ErrNotFound
	}
	if err != nil {
		return uuid.Nil, "", err
	}
	if usedAt.Valid || time.Now().After(expiresAt) {
		return uuid.Nil, "", ErrNotFound
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE email_verification_tokens SET used_at = now()
		WHERE id = $1 AND used_at IS NULL`, id)
	if err != nil {
		return uuid.Nil, "", err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return uuid.Nil, "", ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, "", err
	}
	return userID, emailHash, nil
}

// MarkEmailVerifiedNormalized sets verified_at when normalized email matches.
// Also promotes trust_level basic → verified.
func (s *Store) MarkEmailVerifiedNormalized(ctx context.Context, userID uuid.UUID, emailNormalized string) error {
	res, err := s.DB.ExecContext(ctx, `
		UPDATE users
		SET email_verified_at = coalesce(email_verified_at, now()),
		    trust_level = CASE WHEN trust_level = 'basic' THEN 'verified' ELSE trust_level END,
		    updated_at = now()
		WHERE id = $1 AND email_normalized = $2`, userID, emailNormalized)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearEmailVerified clears verification (e.g. after email change).
func (s *Store) ClearEmailVerified(ctx context.Context, userID uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET email_verified_at = NULL, updated_at = now() WHERE id = $1`, userID)
	return err
}

func (s *Store) CreatePasswordReset(ctx context.Context, userID uuid.UUID, tokenHash string, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
		VALUES ($1,$2,$3)`, userID, tokenHash, expiresAt)
	return err
}

func (s *Store) ConsumePasswordReset(ctx context.Context, tokenHash string) (uuid.UUID, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var id uuid.UUID
	var userID uuid.UUID
	var expiresAt time.Time
	var usedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT id, user_id, expires_at, used_at FROM password_reset_tokens WHERE token_hash = $1 FOR UPDATE`,
		tokenHash,
	).Scan(&id, &userID, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if usedAt.Valid || time.Now().After(expiresAt) {
		return uuid.Nil, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE password_reset_tokens SET used_at = now() WHERE id = $1`, id); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}

func (s *Store) SetTOTPPending(ctx context.Context, userID uuid.UUID, pending string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET totp_pending_secret = $2, updated_at = now() WHERE id = $1`, userID, pending)
	return err
}

func (s *Store) EnableTOTP(ctx context.Context, userID uuid.UUID, encryptedSecret string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET totp_secret_encrypted = $2, totp_enabled_at = now(), totp_pending_secret = NULL, updated_at = now()
		WHERE id = $1`, userID, encryptedSecret)
	return err
}

func (s *Store) DisableTOTP(ctx context.Context, userID uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE users SET totp_secret_encrypted = NULL, totp_enabled_at = NULL, totp_pending_secret = NULL, updated_at = now()
		WHERE id = $1`, userID)
	return err
}

func (s *Store) scanUser(ctx context.Context, query string, arg any) (User, error) {
	row := s.DB.QueryRowContext(ctx, query, arg)
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

type userScanner interface {
	Scan(dest ...any) error
}

func scanUserRow(row userScanner) (User, error) {
	var u User
	err := row.Scan(
		&u.ID, &u.Username, &u.UsernameNormalized, &u.DisplayName, &u.Email, &u.EmailNormalized,
		&u.Status, &u.IsAdmin, &u.ReviewStatus, &u.TrustLevel, &u.RegistrationSource,
		&u.LastLoginAt, &u.TotpSecretEncrypted, &u.TotpEnabledAt, &u.TotpPendingSecret,
		&u.EmailVerifiedAt, &u.DeletionScheduledAt, &u.DeletedAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if u.ReviewStatus == "" {
		u.ReviewStatus = "not_required"
	}
	if u.TrustLevel == "" {
		u.TrustLevel = "basic"
	}
	return u, err
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "duplicate key")
}
