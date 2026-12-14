package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

type PostgresStorage struct {
	db *sql.DB
}

func NewPostgresStorage(db *sql.DB) *PostgresStorage {
	return &PostgresStorage{
		db: db,
	}
}

// SaveForUserContext creates a task in the initial status of its board.
// A task without a board goes to the user's default board, which is
// created when the user has none.
func (s *PostgresStorage) SaveForUserContext(ctx context.Context, taskData *task.Task) error {
	return s.saveTask(ctx, taskData, false)
}

// SaveForAdminContext saves a task created by an administrator, who may add
// tasks to boards they are not a member of.
func (s *PostgresStorage) SaveForAdminContext(ctx context.Context, taskData *task.Task) error {
	return s.saveTask(ctx, taskData, true)
}

func (s *PostgresStorage) saveTask(ctx context.Context, taskData *task.Task, admin bool) error {
	if taskData == nil || taskData.UserID == nil || *taskData.UserID == uuid.Nil {
		return fmt.Errorf("save user task: valid user ID is required")
	}
	userID := *taskData.UserID

	labelIDs := make([]int64, 0, len(taskData.Labels))
	for _, label := range taskData.Labels {
		labelIDs = append(labelIDs, label.ID)
	}
	priority := taskData.Priority
	if priority == "" {
		priority = task.DefaultPriority
	}

	var (
		taskID    int64
		createdAt time.Time
		boardID   = taskData.BoardID
		status    task.StatusRef
		position  int64
		assignee  *task.Assignee
		labels    []task.LabelRef
	)
	err := s.withTx(ctx, "task creation", func(tx *sql.Tx) error {
		if boardID == 0 {
			defaultBoardID, err := ensureDefaultBoard(ctx, tx, userID)
			if err != nil {
				return err
			}
			boardID = defaultBoardID
		} else {
			// A nil user skips the membership check, as for the other
			// administrator operations.
			member := &userID
			if admin {
				member = nil
			}
			if err := lockBoardForUpdate(ctx, tx, boardID, member); err != nil {
				return err
			}
		}

		// The requested status, or the board's initial one; the new task
		// goes to the end of that column's active tasks.
		err := tx.QueryRowContext(ctx, `
			SELECT s.id, s.name, s.color,
			       (SELECT COALESCE(MAX(t.position), -1) + 1 FROM tasks AS t
			        WHERE t.status_id = s.id AND t.archived_at IS NULL)
			FROM board_statuses AS s
			WHERE s.board_id = $1 AND (CASE WHEN $2::bigint > 0 THEN s.id = $2 ELSE s.is_initial END)
		`, boardID, taskData.Status.ID).Scan(&status.ID, &status.Name, &status.Color, &position)
		if errors.Is(err, sql.ErrNoRows) && taskData.Status.ID > 0 {
			return task.ErrStatusNotFound
		}
		if err != nil {
			return fmt.Errorf("get status of board %d for a new task: %w", boardID, err)
		}

		if taskData.Assignee != nil {
			if assignee, err = resolveAssignee(ctx, tx, boardID, taskData.Assignee.ID); err != nil {
				return err
			}
		}
		if labels, err = resolveLabels(ctx, tx, boardID, labelIDs); err != nil {
			return err
		}

		if err := tx.QueryRowContext(ctx, `
			INSERT INTO tasks (user_id, board_id, status_id, name, description, priority, position, assignee_id, due_date)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id, created_at
		`, userID, boardID, status.ID, taskData.Name, taskData.Description, priority, position,
			assigneeID(assignee), dueDateValue(taskData.DueDate)).Scan(&taskID, &createdAt); err != nil {
			return fmt.Errorf("save task in PostgreSQL: %w", err)
		}
		if err := setTaskLabels(ctx, tx, boardID, taskID, labels); err != nil {
			return err
		}

		return recordTaskChange(ctx, tx, taskID, &userID,
			"task.created", map[string]any{
				"id":          taskID,
				"user_id":     userID,
				"board_id":    boardID,
				"name":        taskData.Name,
				"description": taskData.Description,
				"priority":    priority,
				"assignee_id": assigneeID(assignee),
				"assignee":    assigneePayload(assignee),
				"due_date":    dueDateValue(taskData.DueDate),
				"status_id":   status.ID,
				"status":      statusPayload(status),
				"position":    position,
				"created_at":  createdAt,
				"labels":      labels,
			},
			task.ActivityCreated, map[string]any{
				"name":        taskData.Name,
				"description": taskData.Description,
				"priority":    priority,
				"assignee":    assigneeLabel(assignee),
				"due_date":    dueDateValue(taskData.DueDate),
				"status":      status.Name,
				"status_id":   status.ID,
				"labels":      labelNames(labels),
			},
		)
	})
	if err != nil {
		return err
	}

	taskData.ID = taskID
	taskData.BoardID = boardID
	taskData.Status = status
	taskData.Priority = priority
	taskData.Assignee = assignee
	taskData.Position = position
	taskData.CreatedAt = createdAt
	taskData.Labels = labels
	return nil
}

