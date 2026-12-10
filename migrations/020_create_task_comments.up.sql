-- Comments discuss a task. The body is sanitized HTML from the rich-text
-- editor; a comment outlives its author's account, shown without author.
CREATE TABLE task_comments (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    author_id UUID REFERENCES users(id) ON DELETE SET NULL,
    body TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT task_comments_body_check CHECK (body <> '')
);

CREATE INDEX idx_task_comments_task_created
    ON task_comments (task_id, created_at, id);
