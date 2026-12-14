package task

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound      = errors.New("task not found")
	ErrBoardNotFound = errors.New("board not found")
	ErrInvalidMove   = errors.New("invalid task move")
	// ErrOrderConflict means the client's view of a column is out of date:
	// the task IDs it sent no longer match the column contents or, apart
	// from the moved task, the column order.
	ErrOrderConflict = errors.New("task order is out of date")
	// ErrForbidden means the user can see the board but their role does not
	// allow the change.
	ErrForbidden        = errors.New("operation not permitted for this board role")
	ErrUserNotFound     = errors.New("user not found")
	ErrMemberExists     = errors.New("user is already a board member")
	ErrMemberNotFound   = errors.New("board member not found")
	ErrInvalidBoardRole = errors.New("invalid board role")
	// ErrStatusNotFound means the status does not exist on the board.
	ErrStatusNotFound = errors.New("status not found on this board")
	// ErrInvalidStatus means a status's name or color is invalid.
	ErrInvalidStatus = errors.New("invalid status")
	// ErrStatusExists means the board already has a status with that name.
	ErrStatusExists = errors.New("a status with this name already exists on the board")
	// ErrWorkflowConflict means a workflow change would leave the board in an
	// unusable state, such as deleting its last or initial status.
	ErrWorkflowConflict = errors.New("workflow change is not allowed")
	// ErrInvalidTask means a task's name, description or priority is invalid.
	ErrInvalidTask = errors.New("invalid task")
	// ErrInvalidAssignee means the assignee is not an owner or editor of
	// the task's board.
	ErrInvalidAssignee = errors.New("assignee must be an owner or editor of the board")
	// ErrTaskArchived means the task is archived: it is read-only until it
	// is restored, and it cannot be archived again.
	ErrTaskArchived = errors.New("task is archived; restore it first")
	// ErrNotArchived means a restore was asked for a task that is not
	// archived.
	ErrNotArchived = errors.New("task is not archived")
)

// Task priorities, from most to least urgent, as in Jira.
const (
	PriorityHighest = "highest"
	PriorityHigh    = "high"
	PriorityMedium  = "medium"
	PriorityLow     = "low"
	PriorityLowest  = "lowest"
)

// Priorities lists the priorities from most to least urgent.
var Priorities = []string{PriorityHighest, PriorityHigh, PriorityMedium, PriorityLow, PriorityLowest}

// DefaultPriority is the priority of a task created without one.
const DefaultPriority = PriorityMedium

func IsValidPriority(priority string) bool {
	switch priority {
	case PriorityHighest, PriorityHigh, PriorityMedium, PriorityLow, PriorityLowest:
		return true
	default:
		return false
	}
}

// MaxBoardStatuses bounds the number of columns a board can have.
const MaxBoardStatuses = 20

