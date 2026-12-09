-- +goose Up
-- Fosite OAuth2/OIDC request sessions (authorize codes, tokens, PKCE, OIDC, PAR).
CREATE TABLE oauth_sessions (
    kind TEXT NOT NULL,
    signature TEXT NOT NULL,
    request_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    subject TEXT NOT NULL DEFAULT '',
    requested_at TIMESTAMPTZ NOT NULL,
    requested_scope JSONB NOT NULL DEFAULT '[]',
    granted_scope JSONB NOT NULL DEFAULT '[]',
    requested_audience JSONB NOT NULL DEFAULT '[]',
    granted_audience JSONB NOT NULL DEFAULT '[]',
    form_data TEXT NOT NULL DEFAULT '',
    session_data JSONB NOT NULL DEFAULT '{}',
    active BOOLEAN NOT NULL DEFAULT TRUE,
    access_token_signature TEXT,
    redirect_uri TEXT,
    response_types JSONB NOT NULL DEFAULT '[]',
    state TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, signature),
    CONSTRAINT oauth_sessions_kind_check CHECK (kind IN (
        'authorize_code', 'access_token', 'refresh_token', 'pkce', 'oidc', 'par'
    ))
);

CREATE INDEX oauth_sessions_request_id_idx ON oauth_sessions (kind, request_id);
CREATE INDEX oauth_sessions_expires_at_idx ON oauth_sessions (expires_at)
    WHERE expires_at IS NOT NULL;
CREATE INDEX oauth_sessions_subject_idx ON oauth_sessions (subject)
    WHERE subject <> '';

CREATE TABLE oauth_jti_blacklist (
    jti TEXT PRIMARY KEY,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX oauth_jti_blacklist_expires_at_idx ON oauth_jti_blacklist (expires_at);

-- +goose Down
DROP TABLE IF EXISTS oauth_jti_blacklist;
DROP TABLE IF EXISTS oauth_sessions;
