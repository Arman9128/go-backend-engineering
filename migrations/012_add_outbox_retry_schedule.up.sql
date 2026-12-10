-- Failed publications are retried with a delay instead of blocking the
-- queue: next_attempt_at holds the earliest retry time, and failed_at marks
-- an event that is no longer retried.
ALTER TABLE outbox_events
    ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN failed_at TIMESTAMPTZ;

DROP INDEX idx_outbox_events_unpublished;

CREATE INDEX idx_outbox_events_pending
    ON outbox_events (id)
    WHERE published_at IS NULL AND failed_at IS NULL;

CREATE INDEX idx_outbox_events_pending_aggregate
    ON outbox_events (aggregate_type, aggregate_id, id)
    WHERE published_at IS NULL AND failed_at IS NULL;
