-- The job monitoring dashboard lists and counts outbox events that are no
-- longer retried. They should be rare, so a partial index stays small and
-- costs nothing when events are published normally.
CREATE INDEX idx_outbox_events_failed
    ON outbox_events (id)
    WHERE failed_at IS NOT NULL;
