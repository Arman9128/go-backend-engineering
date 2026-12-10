package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type BoardMemberService interface {
	ListBoardMembers(ctx context.Context, actor task.Actor, boardID int64) ([]task.BoardMember, error)
	AddBoardMember(ctx context.Context, actor task.Actor, boardID int64, email, role string) (task.BoardMember, error)
	UpdateBoardMemberRole(ctx context.Context, actor task.Actor, boardID int64, userID uuid.UUID, role string) (task.BoardMember, error)
	RemoveBoardMember(ctx context.Context, actor task.Actor, boardID int64, userID uuid.UUID) error
}

type addBoardMemberRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

type updateBoardMemberRequest struct {
	Role string `json:"role"`
}

type boardMemberResponse struct {
	UserID    uuid.UUID `json:"user_id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type boardMemberListResponse struct {
	Items []boardMemberResponse `json:"items"`
}

func newBoardMemberResponse(member task.BoardMember) boardMemberResponse {
	return boardMemberResponse{
		UserID:    member.UserID,
		Email:     member.Email,
		Name:      member.Name,
		Role:      member.Role,
		CreatedAt: member.CreatedAt,
	}
}

func (h *Handler) registerBoardMemberRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service BoardMemberService) {
	mutation := func(handler func(http.ResponseWriter, *http.Request, BoardMemberService)) http.Handler {
		return validateOrigin(
			identityHandler.allowedOrigin,
			identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler(w, r, service)
			})),
		)
	}

	mux.Handle("GET /boards/{id}/members", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.listBoardMembers(w, r, service)
	})))
	mux.Handle("POST /boards/{id}/members", mutation(h.addBoardMember))
	mux.Handle("PATCH /boards/{id}/members/{userId}", mutation(h.updateBoardMember))
	mux.Handle("DELETE /boards/{id}/members/{userId}", mutation(h.removeBoardMember))

	if inviter, ok := service.(BoardInvitationService); ok {
		mux.Handle("GET /boards/{id}/invitations", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.listBoardInvitations(w, r, inviter)
		})))
		mux.Handle("POST /boards/{id}/invitations/{invitationId}/resend", mutation(func(w http.ResponseWriter, r *http.Request, _ BoardMemberService) {
			h.resendBoardInvitation(w, r, inviter)
		}))
		mux.Handle("DELETE /boards/{id}/invitations/{invitationId}", mutation(func(w http.ResponseWriter, r *http.Request, _ BoardMemberService) {
			h.revokeBoardInvitation(w, r, inviter)
		}))
	}
}

// BoardInvitationService invites people without an account by email.
type BoardInvitationService interface {
	AddBoardMemberOrInvite(ctx context.Context, actor task.Actor, boardID int64, email, role string) (task.MemberAddition, error)
	InvitationsEnabled() bool
	ListBoardInvitations(ctx context.Context, actor task.Actor, boardID int64) ([]task.BoardInvitation, error)
	ResendBoardInvitation(ctx context.Context, actor task.Actor, boardID, invitationID int64) (task.BoardInvitation, error)
	RevokeBoardInvitation(ctx context.Context, actor task.Actor, boardID, invitationID int64) error
}

type boardInvitationResponse struct {
	ID            int64     `json:"id"`
	Email         string    `json:"email"`
	Role          string    `json:"role"`
	InvitedByName string    `json:"invited_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type invitationEnvelope struct {
	Invitation boardInvitationResponse `json:"invitation"`
}

type boardInvitationListResponse struct {
	Items []boardInvitationResponse `json:"items"`
	// Enabled tells whether unknown emails can be invited.
	Enabled bool `json:"enabled"`
}

func newBoardInvitationResponse(invitation task.BoardInvitation) boardInvitationResponse {
	return boardInvitationResponse{
		ID:            invitation.ID,
		Email:         invitation.Email,
		Role:          invitation.Role,
		InvitedByName: invitation.InvitedByName,
		CreatedAt:     invitation.CreatedAt,
		ExpiresAt:     invitation.ExpiresAt,
	}
}

// boardInvitationRequest parses the board ID and the invitation ID.
func boardInvitationRequest(w http.ResponseWriter, r *http.Request) (task.Actor, int64, int64, bool) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return task.Actor{}, 0, 0, false
	}
	invitationID, err := strconv.ParseInt(r.PathValue("invitationId"), 10, 64)
	if err != nil || invitationID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid invitation ID"})
		return task.Actor{}, 0, 0, false
	}
	return actor, boardID, invitationID, true
}

func (h *Handler) listBoardInvitations(w http.ResponseWriter, r *http.Request, service BoardInvitationService) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return
	}
	invitations, err := service.ListBoardInvitations(r.Context(), actor, boardID)
	if err != nil {
		writeBoardMemberError(w, err, "failed to list invitations")
		return
	}
	items := make([]boardInvitationResponse, 0, len(invitations))
	for _, invitation := range invitations {
		items = append(items, newBoardInvitationResponse(invitation))
	}
	writeJSON(w, http.StatusOK, boardInvitationListResponse{Items: items, Enabled: service.InvitationsEnabled()})
}

