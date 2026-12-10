package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.ProjectStorage = (*PostgresStorage)(nil)

// The queries below take the actor's ID as $1 and whether the actor is an
// administrator as $2.

// boardVisible holds for a board (alias b) the actor can see.
const boardVisible = `($2 OR EXISTS (
	SELECT 1 FROM board_members AS vm WHERE vm.board_id = b.id AND vm.user_id = $1
))`

// projectVisible holds for a project (alias p) the actor can see: its own,
// one with a board the actor is a member of, or any for an administrator.
const projectVisible = `($2 OR p.owner_id = $1 OR EXISTS (
	SELECT 1 FROM boards AS b
	JOIN board_members AS vm ON vm.board_id = b.id AND vm.user_id = $1
	WHERE b.project_id = p.id
))`

const projectSelect = `
	SELECT p.id, p.owner_id, p.name, p.description,
	       (SELECT COUNT(*) FROM boards AS b WHERE b.project_id = p.id AND ` + boardVisible + `),
	       (SELECT COUNT(*) FROM tasks AS t JOIN boards AS b ON b.id = t.board_id
	        WHERE b.project_id = p.id AND ` + boardVisible + `),
	       p.created_at, p.updated_at
	FROM projects AS p
`

func scanProject(row rowScanner) (task.Project, error) {
	var project task.Project
	err := row.Scan(&project.ID, &project.OwnerID, &project.Name, &project.Description,
		&project.BoardCount, &project.TaskCount, &project.CreatedAt, &project.UpdatedAt)
	return project, err
}

// getProject returns a project the actor can see.
func getProject(ctx context.Context, q rowQueryer, actor task.Actor, projectID int64) (task.Project, error) {
	project, err := scanProject(q.QueryRowContext(ctx, projectSelect+`
		WHERE p.id = $3 AND `+projectVisible, actor.ID, actor.Admin, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return task.Project{}, fmt.Errorf("project %d: %w", projectID, task.ErrProjectNotFound)
	}
	if err != nil {
		return task.Project{}, fmt.Errorf("read project %d: %w", projectID, err)
	}
	return project, nil
}

// lockProjectAsOwner locks a project for a change by its owner or an
// administrator. Others who can see it get ErrForbidden.
func lockProjectAsOwner(ctx context.Context, tx *sql.Tx, actor task.Actor, projectID int64) error {
	var ownerID uuid.UUID
	err := tx.QueryRowContext(ctx, `SELECT owner_id FROM projects WHERE id = $1 FOR UPDATE`, projectID).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("project %d: %w", projectID, task.ErrProjectNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock project %d: %w", projectID, err)
	}
	if actor.Admin || ownerID == actor.ID {
		return nil
	}
	if _, err := getProject(ctx, tx, actor, projectID); err != nil {
		return err
	}
	return fmt.Errorf("change project %d: %w", projectID, task.ErrForbidden)
}

func projectWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_projects_owner_name" {
		return task.ErrProjectExists
	}
	return fmt.Errorf("save project: %w", err)
}

func (s *PostgresStorage) ListProjectsContext(ctx context.Context, actor task.Actor) ([]task.Project, error) {
	rows, err := s.db.QueryContext(ctx, projectSelect+`
		WHERE `+projectVisible+`
		ORDER BY lower(p.name), p.id
	`, actor.ID, actor.Admin)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	projects := []task.Project{}
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate projects: %w", err)
	}
	return projects, nil
}

func (s *PostgresStorage) GetProjectContext(ctx context.Context, actor task.Actor, projectID int64) (task.Project, []task.Board, error) {
	project, err := getProject(ctx, s.db, actor, projectID)
	if err != nil {
		return task.Project{}, nil, err
	}
	boards, err := s.listBoardsContext(ctx, `
		SELECT b.id, b.user_id, b.name, b.is_default AND ($2 OR b.user_id = $1), COALESCE(m.role, ''),
		       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id), pr.id, pr.name,
		       b.created_at, b.updated_at
		FROM boards b
		JOIN projects pr ON pr.id = b.project_id
		LEFT JOIN board_members m ON m.board_id = b.id AND m.user_id = $1
		WHERE b.project_id = $3 AND ($2 OR m.user_id IS NOT NULL)
		ORDER BY lower(b.name), b.id
	`, actor.ID, actor.Admin, projectID)
	if err != nil {
		return task.Project{}, nil, err
	}
	return project, boards, nil
}

func (s *PostgresStorage) CreateProjectContext(ctx context.Context, actor task.Actor, draft task.ProjectDraft) (task.Project, error) {
	if draft.Name == nil || draft.Description == nil {
		return task.Project{}, fmt.Errorf("create project: %w", task.ErrInvalidProject)
	}
	var id int64
	if err := s.db.QueryRowContext(ctx, `
		INSERT INTO projects (owner_id, name, description) VALUES ($1, $2, $3) RETURNING id
	`, actor.ID, *draft.Name, *draft.Description).Scan(&id); err != nil {
		return task.Project{}, projectWriteError(err)
	}
	return getProject(ctx, s.db, actor, id)
}

