-- +goose Up
ALTER TABLE users ADD COLUMN IF NOT EXISTS deletion_scheduled_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'disabled', 'deletion_pending', 'deleted'));

CREATE INDEX users_deletion_scheduled_at_idx ON users (deletion_scheduled_at)
    WHERE status = 'deletion_pending' AND deletion_scheduled_at IS NOT NULL;

CREATE TABLE jwks_retired_keys (
    kid TEXT PRIMARY KEY,
    jwk JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX jwks_retired_keys_expires_at_idx ON jwks_retired_keys (expires_at);

-- +goose Down
DROP INDEX IF EXISTS jwks_retired_keys_expires_at_idx;
DROP TABLE IF EXISTS jwks_retired_keys;
DROP INDEX IF EXISTS users_deletion_scheduled_at_idx;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'disabled', 'deletion_pending'));
ALTER TABLE users DROP COLUMN IF EXISTS deleted_at;
ALTER TABLE users DROP COLUMN IF EXISTS deletion_scheduled_at;
