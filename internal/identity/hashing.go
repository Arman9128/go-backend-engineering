package identity

import (
	"context"
	"errors"
	"runtime"
	"time"
)

// ErrBusy means too many passwords are being hashed at once: the request
// waited for a turn and gave up. The client should retry shortly.
var ErrBusy = errors.New("too many sign-ins at once, try again shortly")

// defaultHashWait is how long a request waits for a turn to hash.
const defaultHashWait = 10 * time.Second

// passwordHasher bounds how many Argon2id hashes run at once. Each holds
// argonMemory (64 MiB) and keeps argonParallelism threads busy, so without
// a bound a crowd of sign-ins runs a small server out of memory: the load
// test saw the kernel kill a 1 GB server at 8 sign-ins at once. Waiting
// requests hold no hashing memory.
type passwordHasher struct {
	slots chan struct{}
	wait  time.Duration
}

// newPasswordHasher allows limit hashes at once; limit 0 means one per CPU
// the process may use, which follows a container's CPU limit.
func newPasswordHasher(limit int, wait time.Duration) *passwordHasher {
	if limit <= 0 {
		limit = runtime.GOMAXPROCS(0)
	}
	return &passwordHasher{slots: make(chan struct{}, limit), wait: wait}
}

// run waits up to h.wait for a turn, then runs hash. It returns ErrBusy
// when no turn came, and the context's error when the request ended.
func (h *passwordHasher) run(ctx context.Context, hash func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(h.wait)
	defer timer.Stop()

	select {
	case h.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrBusy
	}
	defer func() { <-h.slots }()

	hash()
	return nil
}

// SetPasswordHashLimit sets how many passwords may be hashed at once and
// how long a request waits for a turn. limit 0 means one per CPU.
func (s *Service) SetPasswordHashLimit(limit int, wait time.Duration) {
	s.hasher = newPasswordHasher(limit, wait)
}

func (s *Service) hashPassword(ctx context.Context, password string) (string, error) {
	var (
		hash string
		err  error
	)
	if runErr := s.hasher.run(ctx, func() { hash, err = HashPassword(password) }); runErr != nil {
		return "", runErr
	}
	return hash, err
}

func (s *Service) verifyPassword(ctx context.Context, password, encodedHash string) (bool, error) {
	var (
		valid bool
		err   error
	)
	if runErr := s.hasher.run(ctx, func() { valid, err = VerifyPassword(password, encodedHash) }); runErr != nil {
		return false, runErr
	}
	return valid, err
}
