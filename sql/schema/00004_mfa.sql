-- +goose Up
ALTER TABLE users
    ADD COLUMN totp_secret_encrypted TEXT,
    ADD COLUMN totp_enabled_at TIMESTAMPTZ,
    ADD COLUMN totp_pending_secret TEXT;

-- +goose Down
ALTER TABLE users
    DROP COLUMN IF EXISTS totp_pending_secret,
    DROP COLUMN IF EXISTS totp_enabled_at,
    DROP COLUMN IF EXISTS totp_secret_encrypted;
