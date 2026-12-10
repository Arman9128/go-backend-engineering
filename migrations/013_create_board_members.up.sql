-- Boards are shared through memberships. boards.user_id stays the board's
-- owner, and the owner also has an 'owner' membership, so access checks
-- only need this table.
CREATE TABLE board_members (
    board_id BIGINT NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role VARCHAR(20) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (board_id, user_id),

    CONSTRAINT board_members_role_check
        CHECK (role IN ('owner', 'editor', 'viewer'))
);

CREATE INDEX idx_board_members_user
    ON board_members (user_id, board_id);

CREATE UNIQUE INDEX idx_board_members_one_owner
    ON board_members (board_id)
    WHERE role = 'owner';

INSERT INTO board_members (board_id, user_id, role)
SELECT id, user_id, 'owner'
FROM boards;
