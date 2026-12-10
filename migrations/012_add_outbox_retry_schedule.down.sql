DROP INDEX idx_outbox_events_pending_aggregate;
DROP INDEX idx_outbox_events_pending;

ALTER TABLE outbox_events
    DROP COLUMN failed_at,
    DROP COLUMN next_attempt_at;

CREATE INDEX idx_outbox_events_unpublished
    ON outbox_events (created_at, id)
    WHERE published_at IS NULL;
