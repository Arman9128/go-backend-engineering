package task

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// recordingArchiveStorage records the archive calls that reach storage.
type recordingArchiveStorage struct {
	Storage
	calls   int
	actor   Actor
	taskID  int64
	boardID int64
	search  string
	limit   int
	offset  int
	err     error
}

func (s *recordingArchiveStorage) ArchiveTaskContext(_ context.Context, actor Actor, taskID int64) (Task, error) {
	s.calls++
	s.actor, s.taskID = actor, taskID
	now := time.Now()
	return Task{ID: taskID, ArchivedAt: &now, ArchivedBy: &UserRef{ID: actor.ID}}, s.err
}

func (s *recordingArchiveStorage) RestoreTaskContext(_ context.Context, actor Actor, taskID int64) (Task, error) {
	s.calls++
	s.actor, s.taskID = actor, taskID
	return Task{ID: taskID}, s.err
}

func (s *recordingArchiveStorage) ListArchivedTasksContext(
	_ context.Context, actor Actor, boardID int64, search string, limit, offset int,
) ([]Task, int, error) {
	s.calls++
	s.actor, s.boardID, s.search, s.limit, s.offset = actor, boardID, search, limit, offset
	return []Task{{ID: 3}}, 7, s.err
}

func TestNormalizeArchiveSearch(t *testing.T) {
	tests := []struct {
		name    string
		search  string
		want    string
		wantErr bool
	}{
		{"empty", "", "", false},
		{"only spaces", "   \t ", "", false},
		{"trimmed", "  weekly report \n", "weekly report", false},
		{"wildcards kept for storage to escape", " 50%_off\\ ", "50%_off\\", false},
		{"at the limit", strings.Repeat("a", MaxArchiveSearchLength), strings.Repeat("a", MaxArchiveSearchLength), false},
		{"limit counts characters, not bytes", strings.Repeat("я", MaxArchiveSearchLength), strings.Repeat("я", MaxArchiveSearchLength), false},
		{"limit applies after trimming", "  " + strings.Repeat("a", MaxArchiveSearchLength) + "  ", strings.Repeat("a", MaxArchiveSearchLength), false},
		{"over the limit", strings.Repeat("a", MaxArchiveSearchLength+1), "", true},
		{"NUL character", "a\x00b", "", true},
		{"only a NUL character", "\x00", "", true},
		{"not UTF-8", "a\xffb", "", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeArchiveSearch(test.search)
			if test.wantErr {
				if !errors.Is(err, ErrInvalidArchiveQuery) {
					t.Fatalf("error = %v, want ErrInvalidArchiveQuery", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeArchiveSearch: %v", err)
			}
			if got != test.want {
				t.Errorf("search = %q, want %q", got, test.want)
			}
		})
	}
}

func TestArchiveTaskReachesStorage(t *testing.T) {
	actor := Actor{ID: uuid.New(), Admin: true}
	storage := &recordingArchiveStorage{}
	service := NewService("Test API", storage)

	archived, err := service.ArchiveTask(context.Background(), actor, 5)
	if err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}
	if storage.calls != 1 || storage.taskID != 5 || storage.actor != actor {
		t.Errorf("storage got calls=%d task=%d actor=%+v", storage.calls, storage.taskID, storage.actor)
	}
	if archived.ID != 5 || archived.ArchivedAt == nil {
		t.Errorf("archived task = %+v", archived)
	}

	restored, err := service.RestoreTask(context.Background(), actor, 6)
	if err != nil {
		t.Fatalf("RestoreTask: %v", err)
	}
	if storage.calls != 2 || storage.taskID != 6 || restored.ID != 6 || restored.ArchivedAt != nil {
		t.Errorf("restore: calls=%d task=%d restored=%+v", storage.calls, storage.taskID, restored)
	}
}

