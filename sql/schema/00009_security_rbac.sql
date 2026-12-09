-- +goose Up
ALTER TABLE users ADD COLUMN IF NOT EXISTS review_status TEXT NOT NULL DEFAULT 'not_required';
ALTER TABLE users ADD COLUMN IF NOT EXISTS trust_level TEXT NOT NULL DEFAULT 'basic';
ALTER TABLE users ADD COLUMN IF NOT EXISTS registration_source TEXT;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'disabled', 'pending', 'deletion_pending', 'deleted'));

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_review_status_check;
ALTER TABLE users ADD CONSTRAINT users_review_status_check
    CHECK (review_status IN ('not_required', 'pending_review', 'approved', 'rejected'));

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_trust_level_check;
ALTER TABLE users ADD CONSTRAINT users_trust_level_check
    CHECK (trust_level IN ('basic', 'verified', 'trusted'));

CREATE INDEX IF NOT EXISTS users_review_status_idx ON users (review_status);

CREATE TABLE registration_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending_review',
    risk_signals JSONB NOT NULL DEFAULT '{}'::jsonb,
    reason TEXT,
    reviewed_by_id UUID REFERENCES users (id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT registration_reviews_status_check
        CHECK (status IN ('pending_review', 'approved', 'rejected'))
);

CREATE INDEX registration_reviews_status_idx ON registration_reviews (status);
CREATE INDEX registration_reviews_user_id_idx ON registration_reviews (user_id);

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id UUID REFERENCES users (id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    resource_type TEXT,
    resource_id UUID,
    ip_address TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX audit_logs_actor_id_idx ON audit_logs (actor_id);
CREATE INDEX audit_logs_action_created_at_idx ON audit_logs (action, created_at);
CREATE INDEX audit_logs_action_ip_created_at_idx ON audit_logs (action, ip_address, created_at);

CREATE TABLE login_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username_normalized TEXT,
    ip_address TEXT,
    success BOOLEAN NOT NULL DEFAULT FALSE,
    user_agent TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX login_attempts_username_created_at_idx ON login_attempts (username_normalized, created_at);
CREATE INDEX login_attempts_ip_created_at_idx ON login_attempts (ip_address, created_at);

CREATE TABLE security_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users (id) ON DELETE SET NULL,
    event_type TEXT NOT NULL,
    ip_address TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX security_events_user_id_idx ON security_events (user_id);
CREATE INDEX security_events_type_created_at_idx ON security_events (event_type, created_at);

CREATE TABLE admin_roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    permissions TEXT[] NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT admin_roles_name_key UNIQUE (name)
);

CREATE TABLE admin_user_roles (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES admin_roles (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX admin_user_roles_role_id_idx ON admin_user_roles (role_id);

-- +goose Down
DROP TABLE IF EXISTS admin_user_roles;
DROP TABLE IF EXISTS admin_roles;
DROP TABLE IF EXISTS security_events;
DROP TABLE IF EXISTS login_attempts;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS registration_reviews;
DROP INDEX IF EXISTS users_review_status_idx;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_trust_level_check;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_review_status_check;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'disabled', 'deletion_pending', 'deleted'));
ALTER TABLE users DROP COLUMN IF EXISTS registration_source;
ALTER TABLE users DROP COLUMN IF EXISTS trust_level;
ALTER TABLE users DROP COLUMN IF EXISTS review_status;