// ensureDefaultBoard returns the user's default board, creating it (and
// the owner membership) when missing, and locks it.
func ensureDefaultBoard(ctx context.Context, tx *sql.Tx, userID uuid.UUID) (int64, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO boards (user_id, name, is_default)
		VALUES ($1, 'My Board', TRUE)
		ON CONFLICT (user_id) WHERE is_default = TRUE DO NOTHING
	`, userID); err != nil {
		return 0, fmt.Errorf("ensure default task board: %w", err)
	}

	var boardID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT id FROM boards WHERE user_id = $1 AND is_default = TRUE FOR UPDATE
	`, userID).Scan(&boardID); err != nil {
		return 0, fmt.Errorf("get default task board: %w", err)
	}
	if err := insertBoardOwner(ctx, tx, boardID, userID); err != nil {
		return 0, err
	}
	return boardID, nil
}

// statusPayload is a status as event payloads carry it.
func statusPayload(status task.StatusRef) map[string]any {
	return map[string]any{
		"id":    status.ID,
		"name":  status.Name,
		"color": status.Color,
	}
}

func (s *PostgresStorage) CreateBoardForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	name string,
) (task.Board, error) {
	if userID == uuid.Nil || name == "" {
		return task.Board{}, fmt.Errorf("create user board: valid user ID and name are required")
	}

	var board task.Board
	err := s.withTx(ctx, "board creation", func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO boards (user_id, name, is_default)
			VALUES ($1, $2, FALSE)
			RETURNING id, user_id, name, is_default, created_at, updated_at
		`, userID, name).Scan(
			&board.ID,
			&board.UserID,
			&board.Name,
			&board.IsDefault,
			&board.CreatedAt,
			&board.UpdatedAt,
		); err != nil {
			return fmt.Errorf("create board in PostgreSQL: %w", err)
		}
		return insertBoardOwner(ctx, tx, board.ID, userID)
	})
	if err != nil {
		return task.Board{}, err
	}

	board.Role = task.BoardRoleOwner
	return board, nil
}

func (s *PostgresStorage) ListBoardsForUserContext(
	ctx context.Context,
	userID uuid.UUID,
) ([]task.Board, error) {
	if userID == uuid.Nil {
		return nil, fmt.Errorf("list user boards: valid user ID is required")
	}
	return s.listBoardsContext(ctx, `
                -- A board is the default only for its owner: a shared default
                -- board is an ordinary board to its other members.
                SELECT b.id, b.user_id, b.name, b.is_default AND b.user_id = $1, m.role,
                       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id AND t.archived_at IS NULL), pr.id, pr.name,
                       b.created_at, b.updated_at
                FROM boards b
                LEFT JOIN projects pr ON pr.id = b.project_id
                JOIN board_members m ON m.board_id = b.id AND m.user_id = $1
                ORDER BY b.created_at DESC, b.id DESC
        `, userID)
}

func (s *PostgresStorage) ListBoardsForAdminContext(ctx context.Context) ([]task.Board, error) {
	return s.listBoardsContext(ctx, `
                SELECT b.id, b.user_id, b.name, b.is_default, '' AS role,
                       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id AND t.archived_at IS NULL), pr.id, pr.name,
                       b.created_at, b.updated_at
                FROM boards b
                LEFT JOIN projects pr ON pr.id = b.project_id
                ORDER BY b.created_at DESC, b.id DESC
        `)
}

// scanBoard reads a board selected as id, user_id, name, is_default, role,
// task count, project ID, project name, created_at, updated_at.
func scanBoard(row rowScanner) (task.Board, error) {
	var (
		board       task.Board
		projectID   sql.NullInt64
		projectName sql.NullString
	)
	if err := row.Scan(
		&board.ID,
		&board.UserID,
		&board.Name,
		&board.IsDefault,
		&board.Role,
		&board.TaskCount,
		&projectID,
		&projectName,
		&board.CreatedAt,
		&board.UpdatedAt,
	); err != nil {
		return task.Board{}, err
	}
	if projectID.Valid {
		board.Project = &task.ProjectRef{ID: projectID.Int64, Name: projectName.String}
	}
	return board, nil
}

func (s *PostgresStorage) listBoardsContext(
	ctx context.Context,
	query string,
	args ...any,
) ([]task.Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list boards from PostgreSQL: %w", err)
	}
	defer rows.Close()

	boards := make([]task.Board, 0)
	for rows.Next() {
		board, err := scanBoard(rows)
		if err != nil {
			return nil, fmt.Errorf("scan board from PostgreSQL: %w", err)
		}
		boards = append(boards, board)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate boards from PostgreSQL: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close board rows: %w", err)
	}
	return boards, nil
}

func (s *PostgresStorage) ListTasksForUserBoardContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	if userID == uuid.Nil || boardID <= 0 {
		return nil, 0, fmt.Errorf("list user board tasks: valid user and board IDs are required")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx, `
                SELECT EXISTS (
                        SELECT 1 FROM board_members WHERE board_id = $1 AND user_id = $2
                )
        `, boardID, userID).Scan(&exists)
	if err != nil {
		return nil, 0, fmt.Errorf("check user board: %w", err)
	}
	if !exists {
		return nil, 0, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}

	return s.listBoardTasksContext(ctx, boardID, limit, offset)
}

func (s *PostgresStorage) ListTasksForAdminBoardContext(
	ctx context.Context,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	if boardID <= 0 {
		return nil, 0, fmt.Errorf("list board tasks: valid board ID is required")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx, `
                SELECT EXISTS (SELECT 1 FROM boards WHERE id = $1)
        `, boardID).Scan(&exists)
	if err != nil {
		return nil, 0, fmt.Errorf("check board: %w", err)
	}
	if !exists {
		return nil, 0, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}

	return s.listBoardTasksContext(ctx, boardID, limit, offset)
}

// listBoardTasksContext lists a board's tasks in column order; callers
// check first that the board is visible.
func (s *PostgresStorage) listBoardTasksContext(ctx context.Context, boardID int64, limit, offset int) ([]task.Task, int, error) {
	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks WHERE board_id = $1 AND archived_at IS NULL`,
		taskSelect+`
			WHERE t.board_id = $1 AND t.archived_at IS NULL
			ORDER BY t.position ASC, t.id ASC
			LIMIT $2 OFFSET $3
		`,
		[]any{boardID},
		[]any{boardID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]task.Task, int, error) {
	if userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user tasks: valid user ID is required")
	}

	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks AS t WHERE t.archived_at IS NULL AND `+taskVisibleTo("t", "$1"),
		taskSelect+`
			WHERE t.archived_at IS NULL AND `+taskVisibleTo("t", "$1")+`
			ORDER BY t.created_at DESC, t.id DESC
			LIMIT $2 OFFSET $3
		`,
		[]any{userID},
		[]any{userID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListForAdminContext(
	ctx context.Context,
	limit, offset int,
) ([]task.Task, int, error) {
	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks WHERE archived_at IS NULL`,
		taskSelect+`
			WHERE t.archived_at IS NULL
			ORDER BY t.created_at DESC, t.id DESC
			LIMIT $1 OFFSET $2
		`,
		nil,
		[]any{limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) listTasksContext(
	ctx context.Context,
	countQuery, listQuery string,
	countArgs, listArgs []any,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !task.ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("list tasks: invalid pagination")
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("begin task list transaction: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count tasks in PostgreSQL: %w", err)
	}

	rows, err := tx.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list tasks from PostgreSQL: %w", err)
	}
	defer rows.Close()

	items := make([]task.Task, 0)
	for rows.Next() {
		foundTask, err := scanTask(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan task from PostgreSQL: %w", err)
		}
		items = append(items, foundTask)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate tasks from PostgreSQL: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close task list rows: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit task list transaction: %w", err)
	}

	return items, total, nil
}

