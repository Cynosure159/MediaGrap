package httpapi

import (
	"errors"
	"net/http"

	"github.com/mediagrap/mediagrap/internal/auth"
)

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, true)
	if !ok {
		return
	}
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.auth.ChangePassword(r.Context(), session.User.ID, body.CurrentPassword, body.NewPassword, session.ID); err != nil {
		code := "invalid_password"
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrCurrentPasswordIncorrect) {
			code = "invalid_current_password"
		}
		writeError(w, status, code, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
