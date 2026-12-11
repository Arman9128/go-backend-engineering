package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// maxRequestBodyBytes caps JSON request bodies.
const maxRequestBodyBytes = 1 << 20

// decodeSingleJSON decodes a body holding exactly one JSON object without
// unknown fields into target. On failure it answers 400 and returns false.
func decodeSingleJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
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

// pathID parses the positive integer path value name. On failure it answers
// 400 "invalid <what> ID" and returns false.
func pathID(w http.ResponseWriter, r *http.Request, name, what string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid " + what + " ID"})
		return 0, false
	}
	return id, true
}

// actorFor is the board actor of an authenticated user: administrators act
// on any board as its owner.
func actorFor(user identity.User) task.Actor {
	return task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}
}