// BoardStatus is one workflow column of a board. Exactly one status of a
// board is initial: new tasks start there. Exactly one is final: its tasks
// are done, for project analytics and overdue marks.
type BoardStatus struct {
	ID        int64
	BoardID   int64
	Name      string
	Color     string
	Position  int
	IsInitial bool
	// IsFinal marks the one status whose tasks are done.
	IsFinal   bool
	TaskCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// StatusRef is the status of a task as tasks report it.
type StatusRef struct {
	ID    int64
	Name  string
	Color string
}

// StatusDraft holds the editable fields of a status. A nil field is left
// unchanged by an update.
type StatusDraft struct {
	Name      *string
	Color     *string
	IsInitial *bool
	IsFinal   *bool
}

// StatusDeletion deletes a status; tasks still in it move to the end of
// TargetStatusID, which is required only when the status is not empty.
type StatusDeletion struct {
	BoardID        int64
	StatusID       int64
	TargetStatusID int64
}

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
	BoardID  int64
	TaskID   int64
	StatusID int64
	TaskIDs  []int64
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
	// Project is the project the board belongs to, or nil.
	Project   *ProjectRef
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Task struct {
	ID      int64
	UserID  *uuid.UUID
	BoardID int64
	Name    string
	// Description is sanitized HTML from the rich-text editor.
	Description string
	Priority    string
	// Status is the task's column. When saving a new task, a non-zero
	// Status.ID chooses the column; otherwise the board's initial status
	// is used.
	Status   StatusRef
	Position int64
	// Assignee is the board member working on the task, or nil.
	Assignee *Assignee
	// DueDate is a calendar day (midnight UTC), or nil.
	DueDate *time.Time
	// CommentCount is the number of comments on the task.
	CommentCount int
	CreatedAt    time.Time
	// ProcessedAt is set once the background worker has handled the task.
	ProcessedAt *time.Time
	// Labels are the task's labels, by name; never nil once loaded.
	Labels []LabelRef
	// ArchivedAt is when the task was archived, or nil for an active task.
	// An archived task keeps its status and is hidden from the board.
	ArchivedAt *time.Time
	// ArchivedBy is the user who archived the task; nil for an active task
	// or once that user's account is deleted.
	ArchivedBy *UserRef
}

// UserRef names a user: a task's assignee or a comment's author.
type UserRef struct {
	ID    uuid.UUID
	Name  string
	Email string
}

// Assignee is the user a task is assigned to.
type Assignee = UserRef

// TaskEdit holds the editable fields of a task. An empty Priority leaves the
// priority unchanged. The assignee changes only when SetAssignee is true:
// to AssigneeID, or to nobody when AssigneeID is nil. The due date works
// the same way with SetDueDate and DueDate, and the labels with SetLabels
// and LabelIDs.
type TaskEdit struct {
	Name        string
	Description string
	Priority    string
	SetAssignee bool
	AssigneeID  *uuid.UUID
	SetDueDate  bool
	DueDate     *time.Time
	SetLabels   bool
	LabelIDs    []int64
}

// NewTask describes a task to create. A nil BoardID means the user's
// default board; a zero StatusID means the board's initial status; an
// empty Priority means DefaultPriority.
type NewTask struct {
	BoardID     *int64
	StatusID    int64
	Name        string
	Description string
	Priority    string
	// AssigneeID assigns the new task to an owner or editor of the board.
	AssigneeID *uuid.UUID
	// DueDate is a calendar day; any time of day is dropped.
	DueDate *time.Time
	// LabelIDs are labels of the task's board.
	LabelIDs []int64
}

// DueDateLayout is how due dates are written in the API and events.
const DueDateLayout = "2006-01-02"

// NormalizeDueDate keeps only the calendar day of date, at midnight UTC.
func NormalizeDueDate(date *time.Time) *time.Time {
	if date == nil {
		return nil
	}
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	return &day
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
	ActivityCreated  = "created"
	ActivityUpdated  = "updated"
	ActivityMoved    = "moved"
	ActivityDeleted  = "deleted"
	ActivityArchived = "archived"
	ActivityRestored = "restored"
)

// BoardActivity is one change to a board's workflow. Like task activity it
// outlives the board: after the board is deleted, only administrators can
// read it.
type BoardActivity struct {
	ID      int64      `json:"id"`
	BoardID int64      `json:"board_id"`
	ActorID *uuid.UUID `json:"actor_id"`
	// ActorName is the acting user's current name; empty when the user was
	// deleted.
	ActorName string         `json:"actor_name"`
	Action    string         `json:"action"`
	Details   map[string]any `json:"details"`
	CreatedAt time.Time      `json:"created_at"`
}

// Board activity actions: the workflow changes that are recorded. They match
// the change field of the board.workflow_changed event.
const (
	BoardActivityStatusCreated     = "status_created"
	BoardActivityStatusUpdated     = "status_updated"
	BoardActivityStatusesReordered = "statuses_reordered"
	BoardActivityStatusDeleted     = "status_deleted"
)