func (s *PostgresStorage) ListActivityForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if userID == uuid.Nil || taskID <= 0 {
		return nil, 0, fmt.Errorf("list user task activity: invalid user or task ID")
	}

	return s.listActivityContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM tasks t WHERE t.id = $1 AND `+taskVisibleTo("t", "$2")+`)`,
		`SELECT COUNT(*)
		 FROM task_activity a
		 WHERE a.task_id = $1
		   AND EXISTS (
		       SELECT 1 FROM tasks t
		       WHERE t.id = a.task_id AND `+taskVisibleTo("t", "$2")+`
		   )`,
		`SELECT a.id, a.task_id, a.actor_id, a.action, a.details, a.created_at
		 FROM task_activity a
		 WHERE a.task_id = $1
		   AND EXISTS (
		       SELECT 1 FROM tasks t
		       WHERE t.id = a.task_id AND `+taskVisibleTo("t", "$2")+`
		   )
		 ORDER BY a.created_at DESC, a.id DESC
		 LIMIT $3 OFFSET $4`,
		[]any{taskID, userID},
		[]any{taskID, userID},
		[]any{taskID, userID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListActivityForAdminContext(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if taskID <= 0 {
		return nil, 0, fmt.Errorf("list admin task activity: invalid task ID")
	}

	return s.listActivityContext(
		ctx,
		// The history outlives a deleted task, and administrators may audit it.
		`SELECT EXISTS (SELECT 1 FROM tasks WHERE id = $1)
		     OR EXISTS (SELECT 1 FROM task_activity WHERE task_id = $1)`,
		`SELECT COUNT(*) FROM task_activity WHERE task_id = $1`,
		`SELECT id, task_id, actor_id, action, details, created_at
		 FROM task_activity
		 WHERE task_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2 OFFSET $3`,
		[]any{taskID},
		[]any{taskID},
		[]any{taskID, limit, offset},
		limit,
		offset,
	)
}

// listActivityContext lists a task's activity. existsQuery tells whether
// the task exists and the caller may see it; if not, the result is
// task.ErrNotFound, as for the task itself, rather than an empty list.
func (s *PostgresStorage) listActivityContext(
	ctx context.Context,
	existsQuery, countQuery, listQuery string,
	existsArgs, countArgs, listArgs []any,
	limit, offset int,
) ([]task.Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !task.ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("list task activity: invalid pagination")
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("begin task activity list transaction: %w", err)
	}
	defer tx.Rollback()

	var visible bool
	if err := tx.QueryRowContext(ctx, existsQuery, existsArgs...).Scan(&visible); err != nil {
		return nil, 0, fmt.Errorf("check task for activity: %w", err)
	}
	if !visible {
		return nil, 0, fmt.Errorf("list task activity: %w", task.ErrNotFound)
	}

	var total int
	if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count task activity: %w", err)
	}

	rows, err := tx.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list task activity: %w", err)
	}
	defer rows.Close()

	items := make([]task.Activity, 0)
	for rows.Next() {
		var (
			activity task.Activity
			actorID  sql.NullString
			details  []byte
		)

		if err := rows.Scan(
			&activity.ID,
			&activity.TaskID,
			&actorID,
			&activity.Action,
			&details,
			&activity.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan task activity: %w", err)
		}

		if actorID.Valid {
			parsedActorID, err := uuid.Parse(actorID.String)
			if err != nil {
				return nil, 0, fmt.Errorf("parse task activity actor ID: %w", err)
			}
			activity.ActorID = &parsedActorID
		}

		if err := json.Unmarshal(details, &activity.Details); err != nil {
			return nil, 0, fmt.Errorf("decode task activity details: %w", err)
		}

		items = append(items, activity)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate task activity: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close task activity rows: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit task activity list transaction: %w", err)
	}

	return items, total, nil
}

// taskSelect selects the columns scanTask reads: a task (alias t) with its
// status (alias s).
const taskSelect = `
	SELECT t.id, t.user_id, t.board_id, s.id, s.name, s.color,
	       t.name, t.description, t.priority, t.position, t.created_at, t.processed_at,
	       t.assignee_id, a.name, a.email, t.due_date,
	       t.archived_at, t.archived_by, ab.name, ab.email,
	       (SELECT COUNT(*) FROM task_comments AS c WHERE c.task_id = t.id),` + taskLabelsColumn + `
	FROM tasks AS t
	JOIN board_statuses AS s ON s.id = t.status_id
	LEFT JOIN users AS a ON a.id = t.assignee_id
	LEFT JOIN users AS ab ON ab.id = t.archived_by
