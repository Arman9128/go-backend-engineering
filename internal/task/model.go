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
	ErrInvalidMove       = errors.New("invalid task move")
	// ErrOrderConflict means the client's view of a column is out of date:
	// the task IDs it sent no longer match the column contents.
	ErrOrderConflict = errors.New("task order is out of date")
	// ErrForbidden means the user can see the board but their role does not
	// allow the change.
	ErrForbidden        = errors.New("operation not permitted for this board role")
	ErrUserNotFound     = errors.New("user not found")
	ErrMemberExists     = errors.New("user is already a board member")
	ErrMemberNotFound   = errors.New("board member not found")
	ErrInvalidBoardRole = errors.New("invalid board role")
)

// Board roles. The owner manages the board and its members, an editor
// changes tasks, and a viewer only reads.
const (
	BoardRoleOwner  = "owner"
	BoardRoleEditor = "editor"
	BoardRoleViewer = "viewer"
)

// IsAssignableBoardRole reports whether role can be given to a member.
// Ownership is not assignable: every board has exactly its creator as owner.
func IsAssignableBoardRole(role string) bool {
	return role == BoardRoleEditor || role == BoardRoleViewer
}

// CanEditBoard reports whether a member with role may change tasks.
func CanEditBoard(role string) bool {
	return role == BoardRoleOwner || role == BoardRoleEditor
}

// Actor is the user performing a board operation. Admin is true for global
// administrators, who may act on any board as its owner.
type Actor struct {
	ID    uuid.UUID
	Admin bool
}

type BoardMember struct {
	BoardID   int64
	UserID    uuid.UUID
	Email     string
	Name      string
	Role      string
	CreatedAt time.Time
}

// TaskMove moves a task to a status column of its board and sets the order
// of that column in a single step. TaskIDs is the complete destination
// column after the move, in display order, and must include TaskID.
type TaskMove struct {
	BoardID int64
	TaskID  int64
	Status  string
	TaskIDs []int64
}

type Board struct {
	ID        int64
	UserID    uuid.UUID
	Name      string
	IsDefault bool
	// Role is the requesting user's role on the board; empty when the board
	// was listed for an administrator who is not a member.
	Role      string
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
	ActivityMoved         = "moved"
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
