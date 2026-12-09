-- +goose Up
CREATE TABLE oauth_clients (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    secret_hash TEXT NOT NULL,
    redirect_uris JSONB NOT NULL DEFAULT '[]',
    grant_types JSONB NOT NULL DEFAULT '["authorization_code","refresh_token"]',
    response_types JSONB NOT NULL DEFAULT '["code"]',
    scopes JSONB NOT NULL DEFAULT '["openid","profile","email","offline_access"]',
    public BOOLEAN NOT NULL DEFAULT FALSE,
    provider TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT oauth_clients_name_key UNIQUE (name)
);

CREATE TABLE oauth_consents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_id TEXT NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
    scopes JSONB NOT NULL DEFAULT '[]',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT oauth_consents_user_client_key UNIQUE (user_id, client_id)
);

CREATE INDEX oauth_consents_user_id_idx ON oauth_consents (user_id);

-- +goose Down
DROP TABLE IF EXISTS oauth_consents;
DROP TABLE IF EXISTS oauth_clients;