func TestArchiveStorageErrorsKeepTheirMeaning(t *testing.T) {
	actor := Actor{ID: uuid.New()}
	for _, sentinel := range []error{ErrNotFound, ErrForbidden, ErrTaskArchived, ErrNotArchived} {
		storage := &recordingArchiveStorage{err: sentinel}
		service := NewService("Test API", storage)
		if _, err := service.ArchiveTask(context.Background(), actor, 5); !errors.Is(err, sentinel) {
			t.Errorf("archive error = %v, want %v", err, sentinel)
		}
		if _, err := service.RestoreTask(context.Background(), actor, 5); !errors.Is(err, sentinel) {
			t.Errorf("restore error = %v, want %v", err, sentinel)
		}
	}
	storage := &recordingArchiveStorage{err: ErrBoardNotFound}
	if _, _, err := NewService("Test API", storage).ListArchivedTasks(context.Background(), actor, 1, "", 20, 0); !errors.Is(err, ErrBoardNotFound) {
		t.Errorf("list error = %v, want ErrBoardNotFound", err)
	}
}

func TestListArchivedTasksPassesNormalizedQuery(t *testing.T) {
	actor := Actor{ID: uuid.New()}
	storage := &recordingArchiveStorage{}
	service := NewService("Test API", storage)

	items, total, err := service.ListArchivedTasks(context.Background(), actor, 4, "  Report  ", 50, 100)
	if err != nil {
		t.Fatalf("ListArchivedTasks: %v", err)
	}
	if len(items) != 1 || total != 7 {
		t.Errorf("result = %d items, total %d", len(items), total)
	}
	if storage.boardID != 4 || storage.search != "Report" || storage.limit != 50 || storage.offset != 100 || storage.actor != actor {
		t.Errorf("storage got board=%d search=%q limit=%d offset=%d actor=%+v",
			storage.boardID, storage.search, storage.limit, storage.offset, storage.actor)
	}
}

func TestListArchivedTasksRejectsInvalidQueries(t *testing.T) {
	actor := Actor{ID: uuid.New()}
	tests := []struct {
		name          string
		search        string
		limit, offset int
	}{
		{"zero limit", "", 0, 0},
		{"limit over the maximum", "", MaxTaskListLimit + 1, 0},
		{"negative offset", "", 20, -1},
		{"search too long", strings.Repeat("x", MaxArchiveSearchLength+1), 20, 0},
		{"search with NUL", "a\x00b", 20, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &recordingArchiveStorage{}
			_, _, err := NewService("Test API", storage).ListArchivedTasks(context.Background(), actor, 1, test.search, test.limit, test.offset)
			if !errors.Is(err, ErrInvalidArchiveQuery) {
				t.Errorf("error = %v, want ErrInvalidArchiveQuery", err)
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want none", storage.calls)
			}
		})
	}
}

func TestArchiveOperationsRejectInvalidIDs(t *testing.T) {
	actor := Actor{ID: uuid.New()}
	storage := &recordingArchiveStorage{}
	service := NewService("Test API", storage)
	ctx := context.Background()

	if _, err := service.ArchiveTask(ctx, actor, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("archive of task 0: %v, want ErrNotFound", err)
	}
	if _, err := service.RestoreTask(ctx, actor, -3); !errors.Is(err, ErrNotFound) {
		t.Errorf("restore of task -3: %v, want ErrNotFound", err)
	}
	if _, _, err := service.ListArchivedTasks(ctx, actor, 0, "", 20, 0); !errors.Is(err, ErrBoardNotFound) {
		t.Errorf("archive of board 0: %v, want ErrBoardNotFound", err)
	}
	if _, err := service.ArchiveTask(ctx, Actor{}, 5); err == nil {
		t.Error("archive without an actor succeeded")
	}
	if _, err := service.RestoreTask(ctx, Actor{Admin: true}, 5); err == nil {
		t.Error("restore without an actor ID succeeded")
	}
	if _, _, err := service.ListArchivedTasks(ctx, Actor{}, 1, "", 20, 0); err == nil {
		t.Error("archive list without an actor succeeded")
	}
	if storage.calls != 0 {
		t.Errorf("storage calls = %d, want none", storage.calls)
	}
}
