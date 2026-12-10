-- A project groups boards. Its owner adds their own boards to it; members
-- of those boards see the project too.
CREATE TABLE projects (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
    description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Target of the boards foreign key below.
    UNIQUE (id, owner_id)
);

CREATE UNIQUE INDEX idx_projects_owner_name ON projects (owner_id, lower(name));

-- A board belongs to at most one project, of the board's own owner: the
-- foreign key pairs the project with the board's user_id. Deleting the
-- project only takes its boards out of it.
ALTER TABLE boards ADD COLUMN project_id BIGINT;
ALTER TABLE boards ADD CONSTRAINT boards_project_owner_fkey
    FOREIGN KEY (project_id, user_id) REFERENCES projects (id, owner_id)
    ON DELETE SET NULL (project_id);

CREATE INDEX idx_boards_project ON boards (project_id) WHERE project_id IS NOT NULL;
