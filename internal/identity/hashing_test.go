package identity

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPasswordHasherBoundsConcurrentHashes(t *testing.T) {
	hasher := newPasswordHasher(2, time.Minute)
	var running, highest atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := hasher.run(context.Background(), func() {
				now := running.Add(1)
				for {
					seen := highest.Load()
					if now <= seen || highest.CompareAndSwap(seen, now) {
						break
					}
				}
				time.Sleep(5 * time.Millisecond)
				running.Add(-1)
			})
			if err != nil {
				t.Errorf("run: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := highest.Load(); got != 2 {
		t.Errorf("highest concurrent hashes = %d, want 2", got)
	}
}

func TestPasswordHasherGivesUpWhenBusy(t *testing.T) {
	hasher := newPasswordHasher(1, 20*time.Millisecond)
	hasher.slots <- struct{}{} // another hash holds the only turn

	ran := false
	started := time.Now()
	if err := hasher.run(context.Background(), func() { ran = true }); !errors.Is(err, ErrBusy) {
		t.Fatalf("error = %v, want ErrBusy", err)
	}
	if ran || time.Since(started) < 20*time.Millisecond {
		t.Errorf("ran = %v after %s, want no hash after waiting the full time", ran, time.Since(started))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := hasher.run(ctx, func() { ran = true }); !errors.Is(err, context.Canceled) || ran {
		t.Errorf("canceled request: error = %v, ran = %v; want context.Canceled and no hash", err, ran)
	}

	<-hasher.slots
	if err := hasher.run(context.Background(), func() { ran = true }); err != nil || !ran {
		t.Errorf("free turn: error = %v, ran = %v; want the hash to run", err, ran)
	}
	if len(hasher.slots) != 0 {
		t.Error("turn was not returned after the hash")
	}
}

func TestPasswordHasherDefaultsToCPUs(t *testing.T) {
	if got := cap(newPasswordHasher(0, time.Second).slots); got < 1 {
		t.Errorf("default limit = %d, want at least 1", got)
	}
}

// TestServiceReportsBusyHashing checks that sign-in, registration and
// invitation acceptance give up with ErrBusy when every turn is taken,
// without touching the repository.
func TestServiceReportsBusyHashing(t *testing.T) {
	repository := newInvitationMockRepository()
	service := NewService(repository)
	if _, err := service.Register(context.Background(), "user@example.com", "User", "correct-horse-battery"); err != nil {
		t.Fatalf("register: %v", err)
	}
	token := repository.invite(t, Invitation{Email: "bob@example.com", ExpiresAt: time.Now().Add(time.Hour)})

	service.SetPasswordHashLimit(1, 10*time.Millisecond)
	service.hasher.slots <- struct{}{}
	defer func() { <-service.hasher.slots }()
	repository.getUserByEmailCalls = 0

	if _, err := service.Login(context.Background(), "user@example.com", "correct-horse-battery"); !errors.Is(err, ErrBusy) {
		t.Errorf("login error = %v, want ErrBusy", err)
	}
	if _, err := service.Login(context.Background(), "nobody@example.com", "correct-horse-battery"); !errors.Is(err, ErrBusy) {
		t.Errorf("login of an unknown email error = %v, want ErrBusy like a known one", err)
	}
	if _, err := service.Register(context.Background(), "new@example.com", "New", "correct-horse-battery"); !errors.Is(err, ErrBusy) {
		t.Errorf("register error = %v, want ErrBusy", err)
	}
	if _, _, err := service.AcceptInvitation(context.Background(), token, "Bob", "correct-horse-battery"); !errors.Is(err, ErrBusy) {
		t.Errorf("accept invitation error = %v, want ErrBusy", err)
	}
	if _, ok := repository.users["new@example.com"]; ok || repository.acceptHash != nil {
		t.Error("a busy request changed the repository")
	}
}
