package identity

import "context"

type Repository interface {
	CreateUserAndSession(
		ctx context.Context,
		user User,
		session Session,
	) error

	GetUserByEmail(ctx context.Context, email string) (User, error)

	CreateSession(ctx context.Context, session Session) error

	GetUserBySessionTokenHash(
		ctx context.Context,
		tokenHash []byte,
	) (User, error)

	RevokeSession(ctx context.Context, tokenHash []byte) error
}
