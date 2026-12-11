-- New outbox events wake the publisher at once instead of at its next
-- poll: the publisher LISTENs on outbox_events. PostgreSQL delivers the
-- notification when the inserting transaction commits, drops it when the
-- transaction rolls back, and folds identical notifications of one
-- transaction into one.
CREATE FUNCTION notify_outbox_event() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('outbox_events', '');
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER outbox_events_notify
    AFTER INSERT ON outbox_events
    FOR EACH STATEMENT
    EXECUTE FUNCTION notify_outbox_event();
