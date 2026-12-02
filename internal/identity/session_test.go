package identity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNewSession(t *testing.T) {
	userID := uuid.New()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	session, token, err := NewSession(userID, now)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	if session.ID == uuid.Nil {
		t.Fatal("session ID must not be empty")
	}

	if session.UserID != userID {
		t.Fatalf("session user ID = %s, want %s", session.UserID, userID)
	}

	if session.CreatedAt != now {
		t.Fatalf("session created at = %v, want %v", session.CreatedAt, now)
	}

	if !session.ExpiresAt.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("session expires at = %v, want %v", session.ExpiresAt, now.Add(24*time.Hour))
	}

	tokenBytes, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("decode generated token: %v", err)
	}

	if len(tokenBytes) != sessionTokenLength {
		t.Fatalf("token bytes length = %d, want %d", len(tokenBytes), sessionTokenLength)
	}

	expectedHash := sha256.Sum256(tokenBytes)
	if !bytes.Equal(session.TokenHash, expectedHash[:]) {
		t.Fatal("stored token hash does not match generated token")
	}
}

func TestNewSessionGeneratesUniqueTokens(t *testing.T) {
	userID := uuid.New()
	now := time.Now()

	_, firstToken, err := NewSession(userID, now)
	if err != nil {
		t.Fatalf("create first session: %v", err)
	}

	_, secondToken, err := NewSession(userID, now)
	if err != nil {
		t.Fatalf("create second session: %v", err)
	}

	if firstToken == secondToken {
		t.Fatal("generated identical session tokens")
	}
}

func TestHashSessionToken(t *testing.T) {
	_, token, err := NewSession(uuid.New(), time.Now())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	actualHash, err := HashSessionToken(token)
	if err != nil {
		t.Fatalf("hash session token: %v", err)
	}

	tokenBytes, _ := base64.RawURLEncoding.DecodeString(token)
	expectedHash := sha256.Sum256(tokenBytes)

	if !bytes.Equal(actualHash, expectedHash[:]) {
		t.Fatal("session token hash mismatch")
	}
}

func TestHashSessionTokenRejectsInvalidTokens(t *testing.T) {
	tests := []struct {
		name  string
		token string
	}{
		{name: "empty token", token: ""},
		{name: "invalid base64", token: "%%%"},
		{name: "too short", token: base64.RawURLEncoding.EncodeToString([]byte("short"))},
		{name: "too long", token: base64.RawURLEncoding.EncodeToString(make([]byte, 64))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hash, err := HashSessionToken(tt.token)
			if err == nil {
				t.Fatal("expected invalid session token error")
			}
			if hash != nil {
				t.Fatal("expected nil hash for invalid token")
			}
		})
	}
}
