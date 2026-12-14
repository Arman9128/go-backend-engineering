package httpapi_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"testing"
)

// The concurrency tests send conflicting requests at the same time from
// several users and check that every request either succeeds or is refused
// cleanly, and that the board ends up consistent: each task in exactly one
// column, at a position no other task of the column has.

const concurrentClients = 8

// boardColumns returns the task IDs of each status of the board, in display
// order.
func (e *authzEnv) boardColumns(role string, boardID int64) (map[int64][]int64, error) {
	status, data, err := e.try(role, http.MethodGet, fmt.Sprintf("/boards/%d/tasks?limit=100", boardID), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list board tasks: status %d: %s", status, data)
	}
	var page apiTaskList
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, err
	}
	columns := map[int64][]int64{}
	for _, item := range page.Items {
		columns[item.StatusID] = append(columns[item.StatusID], item.ID)
	}
	return columns, nil
}

// checkBoardConsistent fails the test if an active task of the board shares
// its position with another active task of the same column. Archived tasks
// are not in any column: their positions do not count.
func (e *authzEnv) checkBoardConsistent(boardID int64) {
	e.t.Helper()
	rows, err := e.db.Query(`
		SELECT status_id, position, COUNT(*)
		FROM tasks
		WHERE board_id = $1 AND archived_at IS NULL
		GROUP BY status_id, position
		HAVING COUNT(*) > 1
	`, boardID)
	if err != nil {
		e.t.Fatalf("check positions: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var statusID, position, count int64
		if err := rows.Scan(&statusID, &position, &count); err != nil {
			e.t.Fatalf("scan positions: %v", err)
		}
		e.t.Errorf("%d tasks share position %d in status %d", count, position, statusID)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("check positions: %v", err)
	}
}

// parallel runs fn once per client at the same moment and collects the
// errors the clients report.
func parallel(t *testing.T, clients int, fn func(client int) error) {
	t.Helper()
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		errs  = make(chan error, clients)
	)
	for client := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := fn(client); err != nil {
				errs <- fmt.Errorf("client %d: %w", client, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// clientRole spreads the clients over the two users who may edit the board.
func clientRole(client int) string {
	if client%2 == 0 {
		return roleOwner
	}
	return roleEditor
}

func TestConcurrentTaskCreationThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	created := make([]int64, concurrentClients*2)
	parallel(t, len(created), func(client int) error {
		status, data, err := env.try(clientRole(client), http.MethodPost, "/tasks", map[string]any{
			"board_id": f.BoardID, "name": fmt.Sprintf("Parallel %d", client),
		})
		if err != nil {
			return err
		}
		if status != http.StatusCreated {
			return fmt.Errorf("create: status %d: %s", status, data)
		}
		var task apiTask
		if err := json.Unmarshal(data, &task); err != nil {
			return err
		}
		created[client] = task.ID
		return nil
	})

	columns, err := env.boardColumns(roleOwner, f.BoardID)
	if err != nil {
		t.Fatal(err)
	}
	got := columns[f.InitialStatus]
	if len(got) != len(created)+1 {
		t.Errorf("initial column has %d tasks, want %d", len(got), len(created)+1)
	}
	for _, id := range created {
		if !slices.Contains(got, id) {
			t.Errorf("task %d is missing from the initial column", id)
		}
	}
	env.checkBoardConsistent(f.BoardID)
}

func TestConcurrentTaskMovesThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	tasks := []int64{f.TaskID}
	for i := 1; i < concurrentClients; i++ {
		tasks = append(tasks, env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": fmt.Sprintf("Task %d", i)}).ID)
	}

	// Every client appends its own task to the same column, from the board
	// as it last saw it. A client whose view went stale is refused with
	// 409 and, like the browser, reloads the board and tries again.
	var conflicts sync.Map
	parallel(t, concurrentClients, func(client int) error {
		role, taskID := clientRole(client), tasks[client]
		for attempt := range 100 {
			columns, err := env.boardColumns(role, f.BoardID)
			if err != nil {
				return err
			}
			destination := append(slices.Clone(columns[f.OtherStatus]), taskID)
			status, data, err := env.try(role, http.MethodPatch, fmt.Sprintf("/boards/%d/tasks/%d/move", f.BoardID, taskID), map[string]any{
				"status_id": f.OtherStatus, "task_ids": destination,
			})
			if err != nil {
				return err
			}
			switch status {
			case http.StatusOK:
				return nil
			case http.StatusConflict:
				conflicts.Store(client, attempt+1)
			default:
				return fmt.Errorf("move: status %d: %s", status, data)
			}
		}
		return fmt.Errorf("task %d was not moved after 100 attempts", taskID)
	})

	columns, err := env.boardColumns(roleOwner, f.BoardID)
	if err != nil {
		t.Fatal(err)
	}
	moved := columns[f.OtherStatus]
	if len(columns[f.InitialStatus]) != 0 || len(moved) != len(tasks) {
		t.Errorf("columns after the moves = %v, want all %d tasks in status %d", columns, len(tasks), f.OtherStatus)
	}
	for _, id := range tasks {
		if !slices.Contains(moved, id) {
			t.Errorf("task %d is not in the destination column %v", id, moved)
		}
	}
	env.checkBoardConsistent(f.BoardID)

	refused := 0
	conflicts.Range(func(_, _ any) bool { refused++; return true })
	t.Logf("%d of %d clients had to reload the board at least once", refused, concurrentClients)
}

func TestConcurrentReordersApplyWhole(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	column := []int64{f.TaskID}
	for i := 1; i < 6; i++ {
		column = append(column, env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": fmt.Sprintf("Task %d", i)}).ID)
	}

	// Each client sends its own complete order of the same column. Whatever
	// order wins, it must be one of the orders sent, never a mix of two.
	orders := make([][]int64, concurrentClients)
	for client := range orders {
		orders[client] = slices.Clone(column)
		rand.Shuffle(len(column), func(i, j int) {
			orders[client][i], orders[client][j] = orders[client][j], orders[client][i]
		})
	}
	parallel(t, concurrentClients, func(client int) error {
		status, data, err := env.try(clientRole(client), http.MethodPatch, fmt.Sprintf("/boards/%d/tasks/order", f.BoardID), map[string]any{
			"status_id": f.InitialStatus, "task_ids": orders[client],
		})
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return fmt.Errorf("reorder: status %d: %s", status, data)
		}
		return nil
	})

	columns, err := env.boardColumns(roleOwner, f.BoardID)
	if err != nil {
		t.Fatal(err)
	}
	final := columns[f.InitialStatus]
	if !slices.ContainsFunc(orders, func(order []int64) bool { return slices.Equal(order, final) }) {
		t.Errorf("final order %v is none of the orders sent: %v", final, orders)
	}
	env.checkBoardConsistent(f.BoardID)
}

// TestConcurrentArchivesAndMovesThroughAPI archives tasks of a column while
// other clients move tasks into it from their view of the board. Every
// request succeeds or gets 409, and the column stays consistent.
func TestConcurrentArchivesAndMovesThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	// Half of the clients archive a task of the destination column, the
	// other half move a task into it.
	var archived, moving []int64
	for i := range concurrentClients / 2 {
		archived = append(archived, env.createTask(roleEditor, map[string]any{
			"board_id": f.BoardID, "status_id": f.OtherStatus, "name": fmt.Sprintf("Archive %d", i),
		}).ID)
		moving = append(moving, env.createTask(roleEditor, map[string]any{
			"board_id": f.BoardID, "name": fmt.Sprintf("Move %d", i),
		}).ID)
	}

	codes := make([]int, concurrentClients)
	parallel(t, concurrentClients, func(client int) error {
		role := clientRole(client)
		if client%2 == 0 {
			taskID := archived[client/2]
			status, data, err := env.try(role, http.MethodPost, fmt.Sprintf("/tasks/%d/archive", taskID), nil)
			if err != nil {
				return err
			}
			codes[client] = status
			if status != http.StatusOK {
				return fmt.Errorf("archive: status %d: %s", status, data)
			}
			return nil
		}
		// One attempt from the view the client has: a teammate's archive or
		// move may have made it stale.
		taskID := moving[client/2]
		columns, err := env.boardColumns(role, f.BoardID)
		if err != nil {
			return err
		}
		destination := append(slices.Clone(columns[f.OtherStatus]), taskID)
		status, data, err := env.try(role, http.MethodPatch, fmt.Sprintf("/boards/%d/tasks/%d/move", f.BoardID, taskID), map[string]any{
			"status_id": f.OtherStatus, "task_ids": destination,
		})
		if err != nil {
			return err
		}
		codes[client] = status
		if status != http.StatusOK && status != http.StatusConflict {
			return fmt.Errorf("move: status %d: %s", status, data)
		}
		return nil
	})

	columns, err := env.boardColumns(roleOwner, f.BoardID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range archived {
		for status, column := range columns {
			if slices.Contains(column, id) {
				t.Errorf("archived task %d is still in column %d", id, status)
			}
		}
	}
	for i, id := range moving {
		inDestination := slices.Contains(columns[f.OtherStatus], id)
		if inDestination != (codes[2*i+1] == http.StatusOK) {
			t.Errorf("task %d in the destination: %t, but its move answered %d", id, inDestination, codes[2*i+1])
		}
	}
	var archivedCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE id = ANY($1) AND archived_at IS NOT NULL`, archived).Scan(&archivedCount); err != nil {
		t.Fatalf("count archived tasks: %v", err)
	}
	if archivedCount != len(archived) {
		t.Errorf("%d of %d tasks are archived", archivedCount, len(archived))
	}
	env.checkBoardConsistent(f.BoardID)
	t.Logf("answers: %v", codes)
}

func TestConcurrentMovesOfOneTaskThroughAPI(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	// Clients move the same task to different columns at once.
	targets := []int64{f.OtherStatus, f.ExtraStatus}
	codes := make([]int, concurrentClients)
	parallel(t, concurrentClients, func(client int) error {
		target := targets[client%len(targets)]
		status, data, err := env.try(clientRole(client), http.MethodPatch, fmt.Sprintf("/boards/%d/tasks/%d/move", f.BoardID, f.TaskID), map[string]any{
			"status_id": target, "task_ids": []int64{f.TaskID},
		})
		if err != nil {
			return err
		}
		codes[client] = status
		if status != http.StatusOK && status != http.StatusConflict {
			return fmt.Errorf("move: status %d: %s", status, data)
		}
		return nil
	})
	if !slices.Contains(codes, http.StatusOK) {
		t.Errorf("no move succeeded: %v", codes)
	}

	columns, err := env.boardColumns(roleOwner, f.BoardID)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, column := range columns {
		for _, id := range column {
			if id == f.TaskID {
				seen++
			}
		}
	}
	if seen != 1 {
		t.Errorf("task appears %d times on the board: %v", seen, columns)
	}
	if got := env.getTask(roleOwner, f.TaskID); !slices.Contains(targets, got.StatusID) {
		t.Errorf("task ended in status %d, want one of %v", got.StatusID, targets)
	}
	env.checkBoardConsistent(f.BoardID)
}
