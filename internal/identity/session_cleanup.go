package identity

import "context"

type SessionCleanupRepository interface {
	DeleteExpiredSessions(ctx context.Context) (int64, error)
}
