package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

// Reasons recorded when the service clears assignees on its own.
const (
	unassignReasonMemberRemoved = "member_removed"
	unassignReasonBecameViewer  = "member_became_viewer"
)

// resolveAssignee returns userID as an assignee of a task on boardID. Only
// owners and editors can be assigned. The member row stays share-locked
// until the transaction ends, so the member cannot be removed or made a
// viewer before the assignment commits.
func resolveAssignee(ctx context.Context, tx *sql.Tx, boardID int64, userID uuid.UUID) (*task.Assignee, error) {
	var (
		assignee task.Assignee
		role     string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT u.id, u.name, u.email, m.role
		FROM board_members AS m
		JOIN users AS u ON u.id = m.user_id
		WHERE m.board_id = $1 AND m.user_id = $2
		FOR SHARE OF m
	`, boardID, userID).Scan(&assignee.ID, &assignee.Name, &assignee.Email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("user %s is not a member of board %d: %w", userID, boardID, task.ErrInvalidAssignee)
	}
	if err != nil {
		return nil, fmt.Errorf("find assignee %s: %w", userID, err)
	}
	if !task.CanEditBoard(role) {
		return nil, fmt.Errorf("user %s is a %s of board %d: %w", userID, role, boardID, task.ErrInvalidAssignee)
	}
	return &assignee, nil
}

// assigneeID returns the assignee's ID for SQL parameters and payloads.
func assigneeID(assignee *task.Assignee) any {
	if assignee == nil {
		return nil
	}
	return assignee.ID
}

// assigneePayload is an assignee as event payloads carry it.
func assigneePayload(assignee *task.Assignee) any {
	if assignee == nil {
		return nil
	}
	return map[string]any{
		"id":    assignee.ID,
		"name":  assignee.Name,
		"email": assignee.Email,
	}
}

// assigneeLabel names an assignee in activity details; "" is nobody.
func assigneeLabel(assignee *task.Assignee) string {
	if assignee == nil {
		return ""
	}
	if assignee.Name != "" {
		return assignee.Name
	}
	return assignee.Email
}

// scanAssignee builds an assignee from a LEFT JOIN on users.
func scanAssignee(id uuid.NullUUID, name, email sql.NullString) *task.Assignee {
	if !id.Valid {
		return nil
	}
	return &task.Assignee{ID: id.UUID, Name: name.String, Email: email.String}
}

// unassignMemberTasks clears userID as the assignee of their tasks on
// boardID, recording a task.updated event and an activity entry for each.
// Callers run it before locking the member row as well as after: the
// first call takes the task locks in the same order as task updates, the
// second catches tasks assigned in between.
func unassignMemberTasks(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	userID uuid.UUID,
	actorID uuid.UUID,
	reason string,
) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT t.id, t.user_id, t.name, t.description, t.priority, t.due_date, u.name, u.email
		FROM tasks AS t
		JOIN users AS u ON u.id = t.assignee_id
		WHERE t.board_id = $1 AND t.assignee_id = $2
		ORDER BY t.id
		FOR UPDATE OF t
	`, boardID, userID)
	if err != nil {
		return fmt.Errorf("lock tasks assigned to %s: %w", userID, err)
	}

	type assignedTask struct {
		id                      int64
		owner                   uuid.NullUUID
		name, description, prio string
		dueDate                 sql.NullTime
		assignee                task.Assignee
	}
	var tasks []assignedTask
	for rows.Next() {
		item := assignedTask{assignee: task.Assignee{ID: userID}}
		if err := rows.Scan(&item.id, &item.owner, &item.name, &item.description, &item.prio,
			&item.dueDate, &item.assignee.Name, &item.assignee.Email); err != nil {
			rows.Close()
			return fmt.Errorf("scan task assigned to %s: %w", userID, err)
		}
		tasks = append(tasks, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read tasks assigned to %s: %w", userID, err)
	}

	for _, item := range tasks {
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET assignee_id = NULL WHERE id = $1`, item.id); err != nil {
			return fmt.Errorf("unassign task %d: %w", item.id, err)
		}
		var owner any
		if item.owner.Valid {
			owner = item.owner.UUID
		}
		labels, err := taskLabels(ctx, tx, item.id)
		if err != nil {
			return err
		}
		actor := actorID
		if err := recordTaskChange(ctx, tx, item.id, &actor,
			"task.updated", map[string]any{
				"id":          item.id,
				"user_id":     owner,
				"board_id":    boardID,
				"name":        item.name,
				"description": item.description,
				"priority":    item.prio,
				"assignee_id": nil,
				"assignee":    nil,
				"due_date":    dueDateValue(scanDueDate(item.dueDate)),
				"labels":      labels,
			},
			task.ActivityUpdated, map[string]any{
				"assignee": map[string]any{
					"old": assigneeLabel(&item.assignee),
					"new": "",
				},
				"assignee_id": map[string]any{
					"old": userID,
					"new": nil,
				},
				"reason": reason,
			},
		); err != nil {
			return err
		}
	}
	return nil
}

// dueDateValue is a due date for SQL parameters, payloads and activity:
// "YYYY-MM-DD", or nil for no due date.
func dueDateValue(date *time.Time) any {
	if date == nil {
		return nil
	}
	return date.Format(task.DueDateLayout)
}

// scanDueDate reads a DATE column.
func scanDueDate(date sql.NullTime) *time.Time {
	if !date.Valid {
		return nil
	}
	return task.NormalizeDueDate(&date.Time)
}
