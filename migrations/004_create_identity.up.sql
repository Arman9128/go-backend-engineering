CREATE TABLE users (
    id UUID PRIMARY KEY,
    email VARCHAR(320) NOT NULL,
    name VARCHAR(120) NOT NULL,
    password_hash TEXT,
    email_verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT users_email_check
        CHECK (email = BTRIM(email) AND email <> ''),

    CONSTRAINT users_name_check
        CHECK (name = BTRIM(name) AND name <> '')
);

CREATE UNIQUE INDEX idx_users_email_lower
    ON users (LOWER(email));

CREATE TABLE user_auth_providers (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider VARCHAR(30) NOT NULL,
    provider_user_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT user_auth_providers_provider_check
        CHECK (provider = LOWER(provider) AND provider <> ''),

    CONSTRAINT user_auth_providers_external_id_check
        CHECK (BTRIM(provider_user_id) <> ''),

    CONSTRAINT user_auth_providers_provider_identity_unique
        UNIQUE (provider, provider_user_id)
);

CREATE INDEX idx_user_auth_providers_user_id
    ON user_auth_providers (user_id);

CREATE TABLE user_sessions (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT user_sessions_token_hash_check
        CHECK (OCTET_LENGTH(token_hash) = 32),

    CONSTRAINT user_sessions_expiration_check
        CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX idx_user_sessions_token_hash
    ON user_sessions (token_hash);

CREATE INDEX idx_user_sessions_active_user
    ON user_sessions (user_id, expires_at)
    WHERE revoked_at IS NULL;
