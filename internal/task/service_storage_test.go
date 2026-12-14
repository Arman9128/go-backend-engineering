package task

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// boardServiceStorage records the board, ordering, activity and
// actor-aware mutation calls the service forwards, and fails them with err.
type boardServiceStorage struct {
	Storage

	calls   []string
	userID  uuid.UUID
	boardID int64
	taskID  int64
	status  int64
	taskIDs []int64
	limit   int
	offset  int
	name    string
	edit    TaskEdit
	err     error
}

func (s *boardServiceStorage) record(call string) { s.calls = append(s.calls, call) }

func (s *boardServiceStorage) CreateBoardForUserContext(_ context.Context, userID uuid.UUID, name string) (Board, error) {
	s.record("create board")
	s.userID, s.name = userID, name
	return Board{ID: 1, Name: name}, s.err
}

func (s *boardServiceStorage) ListBoardsForUserContext(_ context.Context, userID uuid.UUID) ([]Board, error) {
	s.record("list user boards")
	s.userID = userID
	return []Board{{ID: 1}}, s.err
}

func (s *boardServiceStorage) ListBoardsForAdminContext(context.Context) ([]Board, error) {
	s.record("list any boards")
	return []Board{{ID: 1}, {ID: 2}}, s.err
}

func (s *boardServiceStorage) ListTasksForUserBoardContext(_ context.Context, userID uuid.UUID, boardID int64, limit, offset int) ([]Task, int, error) {
	s.record("list user board tasks")
	s.userID, s.boardID, s.limit, s.offset = userID, boardID, limit, offset
	return []Task{{ID: 5}}, 9, s.err
}

func (s *boardServiceStorage) ListTasksForAdminBoardContext(_ context.Context, boardID int64, limit, offset int) ([]Task, int, error) {
	s.record("list any board tasks")
	s.boardID, s.limit, s.offset = boardID, limit, offset
	return []Task{{ID: 5}}, 9, s.err
}

func (s *boardServiceStorage) ReorderTasksForUserContext(_ context.Context, userID uuid.UUID, boardID, statusID int64, taskIDs []int64) error {
	s.record("reorder user")
	s.userID, s.boardID, s.status, s.taskIDs = userID, boardID, statusID, taskIDs
	return s.err
}

func (s *boardServiceStorage) ReorderTasksForAdminContext(_ context.Context, boardID, statusID int64, taskIDs []int64) error {
	s.record("reorder any")
	s.boardID, s.status, s.taskIDs = boardID, statusID, taskIDs
	return s.err
}

func (s *boardServiceStorage) ListActivityForUserContext(_ context.Context, userID uuid.UUID, taskID int64, limit, offset int) ([]Activity, int, error) {
	s.record("user activity")
	s.userID, s.taskID, s.limit, s.offset = userID, taskID, limit, offset
	return []Activity{{ID: 3}}, 4, s.err
}

func (s *boardServiceStorage) ListActivityForAdminContext(_ context.Context, taskID int64, limit, offset int) ([]Activity, int, error) {
	s.record("any activity")
	s.taskID, s.limit, s.offset = taskID, limit, offset
	return []Activity{{ID: 3}}, 4, s.err
}

func (s *boardServiceStorage) UpdateForAdminActorContext(_ context.Context, actorID uuid.UUID, id int64, edit TaskEdit) error {
	s.record("update by actor")
	s.userID, s.taskID, s.edit = actorID, id, edit
	return s.err
}

func (s *boardServiceStorage) DeleteForAdminActorContext(_ context.Context, actorID uuid.UUID, id int64) error {
	s.record("delete by actor")
	s.userID, s.taskID = actorID, id
	return s.err
}

// serviceCall runs one service operation against a storage.
type serviceCall func(context.Context, *Service) error

