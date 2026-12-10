-- Invitations to join a board, sent by email to people without an
-- account. Only the SHA-256 hash of the link's token is stored. A pending
-- invitation is unique per board and email: inviting again replaces its
-- token, role and expiry.
CREATE TABLE board_invitations (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board_id BIGINT NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    email TEXT NOT NULL,
    role VARCHAR(20) NOT NULL,
    token_hash BYTEA NOT NULL,
    invited_by UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    accepted_user_id UUID REFERENCES users (id) ON DELETE SET NULL,

    CONSTRAINT board_invitations_email_check
        CHECK (email = LOWER(BTRIM(email)) AND LENGTH(email) BETWEEN 3 AND 254),
    CONSTRAINT board_invitations_role_check
        CHECK (role IN ('editor', 'viewer')),
    CONSTRAINT board_invitations_token_hash_check
        CHECK (LENGTH(token_hash) = 32),
    CONSTRAINT board_invitations_expiry_check
        CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX idx_board_invitations_token_hash
    ON board_invitations (token_hash);

CREATE UNIQUE INDEX idx_board_invitations_pending
    ON board_invitations (board_id, email)
    WHERE accepted_at IS NULL;
