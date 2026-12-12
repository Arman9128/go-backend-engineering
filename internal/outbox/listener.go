package outbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// EventsChannel is the Postgres NOTIFY channel that migration 026 signals
// after every statement inserting into outbox_events.
const EventsChannel = "outbox_events"

// listenRetryDelay is how long Listen waits before reconnecting after the
// listening connection fails.
const listenRetryDelay = time.Second

// Listen holds one connection from db listening on EventsChannel and sends
// on wake whenever a transaction that wrote outbox events commits. It also
// sends once each time it (re)connects, because notifications sent while it
// was not listening are lost. Sends never block: wake should have a buffer
// of one, so many notifications collapse into a single pending wakeup.
//
// Listen runs until ctx is cancelled, reconnecting after failures. The
// publisher must still poll on a timer: a wakeup is a hint, not a guarantee.
func Listen(ctx context.Context, db *sql.DB, wake chan<- struct{}) {
	listen(ctx, db, EventsChannel, wake)
}

// listen is Listen on any channel, so that tests can listen on a channel
// of their own instead of the database-wide EventsChannel.
func listen(ctx context.Context, db *sql.DB, channel string, wake chan<- struct{}) {
	for {
		err := listenOnce(ctx, db, channel, wake)
		if ctx.Err() != nil {
			return
		}
		log.Printf("Outbox listener error: %v", err)

		select {
		case <-ctx.Done():
			return
		case <-time.After(listenRetryDelay):
		}
	}
}

func listenOnce(ctx context.Context, db *sql.DB, channel string, wake chan<- struct{}) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("get listener connection: %w", err)
	}
	defer func() {
		// The connection goes back to the pool, so it must stop
		// listening first. If ctx cancelled a wait, the pgx connection is
		// already closed and the pool discards it.
		unlistenCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlistenCtx, "UNLISTEN *")
		_ = conn.Close()
	}()

	return conn.Raw(func(driverConn any) error {
		stdlibConn, ok := driverConn.(*stdlib.Conn)
		if !ok {
			return errors.New("outbox listener needs the pgx stdlib driver")
		}
		pgxConn := stdlibConn.Conn()

		if _, err := pgxConn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
			return fmt.Errorf("listen %s: %w", channel, err)
		}
		signal(wake)

		for {
			if _, err := pgxConn.WaitForNotification(ctx); err != nil {
				return fmt.Errorf("wait for notification: %w", err)
			}
			signal(wake)
		}
	})
}

func signal(wake chan<- struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}