`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(row rowScanner) (task.Task, error) {
	var (
		foundTask     task.Task
		userID        uuid.NullUUID
		processedAt   sql.NullTime
		assigneeID    uuid.NullUUID
		assigneeName  sql.NullString
		assigneeEmail sql.NullString
		dueDate       sql.NullTime
		archivedAt    sql.NullTime
		archivedByID  uuid.NullUUID
		archivedName  sql.NullString
		archivedEmail sql.NullString
		labels        []byte
	)
	if err := row.Scan(
		&foundTask.ID,
		&userID,
		&foundTask.BoardID,
		&foundTask.Status.ID,
		&foundTask.Status.Name,
		&foundTask.Status.Color,
		&foundTask.Name,
		&foundTask.Description,
		&foundTask.Priority,
		&foundTask.Position,
		&foundTask.CreatedAt,
		&processedAt,
		&assigneeID,
		&assigneeName,
		&assigneeEmail,
		&dueDate,
		&archivedAt,
		&archivedByID,
		&archivedName,
		&archivedEmail,
		&foundTask.CommentCount,
		&labels,
	); err != nil {
		return task.Task{}, err
	}
	if archivedAt.Valid {
		foundTask.ArchivedAt = &archivedAt.Time
		// The archiving user is nil once their account is deleted.
		foundTask.ArchivedBy = scanAssignee(archivedByID, archivedName, archivedEmail)
	}
	var err error
	if foundTask.Labels, err = decodeLabels(labels); err != nil {
		return task.Task{}, err
	}
	if userID.Valid {
		foundTask.UserID = &userID.UUID
	}
	if processedAt.Valid {
		foundTask.ProcessedAt = &processedAt.Time
	}
	foundTask.Assignee = scanAssignee(assigneeID, assigneeName, assigneeEmail)
	foundTask.DueDate = scanDueDate(dueDate)
	return foundTask, nil
}

func (s *PostgresStorage) GetByIDContext(ctx context.Context, id int64) (task.Task, error) {
	return s.getTaskContext(ctx, taskSelect+`WHERE t.id = $1`, id)
}

func (s *PostgresStorage) GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error) {
	if userID == uuid.Nil {
		return task.Task{}, fmt.Errorf("get user task: valid user ID is required")
	}

	return s.getTaskContext(ctx, taskSelect+`WHERE t.id = $1 AND `+taskVisibleTo("t", "$2"), id, userID)
}

func (s *PostgresStorage) GetByIDForAdminContext(ctx context.Context, id int64) (task.Task, error) {
	return s.GetByIDContext(ctx, id)
}

func (s *PostgresStorage) getTaskContext(ctx context.Context, query string, args ...any) (task.Task, error) {
	foundTask, err := scanTask(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return task.Task{}, fmt.Errorf("get task: %w", task.ErrNotFound)
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("get task from PostgreSQL: %w", err)
	}
	return foundTask, nil
}

func (s *PostgresStorage) UpdateForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	edit task.TaskEdit,
) error {
	return s.UpdateForUserActorContext(ctx, userID, userID, id, edit)
}

func (s *PostgresStorage) UpdateForUserActorContext(
	ctx context.Context,
	userID, actorID uuid.UUID,
	id int64,
	edit task.TaskEdit,
) error {
	if userID == uuid.Nil || actorID == uuid.Nil {
		return fmt.Errorf("update user task: valid user and actor IDs are required")
	}
	return s.updateTaskContext(ctx, &userID, &actorID, id, edit)
}

func (s *PostgresStorage) UpdateForAdminContext(
	ctx context.Context,
	id int64,
	edit task.TaskEdit,
) error {
	return s.updateTaskContext(ctx, nil, nil, id, edit)
}

func (s *PostgresStorage) UpdateForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	edit task.TaskEdit,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("update admin task: valid actor ID is required")
	}
	return s.updateTaskContext(ctx, nil, &actorID, id, edit)
}

func (s *PostgresStorage) updateTaskContext(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
	edit task.TaskEdit,
) error {
	return s.withTx(ctx, "task update", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, userID)
		if err != nil {
			return fmt.Errorf("update task %d: %w", id, err)
		}
		if current.Archived {
			return fmt.Errorf("update task %d: %w", id, task.ErrTaskArchived)
		}
		// An empty priority keeps the current one.
		priority := edit.Priority
		if priority == "" {
			priority = current.Priority
		}
		assignee := current.Assignee
		if edit.SetAssignee {
			assignee = nil
			if edit.AssigneeID != nil {
				if assignee, err = resolveAssignee(ctx, tx, current.BoardID, *edit.AssigneeID); err != nil {
					return err
				}
			}
		}
		dueDate := current.DueDate
		if edit.SetDueDate {
			dueDate = edit.DueDate
		}
		oldLabels, err := taskLabels(ctx, tx, id)
		if err != nil {
			return err
		}
		labels := oldLabels
		if edit.SetLabels {
			if labels, err = resolveLabels(ctx, tx, current.BoardID, edit.LabelIDs); err != nil {
				return err
			}
			if err := setTaskLabels(ctx, tx, current.BoardID, id, labels); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET name = $1, description = $2, priority = $3, assignee_id = $4, due_date = $5
			WHERE id = $6
		`, edit.Name, edit.Description, priority, assigneeID(assignee), dueDateValue(dueDate), id); err != nil {
			return fmt.Errorf("update task %d: %w", id, err)
		}

		return recordTaskChange(ctx, tx, id, actorID,
			"task.updated", map[string]any{
				"id":          id,
				"user_id":     current.owner(),
				"board_id":    current.BoardID,
				"name":        edit.Name,
				"description": edit.Description,
				"priority":    priority,
				"assignee_id": assigneeID(assignee),
				"assignee":    assigneePayload(assignee),
				"due_date":    dueDateValue(dueDate),
				"labels":      labels,
			},
			task.ActivityUpdated, map[string]any{
				"name": map[string]any{
					"old": current.Name,
					"new": edit.Name,
				},
				"description": map[string]any{
					"old": current.Description,
					"new": edit.Description,
				},
				"priority": map[string]any{
					"old": current.Priority,
					"new": priority,
				},
				"assignee": map[string]any{
					"old": assigneeLabel(current.Assignee),
					"new": assigneeLabel(assignee),
				},
				"assignee_id": map[string]any{
					"old": assigneeID(current.Assignee),
					"new": assigneeID(assignee),
				},
				"due_date": map[string]any{
					"old": dueDateValue(current.DueDate),
					"new": dueDateValue(dueDate),
				},
				"labels": map[string]any{
					"old": labelNames(oldLabels),
					"new": labelNames(labels),
				},
			},
		)
	})
}