func (h *Handler) resendBoardInvitation(w http.ResponseWriter, r *http.Request, service BoardInvitationService) {
	actor, boardID, invitationID, ok := boardInvitationRequest(w, r)
	if !ok {
		return
	}
	invitation, err := service.ResendBoardInvitation(r.Context(), actor, boardID, invitationID)
	if err != nil {
		writeBoardMemberError(w, err, "failed to resend the invitation")
		return
	}
	writeJSON(w, http.StatusOK, invitationEnvelope{Invitation: newBoardInvitationResponse(invitation)})
}

func (h *Handler) revokeBoardInvitation(w http.ResponseWriter, r *http.Request, service BoardInvitationService) {
	actor, boardID, invitationID, ok := boardInvitationRequest(w, r)
	if !ok {
		return
	}
	if err := service.RevokeBoardInvitation(r.Context(), actor, boardID, invitationID); err != nil {
		writeBoardMemberError(w, err, "failed to revoke the invitation")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// boardMemberRequest authenticates the caller and parses the board ID and,
// when withUser is set, the member's user ID from the path.
func boardMemberRequest(w http.ResponseWriter, r *http.Request, withUser bool) (task.Actor, int64, uuid.UUID, bool) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return task.Actor{}, 0, uuid.Nil, false
	}

	boardID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || boardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid board ID"})
		return task.Actor{}, 0, uuid.Nil, false
	}

	var userID uuid.UUID
	if withUser {
		userID, err = uuid.Parse(r.PathValue("userId"))
		if err != nil || userID == uuid.Nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid user ID"})
			return task.Actor{}, 0, uuid.Nil, false
		}
	}

	actor := task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}
	return actor, boardID, userID, true
}

func decodeSingleJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request body"})
		return false
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return false
	}
	return true
}

func writeBoardMemberError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrForbidden):
		writeForbiddenBoardRole(w)
	case errors.Is(err, task.ErrUserNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "no registered user has this email"})
	case errors.Is(err, task.ErrMemberNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board member not found"})
	case errors.Is(err, task.ErrMemberExists):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "user is already a member of this board"})
	case errors.Is(err, task.ErrInvitationNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "invitation not found"})
	case errors.Is(err, task.ErrInvitationNotSent):
		log.Printf("invitation email failed: %v", err)
		writeJSON(w, http.StatusBadGateway, errorResponse{
			Error: "the invitation was saved but its email could not be sent; try resending it",
		})
	case errors.Is(err, task.ErrInvalidBoardRole):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "role must be editor or viewer"})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

func (h *Handler) listBoardMembers(w http.ResponseWriter, r *http.Request, service BoardMemberService) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return
	}

	members, err := service.ListBoardMembers(r.Context(), actor, boardID)
	if err != nil {
		writeBoardMemberError(w, err, "failed to list board members")
		return
	}

	items := make([]boardMemberResponse, 0, len(members))
	for _, member := range members {
		items = append(items, newBoardMemberResponse(member))
	}
	writeJSON(w, http.StatusOK, boardMemberListResponse{Items: items})
}

func (h *Handler) addBoardMember(w http.ResponseWriter, r *http.Request, service BoardMemberService) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return
	}

	var request addBoardMemberRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	request.Email = strings.TrimSpace(request.Email)
	if request.Email == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "email is required"})
		return
	}

	inviter, ok := service.(BoardInvitationService)
	if !ok {
		member, err := service.AddBoardMember(r.Context(), actor, boardID, request.Email, request.Role)
		if err != nil {
			writeBoardMemberError(w, err, "failed to add board member")
			return
		}
		writeJSON(w, http.StatusCreated, newBoardMemberResponse(member))
		return
	}

	// A registered user becomes a member (201); anyone else is invited by
	// email (202).
	addition, err := inviter.AddBoardMemberOrInvite(r.Context(), actor, boardID, request.Email, request.Role)
	switch {
	case err == nil && addition.Member != nil:
		writeJSON(w, http.StatusCreated, newBoardMemberResponse(*addition.Member))
	case err == nil && addition.Invitation != nil:
		writeJSON(w, http.StatusAccepted, invitationEnvelope{Invitation: newBoardInvitationResponse(*addition.Invitation)})
	case errors.Is(err, task.ErrUserNotFound) && !inviter.InvitationsEnabled():
		writeJSON(w, http.StatusNotFound, errorResponse{
			Error: "no registered user has this email, and email invitations are not configured",
		})
	default:
		writeBoardMemberError(w, err, "failed to add board member")
	}
}

func (h *Handler) updateBoardMember(w http.ResponseWriter, r *http.Request, service BoardMemberService) {
	actor, boardID, userID, ok := boardMemberRequest(w, r, true)
	if !ok {
		return
	}

	var request updateBoardMemberRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}

	member, err := service.UpdateBoardMemberRole(r.Context(), actor, boardID, userID, request.Role)
	if err != nil {
		writeBoardMemberError(w, err, "failed to update board member")
		return
	}
	writeJSON(w, http.StatusOK, newBoardMemberResponse(member))
}

func (h *Handler) removeBoardMember(w http.ResponseWriter, r *http.Request, service BoardMemberService) {
	actor, boardID, userID, ok := boardMemberRequest(w, r, true)
	if !ok {
		return
	}

	if err := service.RemoveBoardMember(r.Context(), actor, boardID, userID); err != nil {
		writeBoardMemberError(w, err, "failed to remove board member")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