func TestServiceForwardsBoardOperations(t *testing.T) {
	userID := uuid.New()
	edit := TaskEdit{Name: "  Ship it  ", Priority: " " + PriorityHigh + " ", SetLabels: true, LabelIDs: []int64{4, 2, 4}}

	tests := []struct {
		name  string
		call  serviceCall
		check func(*testing.T, *boardServiceStorage)
	}{
		{"create board", func(ctx context.Context, s *Service) error {
			board, err := s.CreateUserBoard(ctx, userID, "  Launch  ")
			if err == nil && board.Name != "Launch" {
				t.Errorf("board = %+v", board)
			}
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.name != "Launch" {
				t.Errorf("stored board for %s named %q, want a trimmed name", st.userID, st.name)
			}
		}},
		{"list user boards", func(ctx context.Context, s *Service) error {
			boards, err := s.ListUserBoards(ctx, userID)
			if err == nil && len(boards) != 1 {
				t.Errorf("boards = %+v", boards)
			}
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID {
				t.Errorf("listed boards of %s", st.userID)
			}
		}},
		{"list any boards", func(ctx context.Context, s *Service) error {
			boards, err := s.ListAnyBoards(ctx)
			if err == nil && len(boards) != 2 {
				t.Errorf("boards = %+v", boards)
			}
			return err
		}, nil},
		{"list user board tasks", func(ctx context.Context, s *Service) error {
			items, total, err := s.ListUserBoardTasks(ctx, userID, 7, 20, 40)
			if err == nil && (len(items) != 1 || total != 9) {
				t.Errorf("tasks = %+v, total %d", items, total)
			}
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.boardID != 7 || st.limit != 20 || st.offset != 40 {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"list any board tasks", func(ctx context.Context, s *Service) error {
			items, total, err := s.ListAnyBoardTasks(ctx, 7, MaxTaskListLimit, 0)
			if err == nil && (len(items) != 1 || total != 9) {
				t.Errorf("tasks = %+v, total %d", items, total)
			}
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.boardID != 7 || st.limit != MaxTaskListLimit || st.offset != 0 {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"reorder user board tasks", func(ctx context.Context, s *Service) error {
			return s.ReorderUserBoardTasks(ctx, userID, 7, 3, []int64{9, 8})
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.boardID != 7 || st.status != 3 || !slices.Equal(st.taskIDs, []int64{9, 8}) {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"reorder any board tasks", func(ctx context.Context, s *Service) error {
			return s.ReorderAnyBoardTasks(ctx, 7, 3, []int64{})
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.boardID != 7 || st.status != 3 || len(st.taskIDs) != 0 {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"user task activity", func(ctx context.Context, s *Service) error {
			items, total, err := s.ListUserTaskActivity(ctx, userID, 11, 10, 5)
			if err == nil && (len(items) != 1 || total != 4) {
				t.Errorf("activity = %+v, total %d", items, total)
			}
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.taskID != 11 || st.limit != 10 || st.offset != 5 {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"any task activity", func(ctx context.Context, s *Service) error {
			_, _, err := s.ListAnyTaskActivity(ctx, 11, 10, 5)
			return err
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.taskID != 11 || st.limit != 10 || st.offset != 5 {
				t.Errorf("storage got %+v", st)
			}
		}},
		{"update by actor", func(ctx context.Context, s *Service) error {
			return s.UpdateAnyTaskByActor(ctx, userID, 11, edit)
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.taskID != 11 {
				t.Errorf("storage got actor %s task %d", st.userID, st.taskID)
			}
			if st.edit.Name != "Ship it" || st.edit.Priority != PriorityHigh || !slices.Equal(st.edit.LabelIDs, []int64{2, 4}) {
				t.Errorf("edit = %+v, want it normalized", st.edit)
			}
		}},
		{"delete by actor", func(ctx context.Context, s *Service) error {
			return s.DeleteAnyTaskByActor(ctx, userID, 11)
		}, func(t *testing.T, st *boardServiceStorage) {
			if st.userID != userID || st.taskID != 11 {
				t.Errorf("storage got actor %s task %d", st.userID, st.taskID)
			}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := &boardServiceStorage{}
			if err := tt.call(context.Background(), NewService("Test API", storage)); err != nil {
				t.Fatalf("call: %v", err)
			}
			if len(storage.calls) != 1 {
				t.Fatalf("storage calls = %v, want one", storage.calls)
			}
			if tt.check != nil {
				tt.check(t, storage)
			}
		})

		t.Run(tt.name+"/storage error", func(t *testing.T) {
			errStorage := errors.New("storage down")
			if err := tt.call(context.Background(), NewService("Test API", &boardServiceStorage{err: errStorage})); !errors.Is(err, errStorage) {
				t.Errorf("error = %v, want the wrapped storage error", err)
			}
		})

		t.Run(tt.name+"/canceled", func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			storage := &boardServiceStorage{}
			if err := tt.call(ctx, NewService("Test API", storage)); !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			if len(storage.calls) != 0 {
				t.Errorf("storage calls = %v, want none", storage.calls)
			}
		})

		t.Run(tt.name+"/unsupported storage", func(t *testing.T) {
			if err := tt.call(context.Background(), NewService("Test API", &mockStorage{})); err == nil {
				t.Error("call succeeded on a storage without the operation")
			}
		})
	}
}

func TestServiceRejectsInvalidBoardRequests(t *testing.T) {
	userID := uuid.New()
	tests := map[string]serviceCall{
		"board without user": func(ctx context.Context, s *Service) error {
			_, err := s.CreateUserBoard(ctx, uuid.Nil, "Launch")
			return err
		},
		"blank board name": func(ctx context.Context, s *Service) error {
			_, err := s.CreateUserBoard(ctx, userID, "   ")
			return err
		},
		"long board name": func(ctx context.Context, s *Service) error {
			_, err := s.CreateUserBoard(ctx, userID, string(make([]byte, 101)))
			return err
		},
		"boards without user": func(ctx context.Context, s *Service) error {
			_, err := s.ListUserBoards(ctx, uuid.Nil)
			return err
		},
		"board tasks without board": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListUserBoardTasks(ctx, userID, 0, 10, 0)
			return err
		},
		"board tasks over the limit": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListUserBoardTasks(ctx, userID, 7, MaxTaskListLimit+1, 0)
			return err
		},
		"any board tasks with negative offset": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListAnyBoardTasks(ctx, 7, 10, -1)
			return err
		},
		"any board tasks without board": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListAnyBoardTasks(ctx, 0, 10, 0)
			return err
		},
		"reorder without user": func(ctx context.Context, s *Service) error {
			return s.ReorderUserBoardTasks(ctx, uuid.Nil, 7, 3, nil)
		},
		"reorder with duplicates": func(ctx context.Context, s *Service) error {
			return s.ReorderUserBoardTasks(ctx, userID, 7, 3, []int64{1, 1})
		},
		"reorder without status": func(ctx context.Context, s *Service) error {
			return s.ReorderAnyBoardTasks(ctx, 7, 0, nil)
		},
		"reorder too many": func(ctx context.Context, s *Service) error {
			ids := make([]int64, MaxColumnOrderLength+1)
			for i := range ids {
				ids[i] = int64(i + 1)
			}
			return s.ReorderAnyBoardTasks(ctx, 7, 3, ids)
		},
		"activity without task": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListUserTaskActivity(ctx, userID, 0, 10, 0)
			return err
		},
		"activity with zero limit": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListUserTaskActivity(ctx, userID, 11, 0, 0)
			return err
		},
		"any activity without task": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListAnyTaskActivity(ctx, 0, 10, 0)
			return err
		},
		"any activity over the limit": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListAnyTaskActivity(ctx, 11, MaxTaskListLimit+1, 0)
			return err
		},
		"update by nobody": func(ctx context.Context, s *Service) error {
			return s.UpdateAnyTaskByActor(ctx, uuid.Nil, 11, TaskEdit{Name: "x"})
		},
		"update with blank name": func(ctx context.Context, s *Service) error {
			return s.UpdateAnyTaskByActor(ctx, userID, 11, TaskEdit{Name: " "})
		},
		"update with nil assignee": func(ctx context.Context, s *Service) error {
			nobody := uuid.Nil
			return s.UpdateAnyTaskByActor(ctx, userID, 11, TaskEdit{Name: "x", SetAssignee: true, AssigneeID: &nobody})
		},
		"delete without task": func(ctx context.Context, s *Service) error {
			return s.DeleteAnyTaskByActor(ctx, userID, 0)
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			storage := &boardServiceStorage{}
			if err := call(context.Background(), NewService("Test API", storage)); err == nil {
				t.Fatal("call succeeded, want a validation error")
			}
			if len(storage.calls) != 0 {
				t.Errorf("storage calls = %v, want none", storage.calls)
			}
		})
	}
}

func TestNormalizeDueDateKeepsTheCalendarDay(t *testing.T) {
	if NormalizeDueDate(nil) != nil {
		t.Error("nil due date was not kept nil")
	}
	// Late evening east of UTC is still that day, not the next one in UTC.
	evening := time.Date(2026, 3, 14, 23, 30, 0, 0, time.FixedZone("UTC+5", 5*60*60))
	got := NormalizeDueDate(&evening)
	if want := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC); !got.Equal(want) || got.Location() != time.UTC {
		t.Errorf("due date = %v, want %v", got, want)
	}
}

func TestCanEditBoard(t *testing.T) {
	for role, want := range map[string]bool{
		BoardRoleOwner: true, BoardRoleEditor: true, BoardRoleViewer: false, "": false, "admin": false,
	} {
		if got := CanEditBoard(role); got != want {
			t.Errorf("CanEditBoard(%q) = %v, want %v", role, got, want)
		}
	}
}