func (s *PostgresStorage) DeleteForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) error {
	return s.DeleteForUserActorContext(ctx, userID, userID, id)
}

func (s *PostgresStorage) DeleteForUserActorContext(
	ctx context.Context,
	userID, actorID uuid.UUID,
	id int64,
) error {
	if userID == uuid.Nil || actorID == uuid.Nil {
		return fmt.Errorf("delete user task: valid user and actor IDs are required")
	}
	return s.deleteTaskContext(ctx, &userID, &actorID, id)
}

func (s *PostgresStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
	return s.deleteTaskContext(ctx, nil, nil, id)
}

func (s *PostgresStorage) DeleteForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("delete admin task: valid actor ID is required")
	}
	return s.deleteTaskContext(ctx, nil, &actorID, id)
}

func (s *PostgresStorage) deleteTaskContext(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
) error {
	return s.withTx(ctx, "task deletion", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, userID)
		if err != nil {
			return fmt.Errorf("delete task %d: %w", id, err)
		}

		owner := current.owner()
		if err := recordTaskChange(ctx, tx, id, actorID,
			"task.deleted", map[string]any{
				"id":       id,
				"user_id":  owner,
				"board_id": current.BoardID,
			},
			task.ActivityDeleted, map[string]any{
				"name":        current.Name,
				"description": current.Description,
				"status":      current.StatusName,
				"status_id":   current.StatusID,
				"user_id":     owner,
			},
		); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete task %d: %w", id, err)
		}
		return nil
	})
}

