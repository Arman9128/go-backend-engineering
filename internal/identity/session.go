package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	sessionTokenLength = 32
	sessionDuration    = 24 * time.Hour
)

func NewSession(userID uuid.UUID, now time.Time) (Session, string, error) {
	tokenBytes := make([]byte, sessionTokenLength)

	if _, err := rand.Read(tokenBytes); err != nil {
		return Session{}, "", fmt.Errorf("generate session token: %w", err)
	}

	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	tokenHash := sha256.Sum256(tokenBytes)

	session := Session{
		ID:        uuid.New(),
		UserID:    userID,
		TokenHash: tokenHash[:],
		ExpiresAt: now.Add(sessionDuration),
		CreatedAt: now,
	}

	return session, token, nil
}

func HashSessionToken(token string) ([]byte, error) {
	tokenBytes, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, fmt.Errorf("decode session token: %w", ErrInvalidSession)
	}

	if len(tokenBytes) != sessionTokenLength {
		return nil, ErrInvalidSession
	}

	hash := sha256.Sum256(tokenBytes)

	return hash[:], nil
}
