package task

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type moveRecordingStorage struct {
	Storage
	userCalls  int
	adminCalls int
	err        error
}

func (s *moveRecordingStorage) MoveTaskForUserContext(ctx context.Context, userID uuid.UUID, move TaskMove) error {
	s.userCalls++
	return s.err
}

func (s *moveRecordingStorage) MoveTaskForAdminContext(ctx context.Context, actorID uuid.UUID, move TaskMove) error {
	s.adminCalls++
	return s.err
}

func TestServiceMoveRejectsInvalidMovesBeforeStorage(t *testing.T) {
	valid := TaskMove{BoardID: 1, TaskID: 10, Status: StatusPending, TaskIDs: []int64{10, 11}}

	tests := []struct {
		name   string
		modify func(*TaskMove)
	}{
		{name: "invalid board ID", modify: func(m *TaskMove) { m.BoardID = 0 }},
		{name: "invalid task ID", modify: func(m *TaskMove) { m.TaskID = 0 }},
		{name: "invalid status", modify: func(m *TaskMove) { m.Status = "archived" }},
		{name: "task missing from order", modify: func(m *TaskMove) { m.TaskIDs = []int64{11} }},
		{name: "duplicate task ID", modify: func(m *TaskMove) { m.TaskIDs = []int64{10, 10} }},
		{name: "non-positive task ID in order", modify: func(m *TaskMove) { m.TaskIDs = []int64{10, -1} }},
		{name: "too many task IDs", modify: func(m *TaskMove) {
			m.TaskIDs = make([]int64, MaxTaskListLimit+1)
			for i := range m.TaskIDs {
				m.TaskIDs[i] = int64(i + 10)
			}
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &moveRecordingStorage{}
			service := NewService("Test API", storage)
			move := valid
			test.modify(&move)

			if err := service.MoveUserBoardTask(context.Background(), uuid.New(), move); !errors.Is(err, ErrInvalidMove) {
				t.Fatalf("user move error = %v, want %v", err, ErrInvalidMove)
			}
			if err := service.MoveAnyBoardTask(context.Background(), uuid.New(), move); !errors.Is(err, ErrInvalidMove) {
				t.Fatalf("admin move error = %v, want %v", err, ErrInvalidMove)
			}
			if storage.userCalls != 0 || storage.adminCalls != 0 {
				t.Fatal("storage must not be called for an invalid move")
			}
		})
	}
}

func TestServiceMoveRoutesToStorageAndWrapsErrors(t *testing.T) {
	storage := &moveRecordingStorage{err: ErrOrderConflict}
	service := NewService("Test API", storage)
	move := TaskMove{BoardID: 1, TaskID: 10, Status: StatusCompleted, TaskIDs: []int64{10}}

	if err := service.MoveUserBoardTask(context.Background(), uuid.New(), move); !errors.Is(err, ErrOrderConflict) {
		t.Fatalf("user move error = %v, want %v", err, ErrOrderConflict)
	}
	if err := service.MoveAnyBoardTask(context.Background(), uuid.New(), move); !errors.Is(err, ErrOrderConflict) {
		t.Fatalf("admin move error = %v, want %v", err, ErrOrderConflict)
	}
	if storage.userCalls != 1 || storage.adminCalls != 1 {
		t.Fatalf("storage calls: user=%d admin=%d, want 1 and 1", storage.userCalls, storage.adminCalls)
	}

	if err := service.MoveUserBoardTask(context.Background(), uuid.Nil, move); err == nil {
		t.Fatal("expected nil user ID to be rejected")
	}
	if err := service.MoveAnyBoardTask(context.Background(), uuid.Nil, move); err == nil {
		t.Fatal("expected nil actor ID to be rejected")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := service.MoveUserBoardTask(ctx, uuid.New(), move); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled move error = %v, want %v", err, context.Canceled)
	}
}

func TestServiceMoveRequiresMoveStorage(t *testing.T) {
	service := NewService("Test API", struct{ Storage }{})
	move := TaskMove{BoardID: 1, TaskID: 10, Status: StatusPending, TaskIDs: []int64{10}}

	if err := service.MoveUserBoardTask(context.Background(), uuid.New(), move); err == nil {
		t.Fatal("expected an error when storage does not support moves")
	}
}