// MarkTaskProcessedContext records that the background worker handled the
// task. It is idempotent and leaves the task's status alone.
func (s *PostgresStorage) MarkTaskProcessedContext(ctx context.Context, id int64) error {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		WITH marked AS (
			UPDATE tasks SET processed_at = NOW()
			WHERE id = $1 AND processed_at IS NULL
			RETURNING id
		)
		SELECT EXISTS (SELECT 1 FROM marked) OR EXISTS (SELECT 1 FROM tasks WHERE id = $1)
	`, id).Scan(&exists)
	if err != nil {
		return fmt.Errorf("mark task %d processed: %w", id, err)
	}
	if !exists {
		return fmt.Errorf("mark task %d processed: %w", id, task.ErrNotFound)
	}
	return nil
}

func insertTaskActivity(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	actorID *uuid.UUID,
	action string,
	details map[string]any,
) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal task activity details: %w", err)
	}

	var actor any
	if actorID != nil {
		actor = *actorID
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO task_activity (task_id, actor_id, action, details)
		VALUES ($1, $2, $3, $4)
	`, taskID, actor, action, string(payload))
	if err != nil {
		return fmt.Errorf("insert task activity: %w", err)
	}

	return nil
}

// withTx runs fn inside a transaction. It rolls back when fn returns an
// error and commits otherwise; operation names the work in error messages.
func (s *PostgresStorage) withTx(
	ctx context.Context,
	operation string,
	fn func(tx *sql.Tx) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s transaction: %w", operation, err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit %s transaction: %w", operation, err)
	}
	return nil
}

// lockedTask is the current state of a task row locked with FOR UPDATE.
type lockedTask struct {
	StatusID    int64
	StatusName  string
	Name        string
	Description string
	Priority    string
	Assignee    *task.Assignee
	DueDate     *time.Time
	OwnerID     uuid.NullUUID
	BoardID     int64
	Position    int64
	// Archived is true while the task is in the board's archive. Callers
	// that change the task refuse an archived one with task.ErrTaskArchived,
	// after their own access checks.
	Archived bool
}

// owner returns the owner ID for event payloads: a string, or nil for a
// task without an owner.
func (t lockedTask) owner() any {
	if t.OwnerID.Valid {
		return t.OwnerID.UUID.String()
	}
	return nil
}

// lockTaskForUpdate locks the task row until the transaction ends. When
// userID is set, the user must be allowed to change the task: a task the
// user cannot see is reported as task.ErrNotFound, so callers cannot tell
// foreign tasks from missing ones, and a viewer gets task.ErrForbidden.
// It does not refuse archived tasks: callers check lockedTask.Archived
// after their access checks, so a user who may not see the task still
// gets task.ErrNotFound rather than task.ErrTaskArchived.
func lockTaskForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	id int64,
	userID *uuid.UUID,
) (lockedTask, error) {
	var (
		current       lockedTask
		assigneeID    uuid.NullUUID
		assigneeName  sql.NullString
		assigneeEmail sql.NullString
		dueDate       sql.NullTime
	)
	err := tx.QueryRowContext(ctx, `
		SELECT t.status_id, s.name, t.user_id, t.name, t.description, t.priority, t.board_id, t.position,
		       t.assignee_id, a.name, a.email, t.due_date, t.archived_at IS NOT NULL
		FROM tasks AS t
		JOIN board_statuses AS s ON s.id = t.status_id
		LEFT JOIN users AS a ON a.id = t.assignee_id
		WHERE t.id = $1
		FOR UPDATE OF t
	`, id).Scan(
		&current.StatusID,
		&current.StatusName,
		&current.OwnerID,
		&current.Name,
		&current.Description,
		&current.Priority,
		&current.BoardID,
		&current.Position,
		&assigneeID,
		&assigneeName,
		&assigneeEmail,
		&dueDate,
		&current.Archived,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedTask{}, task.ErrNotFound
	}
	if err != nil {
		return lockedTask{}, fmt.Errorf("lock task: %w", err)
	}
	current.Assignee = scanAssignee(assigneeID, assigneeName, assigneeEmail)
	current.DueDate = scanDueDate(dueDate)

	if userID == nil {
		return current, nil
	}

	// The board's owner and editors may change its tasks.
	role, err := boardRole(ctx, tx, current.BoardID, *userID)
	if err != nil {
		return lockedTask{}, err
	}
	if role == "" {
		return lockedTask{}, task.ErrNotFound
	}
	if !task.CanEditBoard(role) {
		return lockedTask{}, task.ErrForbidden
	}
	return current, nil
}

// recordTaskChange writes the outbox event and the activity entry that
// every task change produces, in the caller's transaction.
func recordTaskChange(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	actorID *uuid.UUID,
	eventType string,
	eventPayload map[string]any,
	action string,
	activityDetails map[string]any,
) error {
	if err := insertOutboxEvent(ctx, tx, "task", taskID, eventType, eventPayload); err != nil {
		return err
	}
	if err := insertTaskActivity(ctx, tx, taskID, actorID, action, activityDetails); err != nil {
		return fmt.Errorf("save %s activity: %w", action, err)
	}
	return nil
}

