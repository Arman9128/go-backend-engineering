package task

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound          = errors.New("task not found")
	ErrBoardNotFound     = errors.New("board not found")
	ErrInvalidStatus     = errors.New("invalid task status")
	ErrInvalidTransition = errors.New("invalid task status transition")
)

type Board struct {
	ID        int64
	UserID    uuid.UUID
	Name      string
	IsDefault bool
	TaskCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Task struct {
	ID          int64
	UserID      *uuid.UUID
	BoardID     *int64
	Name        string
	Description string
	Status      string
	Position    int64
	CreatedAt   time.Time
	Tags        []string
}

type Activity struct {
	ID        int64          `json:"id"`
	TaskID    int64          `json:"task_id"`
	ActorID   *uuid.UUID     `json:"actor_id"`
	Action    string         `json:"action"`
	Details   map[string]any `json:"details"`
	CreatedAt time.Time      `json:"created_at"`
}

const (
	ActivityCreated       = "created"
	ActivityUpdated       = "updated"
	ActivityStatusChanged = "status_changed"
	ActivityDeleted       = "deleted"
)

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
	StatusRejected   = "rejected"
)

func IsValidStatus(status string) bool {
	switch status {
	case StatusPending, StatusProcessing, StatusCompleted, StatusFailed, StatusRejected:
		return true
	default:
		return false
	}
}
