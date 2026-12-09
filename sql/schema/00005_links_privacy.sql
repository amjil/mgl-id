-- +goose Up
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'disabled', 'deletion_pending'));

CREATE TABLE account_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    external_user_id TEXT NOT NULL,
    oauth_client_id TEXT,
    unlinked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX account_links_active_user_provider_idx
    ON account_links (user_id, provider)
    WHERE unlinked_at IS NULL;

CREATE UNIQUE INDEX account_links_active_provider_external_idx
    ON account_links (provider, external_user_id)
    WHERE unlinked_at IS NULL;

CREATE TABLE account_link_initiations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    nonce TEXT NOT NULL,
    oauth_client_id TEXT,
    redirect_url TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX account_link_initiations_user_id_idx ON account_link_initiations (user_id);

-- +goose Down
DROP TABLE IF EXISTS account_link_initiations;
DROP TABLE IF EXISTS account_links;