func insertOutboxEvent(
	ctx context.Context,
	tx *sql.Tx,
	aggregateType string,
	aggregateID int64,
	eventType string,
	payload map[string]any,
) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s event: %w", eventType, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ($1, $2, $3, $4)
	`, aggregateType, aggregateID, eventType, string(encoded)); err != nil {
		return fmt.Errorf("save %s event in outbox: %w", eventType, err)
	}
	return nil
}

func (s *PostgresStorage) ReorderTasksForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID, statusID int64,
	taskIDs []int64,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("reorder user board tasks: invalid user ID")
	}
	return s.reorderBoardTasks(ctx, &userID, boardID, statusID, taskIDs)
}

func (s *PostgresStorage) ReorderTasksForAdminContext(
	ctx context.Context,
	boardID, statusID int64,
	taskIDs []int64,
) error {
	return s.reorderBoardTasks(ctx, nil, boardID, statusID, taskIDs)
}

func (s *PostgresStorage) reorderBoardTasks(
	ctx context.Context,
	userID *uuid.UUID,
	boardID, statusID int64,
	taskIDs []int64,
) error {
	return s.withTx(ctx, "task reorder", func(tx *sql.Tx) error {
		if err := lockBoardForUpdate(ctx, tx, boardID, userID); err != nil {
			return err
		}
		if _, err := boardStatusName(ctx, tx, boardID, statusID); err != nil {
			return err
		}

		columnIDs, err := lockColumnTaskIDs(ctx, tx, statusID)
		if err != nil {
			return err
		}

		if !sameTaskIDSet(columnIDs, taskIDs) {
			return fmt.Errorf("reorder board tasks: task list does not match column contents: %w", task.ErrInvalidMove)
		}

		return setColumnOrder(ctx, tx, statusID, taskIDs)
	})
}

func (s *PostgresStorage) MoveTaskForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	move task.TaskMove,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("move user task: valid user ID is required")
	}
	return s.moveTask(ctx, &userID, &userID, move)
}

func (s *PostgresStorage) MoveTaskForAdminContext(
	ctx context.Context,
	actorID uuid.UUID,
	move task.TaskMove,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("move admin task: valid actor ID is required")
	}
	return s.moveTask(ctx, nil, &actorID, move)
}

// moveTask changes the task's status and the order of its destination
// column (closing the gap in the source column) in one transaction,
// together with the task.moved outbox event and the activity entry. The board row lock serializes moves on a board, and a
// destination order built from a stale view of the column (a task added or
// removed, or the other tasks in a different order) fails with
// task.ErrOrderConflict without changing anything. The moved task's own
// position is last-writer-wins.
func (s *PostgresStorage) moveTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	move task.TaskMove,
) error {
	return s.withTx(ctx, "task move", func(tx *sql.Tx) error {
		if err := lockBoardForUpdate(ctx, tx, move.BoardID, userID); err != nil {
			return err
		}

		current, err := lockTaskForUpdate(ctx, tx, move.TaskID, userID)
		if err != nil {
			return fmt.Errorf("move task %d: %w", move.TaskID, err)
		}
		if current.BoardID != move.BoardID {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrNotFound)
		}
		if current.Archived {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrTaskArchived)
		}

		// Any status of the board is a valid destination.
		newStatusName, err := boardStatusName(ctx, tx, move.BoardID, move.StatusID)
		if err != nil {
			return fmt.Errorf("move task %d: %w", move.TaskID, err)
		}

		columnIDs, err := lockColumnTaskIDs(ctx, tx, move.StatusID)
		if err != nil {
			return err
		}

		statusChanged := current.StatusID != move.StatusID
		expectedIDs := columnIDs
		if statusChanged {
			expectedIDs = append(slices.Clone(columnIDs), move.TaskID)
		}
		if !sameTaskIDSet(expectedIDs, move.TaskIDs) {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrOrderConflict)
		}
		// Apart from the moved task, the client must keep the column's
		// current order; otherwise it was built before a teammate's reorder.
		if !sameRelativeOrder(columnIDs, move.TaskIDs, move.TaskID) {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrOrderConflict)
		}

		if !statusChanged && slices.Equal(columnIDs, move.TaskIDs) {
			return nil
		}

		if statusChanged {
			if _, err := tx.ExecContext(ctx, `
				UPDATE tasks
				SET status_id = $1
				WHERE id = $2
			`, move.StatusID, move.TaskID); err != nil {
				return fmt.Errorf("update task %d status: %w", move.TaskID, err)
			}

			// Close the gap the task left in its source column.
			sourceIDs, err := lockColumnTaskIDs(ctx, tx, current.StatusID)
			if err != nil {
				return err
			}
			if err := setColumnOrder(ctx, tx, current.StatusID, sourceIDs); err != nil {
				return err
			}
		}

		if err := setColumnOrder(ctx, tx, move.StatusID, move.TaskIDs); err != nil {
			return err
		}

		newPosition := int64(slices.Index(move.TaskIDs, move.TaskID))

		return recordTaskChange(ctx, tx, move.TaskID, actorID,
			"task.moved", map[string]any{
				"id":            move.TaskID,
				"user_id":       current.owner(),
				"board_id":      move.BoardID,
				"old_status_id": current.StatusID,
				"new_status_id": move.StatusID,
				"old_position":  current.Position,
				"new_position":  newPosition,
				"task_ids":      move.TaskIDs,
			},
			task.ActivityMoved, map[string]any{
				"old_status":    current.StatusName,
				"new_status":    newStatusName,
				"old_status_id": current.StatusID,
				"new_status_id": move.StatusID,
				"old_position":  current.Position,
				"new_position":  newPosition,
			},
		)
	})
}

// boardStatusName returns the name of a status of the board, or
// task.ErrStatusNotFound when the status belongs to another board.
func boardStatusName(ctx context.Context, tx *sql.Tx, boardID, statusID int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `
		SELECT name FROM board_statuses WHERE id = $1 AND board_id = $2
	`, statusID, boardID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("status %d: %w", statusID, task.ErrStatusNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("get status %d of board %d: %w", statusID, boardID, err)
	}
	return name, nil
}

// lockBoardForUpdate locks the board row until the transaction ends. When
// userID is set, the user must be allowed to change the board's tasks: a
// board the user is not a member of is reported as task.ErrBoardNotFound,
// and a viewer gets task.ErrForbidden.
func lockBoardForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	userID *uuid.UUID,
) error {
	var (
		lockedID int64
		role     string
	)
	var err error
	if userID == nil {
		err = tx.QueryRowContext(ctx, `
			SELECT id, '' FROM boards WHERE id = $1 FOR UPDATE
		`, boardID).Scan(&lockedID, &role)
	} else {
		err = tx.QueryRowContext(ctx, `
			SELECT b.id, COALESCE(m.role, '')
			FROM boards AS b
			LEFT JOIN board_members AS m ON m.board_id = b.id AND m.user_id = $2
			WHERE b.id = $1
			FOR UPDATE OF b
		`, boardID, *userID).Scan(&lockedID, &role)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock board %d: %w", boardID, err)
	}

	if userID != nil {
		if role == "" {
			return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
		}
		if !task.CanEditBoard(role) {
			return fmt.Errorf("board %d: %w", boardID, task.ErrForbidden)
		}
	}
	return nil
}

// insertBoardOwner records the board's creator as its owner member. It is
// a no-op when the membership already exists.
func insertBoardOwner(ctx context.Context, tx *sql.Tx, boardID int64, userID uuid.UUID) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO board_members (board_id, user_id, role)
		VALUES ($1, $2, 'owner')
		ON CONFLICT (board_id, user_id) DO NOTHING
	`, boardID, userID); err != nil {
		return fmt.Errorf("add board %d owner: %w", boardID, err)
	}
	return nil
}

type rowQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// boardRole returns the user's role on the board, or "" when the user is
// not a member.
func boardRole(ctx context.Context, q rowQueryer, boardID int64, userID uuid.UUID) (string, error) {
	var role string
	err := q.QueryRowContext(ctx, `
		SELECT role FROM board_members WHERE board_id = $1 AND user_id = $2
	`, boardID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get role on board %d: %w", boardID, err)
	}
	return role, nil
}

// taskVisibleTo returns an SQL condition that holds for the tasks of table
// alias that the user in parameter param may read: the tasks on boards the
// user is a member of.
func taskVisibleTo(alias, param string) string {
	return fmt.Sprintf(`EXISTS (
		SELECT 1 FROM board_members AS visible
		WHERE visible.board_id = %[1]s.board_id AND visible.user_id = %[2]s
	)`, alias, param)
}

// lockColumnTaskIDs locks the active tasks of one status column and returns
// their IDs in display order. A column holds the tasks of all the board's
// members; archived tasks keep their status but are not in the column.
func lockColumnTaskIDs(ctx context.Context, tx *sql.Tx, statusID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id
		FROM tasks
		WHERE status_id = $1 AND archived_at IS NULL
		ORDER BY position ASC, id ASC
		FOR UPDATE
	`, statusID)
	if err != nil {
		return nil, fmt.Errorf("lock tasks of status %d: %w", statusID, err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan task ID of status %d: %w", statusID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks of status %d: %w", statusID, err)
	}
	return ids, nil
}

// setColumnOrder sets the positions of a column's active tasks to their
// indexes in taskIDs, in a single statement. Archived tasks are never
// renumbered.
func setColumnOrder(ctx context.Context, tx *sql.Tx, statusID int64, taskIDs []int64) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks AS t
		SET position = ordered.ordinality - 1
		FROM unnest($1::bigint[]) WITH ORDINALITY AS ordered(id, ordinality)
		WHERE t.id = ordered.id AND t.status_id = $2 AND t.archived_at IS NULL
	`, taskIDs, statusID); err != nil {
		return fmt.Errorf("update positions of status %d: %w", statusID, err)
	}
	return nil
}

// sameTaskIDSet reports whether got holds exactly the IDs in want, each
// once, in any order.
func sameTaskIDSet(want, got []int64) bool {
	if len(want) != len(got) {
		return false
	}

	remaining := make(map[int64]struct{}, len(want))
	for _, id := range want {
		remaining[id] = struct{}{}
	}
	for _, id := range got {
		if _, ok := remaining[id]; !ok {
			return false
		}
		delete(remaining, id)
	}
	return len(remaining) == 0
}

// sameRelativeOrder reports whether current and got list the same IDs in
// the same order once moved is removed from both.
func sameRelativeOrder(current, got []int64, moved int64) bool {
	isMoved := func(id int64) bool { return id == moved }
	return slices.Equal(
		slices.DeleteFunc(slices.Clone(current), isMoved),
		slices.DeleteFunc(slices.Clone(got), isMoved),
	)
}

var (
	_ task.TaskOrderingStorage = (*PostgresStorage)(nil)
	_ task.TaskMoveStorage     = (*PostgresStorage)(nil)
)