func (s *PostgresStorage) UpdateProjectContext(
	ctx context.Context,
	actor task.Actor,
	projectID int64,
	draft task.ProjectDraft,
) (task.Project, error) {
	var project task.Project
	err := s.withTx(ctx, "project update", func(tx *sql.Tx) error {
		if err := lockProjectAsOwner(ctx, tx, actor, projectID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE projects
			SET name = COALESCE($2, name), description = COALESCE($3, description), updated_at = NOW()
			WHERE id = $1
		`, projectID, draft.Name, draft.Description); err != nil {
			return projectWriteError(err)
		}
		var err error
		project, err = getProject(ctx, tx, actor, projectID)
		return err
	})
	if err != nil {
		return task.Project{}, err
	}
	return project, nil
}

// DeleteProjectContext deletes a project; its boards leave it.
func (s *PostgresStorage) DeleteProjectContext(ctx context.Context, actor task.Actor, projectID int64) error {
	return s.withTx(ctx, "project deletion", func(tx *sql.Tx) error {
		if err := lockProjectAsOwner(ctx, tx, actor, projectID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = $1`, projectID); err != nil {
			return fmt.Errorf("delete project %d: %w", projectID, err)
		}
		return nil
	})
}

func (s *PostgresStorage) SetBoardProjectContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	projectID *int64,
) (task.Board, error) {
	var board task.Board
	err := s.withTx(ctx, "board project change", func(tx *sql.Tx) error {
		var (
			boardOwner uuid.UUID
			role       string
		)
		err := tx.QueryRowContext(ctx, `
			SELECT b.user_id, COALESCE(m.role, '')
			FROM boards AS b
			LEFT JOIN board_members AS m ON m.board_id = b.id AND m.user_id = $2
			WHERE b.id = $1
			FOR NO KEY UPDATE OF b
		`, boardID, actor.ID).Scan(&boardOwner, &role)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && role == "" && !actor.Admin) {
			return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
		}
		if err != nil {
			return fmt.Errorf("lock board %d: %w", boardID, err)
		}
		if !actor.Admin && role != task.BoardRoleOwner {
			return fmt.Errorf("move board %d: %w", boardID, task.ErrForbidden)
		}

		if projectID != nil {
			project, err := getProject(ctx, tx, actor, *projectID)
			if err != nil {
				return err
			}
			if project.OwnerID != boardOwner {
				return fmt.Errorf("a board can only join a project of the board's owner: %w", task.ErrInvalidProject)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE boards SET project_id = $2, updated_at = NOW() WHERE id = $1
		`, boardID, projectID); err != nil {
			return fmt.Errorf("move board %d: %w", boardID, err)
		}

		board, err = scanBoard(tx.QueryRowContext(ctx, `
			SELECT b.id, b.user_id, b.name, b.is_default AND ($2 OR b.user_id = $1), COALESCE(m.role, ''),
			       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id), pr.id, pr.name,
			       b.created_at, b.updated_at
			FROM boards b
			LEFT JOIN projects pr ON pr.id = b.project_id
			LEFT JOIN board_members m ON m.board_id = b.id AND m.user_id = $1
			WHERE b.id = $3
		`, actor.ID, actor.Admin, boardID))
		if err != nil {
			return fmt.Errorf("read board %d: %w", boardID, err)
		}
		return nil
	})
	if err != nil {
		return task.Board{}, err
	}
	return board, nil
}

// projectTasks selects the visible tasks of project $3 with their board and
// whether they are done: in their board's last column.
const projectTasks = `
	WITH visible_boards AS (
		SELECT b.id, b.name FROM boards AS b
		WHERE b.project_id = $3 AND ` + boardVisible + `
	), last_status AS (
		SELECT DISTINCT ON (s.board_id) s.board_id, s.id
		FROM board_statuses AS s
		JOIN visible_boards AS vb ON vb.id = s.board_id
		ORDER BY s.board_id, s.position DESC, s.id DESC
	), project_tasks AS (
		SELECT t.id, t.board_id, t.priority, t.assignee_id, t.due_date, t.created_at,
		       t.status_id = ls.id AS done
		FROM tasks AS t
		JOIN visible_boards AS vb ON vb.id = t.board_id
		JOIN last_status AS ls ON ls.board_id = t.board_id
	)
`

// ProjectAnalyticsContext summarizes a project's tasks. Dates use the
// database's current date. It reads one snapshot of the data.
func (s *PostgresStorage) ProjectAnalyticsContext(ctx context.Context, actor task.Actor, projectID int64) (task.ProjectAnalytics, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("begin project analytics: %w", err)
	}
	defer tx.Rollback()

	if _, err := getProject(ctx, tx, actor, projectID); err != nil {
		return task.ProjectAnalytics{}, err
	}
	args := []any{actor.ID, actor.Admin, projectID}
	analytics := task.ProjectAnalytics{
		ByPriority:    map[string]int{},
		ByBoard:       []task.BoardAnalytics{},
		ByAssignee:    []task.AssigneeAnalytics{},
		CreatedByWeek: []task.WeekCount{},
	}

	if err := tx.QueryRowContext(ctx, projectTasks+`
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE done),
		       COUNT(*) FILTER (WHERE NOT done AND due_date < CURRENT_DATE),
		       COUNT(*) FILTER (WHERE NOT done AND due_date BETWEEN CURRENT_DATE AND CURRENT_DATE + 7),
		       COUNT(*) FILTER (WHERE NOT done AND assignee_id IS NULL)
		FROM project_tasks
	`, args...).Scan(&analytics.TaskCount, &analytics.DoneCount, &analytics.OverdueCount,
		&analytics.DueSoonCount, &analytics.UnassignedCount); err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("count project tasks: %w", err)
	}

	err = eachRow(ctx, tx, projectTasks+`
		SELECT priority, COUNT(*) FROM project_tasks WHERE NOT done GROUP BY priority
	`, args, func(rows *sql.Rows) error {
		var (
			priority string
			count    int
		)
		if err := rows.Scan(&priority, &count); err != nil {
			return err
		}
		analytics.ByPriority[priority] = count
		return nil
	})
	if err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("count tasks by priority: %w", err)
	}

	err = eachRow(ctx, tx, projectTasks+`
		SELECT vb.id, vb.name, COUNT(pt.id),
		       COUNT(pt.id) FILTER (WHERE pt.done),
		       COUNT(pt.id) FILTER (WHERE NOT pt.done AND pt.due_date < CURRENT_DATE)
		FROM visible_boards AS vb
		LEFT JOIN project_tasks AS pt ON pt.board_id = vb.id
		GROUP BY vb.id, vb.name
		ORDER BY lower(vb.name), vb.id
	`, args, func(rows *sql.Rows) error {
		var item task.BoardAnalytics
		if err := rows.Scan(&item.BoardID, &item.Name, &item.TaskCount, &item.DoneCount, &item.OverdueCount); err != nil {
			return err
		}
		analytics.ByBoard = append(analytics.ByBoard, item)
		return nil
	})
	if err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("count tasks by board: %w", err)
	}

	err = eachRow(ctx, tx, projectTasks+`
		SELECT u.id, u.name, u.email, COUNT(*)
		FROM project_tasks AS pt
		JOIN users AS u ON u.id = pt.assignee_id
		WHERE NOT pt.done
		GROUP BY u.id, u.name, u.email
		ORDER BY COUNT(*) DESC, lower(u.name), u.id
		LIMIT 10
	`, args, func(rows *sql.Rows) error {
		var item task.AssigneeAnalytics
		if err := rows.Scan(&item.Assignee.ID, &item.Assignee.Name, &item.Assignee.Email, &item.OpenCount); err != nil {
			return err
		}
		analytics.ByAssignee = append(analytics.ByAssignee, item)
		return nil
	})
	if err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("count tasks by assignee: %w", err)
	}

	// Tasks created in each of the last eight weeks, this one included.
	err = eachRow(ctx, tx, projectTasks+`
		SELECT week::date, COUNT(pt.id)
		FROM generate_series(date_trunc('week', CURRENT_DATE) - INTERVAL '7 weeks',
		                     date_trunc('week', CURRENT_DATE), INTERVAL '1 week') AS week
		LEFT JOIN project_tasks AS pt
		       ON pt.created_at >= week AND pt.created_at < week + INTERVAL '1 week'
		GROUP BY week
		ORDER BY week
	`, args, func(rows *sql.Rows) error {
		var item task.WeekCount
		if err := rows.Scan(&item.WeekStart, &item.Count); err != nil {
			return err
		}
		item.WeekStart = time.Date(item.WeekStart.Year(), item.WeekStart.Month(), item.WeekStart.Day(), 0, 0, 0, 0, time.UTC)
		analytics.CreatedByWeek = append(analytics.CreatedByWeek, item)
		return nil
	})
	if err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("count tasks by week: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return task.ProjectAnalytics{}, fmt.Errorf("finish project analytics: %w", err)
	}
	return analytics, nil
}

// eachRow runs a query and calls scan for each row.
func eachRow(ctx context.Context, tx *sql.Tx, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
