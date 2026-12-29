package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/mediagrap/mediagrap/internal/jobs"
)

type renamePlanRequest struct {
	Pattern string `json:"pattern"`
}

type tvRenamePlanRequest struct {
	Pattern      string `json:"pattern"`
	SeasonNumber *int   `json:"seasonNumber,omitempty"`
	EpisodeID    *int64 `json:"episodeId,omitempty"`
}

func (s *server) previewMediaRenamePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}

	var body renamePlanRequest
	if !decodeJSON(w, r, &body) {
		return
	}

	plan, err := s.library.PreviewRenamePlan(r.Context(), id, body.Pattern)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_rename_pattern", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) previewTVRenamePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_show", "Invalid TV show id")
		return
	}

	var body tvRenamePlanRequest
	if !decodeJSON(w, r, &body) {
		return
	}

	plan, err := s.library.PreviewTVRenamePlan(r.Context(), id, body.SeasonNumber, body.EpisodeID, body.Pattern)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_rename_pattern", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) getRenamePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_plan_id", "invalid plan id")
		return
	}

	plan, err := s.library.GetRenamePlan(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "plan not found")
		return
	}

	writeJSON(w, http.StatusOK, plan)
}

func (s *server) applyRenamePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_plan_id", "invalid plan id")
		return
	}

	plan, err := s.library.GetRenamePlan(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "plan not found")
		return
	}
	if plan.State != "previewed" || plan.HasConflicts {
		writeError(w, http.StatusConflict, "rename_conflict", "Resolve conflicts and preview the rename again")
		return
	}
	payload, _ := json.Marshal(map[string]string{"planId": id})
	job, err := s.library.QueuePayload(r.Context(), "rename_execute", nil, payload)
	if errors.Is(err, jobs.ErrRenameUnavailable) {
		writeError(w, http.StatusConflict, "rename_conflict", "This rename is no longer available or already queued")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, job)
}

func (s *server) retryRenameIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	plan, err := s.library.RetryRenameIndex(r.Context(), r.PathValue("id"))
	if err != nil {
		s.logger.Warn("rename index refresh retry failed", "plan_id", r.PathValue("id"), "error", err)
		writeError(w, http.StatusConflict, "index_refresh_failed", "Rename files were already moved; the catalog index still needs updating")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
