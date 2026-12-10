package task

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type memberRecordingStorage struct {
	Storage
	calls int
}

func (s *memberRecordingStorage) ListBoardMembersContext(context.Context, Actor, int64) ([]BoardMember, error) {
	s.calls++
	return nil, nil
}

func (s *memberRecordingStorage) AddBoardMemberContext(context.Context, Actor, int64, string, string) (BoardMember, error) {
	s.calls++
	return BoardMember{}, nil
}

func (s *memberRecordingStorage) UpdateBoardMemberRoleContext(context.Context, Actor, int64, uuid.UUID, string) (BoardMember, error) {
	s.calls++
	return BoardMember{}, nil
}

func (s *memberRecordingStorage) RemoveBoardMemberContext(context.Context, Actor, int64, uuid.UUID) error {
	s.calls++
	return nil
}

func TestServiceBoardMembersValidateBeforeStorage(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	member := uuid.New()

	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"add owner role", func(s *Service) error {
			_, err := s.AddBoardMember(ctx, actor, 1, "a@example.com", BoardRoleOwner)
			return err
		}, ErrInvalidBoardRole},
		{"add invalid email", func(s *Service) error {
			_, err := s.AddBoardMember(ctx, actor, 1, "not an email", BoardRoleViewer)
			return err
		}, ErrUserNotFound},
		{"update unknown role", func(s *Service) error {
			_, err := s.UpdateBoardMemberRole(ctx, actor, 1, member, "admin")
			return err
		}, ErrInvalidBoardRole},
		{"remove nil user", func(s *Service) error {
			return s.RemoveBoardMember(ctx, actor, 1, uuid.Nil)
		}, ErrMemberNotFound},
		{"list without actor", func(s *Service) error {
			_, err := s.ListBoardMembers(ctx, Actor{}, 1)
			return err
		}, nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &memberRecordingStorage{}
			err := test.call(NewService("Test API", storage))
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if storage.calls != 0 {
				t.Error("storage was called for an invalid request")
			}
		})
	}
}

func TestServiceAddBoardMemberTrimsEmail(t *testing.T) {
	storage := &memberRecordingStorage{}
	service := NewService("Test API", storage)

	if _, err := service.AddBoardMember(context.Background(), Actor{ID: uuid.New()}, 1, "  a@example.com ", BoardRoleEditor); err != nil {
		t.Fatalf("add member: %v", err)
	}
	if storage.calls != 1 {
		t.Fatalf("storage calls = %d, want 1", storage.calls)
	}
}
