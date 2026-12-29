package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/library"
)

func (s *server) sourceMaintenance(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, r.Method != http.MethodGet); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, 400, "invalid_source", "Invalid source id")
		return
	}
	var response any
	status := http.StatusOK
	switch {
	case strings.HasSuffix(r.URL.Path, "/missing"):
		var after int64
		if raw := r.URL.Query().Get("after"); raw != "" {
			after, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || after < 0 {
				writeError(w, 400, "invalid_cursor", "Invalid cursor")
				return
			}
		}
		response, err = s.library.MissingPaths(r.Context(), id, after)
	case r.Method == http.MethodPost:
		var body struct {
			RootPath string `json:"rootPath"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		response, err = s.library.QueueRelocation(r.Context(), id, body.RootPath)
		status = http.StatusAccepted
	case r.Method == http.MethodPut:
		var body struct {
			JobID int64 `json:"jobId"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		var scanID int64
		scanID, err = s.library.ApplyRelocation(r.Context(), id, body.JobID)
		response = map[string]int64{"scanId": scanID}
	default:
		response, err = s.library.Relocation(r.Context(), id)
	}
	switch {
	case err == nil:
		writeJSON(w, status, response)
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, 404, "not_found", "Source or preview not found")
	case errors.Is(err, library.ErrRelocationPath):
		writeError(w, 400, "invalid_path", err.Error())
	case errors.Is(err, library.ErrRelocationConflict):
		writeError(w, 409, "source_conflict", err.Error())
	default:
		s.logger.Error("source maintenance failed", "source_id", id, "error", err)
		writeError(w, 500, "internal_error", "Source operation failed")
	}
}

type sourceRequest struct {
	Name            string                        `json:"name"`
	RootPath        string                        `json:"rootPath"`
	SourceType      string                        `json:"sourceType"`
	RecognitionMode string                        `json:"recognitionMode"`
	ExclusionRules  []library.SourceExclusionRule `json:"exclusionRules"`
}

func (s *server) updateSourcePolicy(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", "Invalid source id")
		return
	}
	var policy library.SourcePolicy
	if !decodeJSON(w, r, &policy) {
		return
	}
	source, err := s.library.UpdateSourcePolicy(r.Context(), id, policy)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source_policy", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, source)
}

func (s *server) listSources(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, false)
	if !ok {
		return
	}
	items, err := s.library.ListSources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to list sources")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "user": session.User})
}

func (s *server) createSource(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireSession(w, r, true)
	if !ok {
		return
	}
	var body sourceRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	policy := library.SourceDiscoveryPolicy{SourceType: body.SourceType, RecognitionMode: body.RecognitionMode, ExclusionRules: body.ExclusionRules}
	source, err := s.library.CreateSourceWithOptions(r.Context(), body.Name, body.RootPath, policy)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, source)
}

func sourceIDFromPath(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid source id")
	}
	return id, nil
}

func (s *server) sourceDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := sourceIDFromPath(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", err.Error())
		return
	}
	items, err := s.library.ListTVDiscovery(r.Context(), id)
	if err != nil {
		if strings.Contains(err.Error(), "source not found") {
			writeError(w, http.StatusNotFound, "source_not_found", "Media source not found")
		} else {
			writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load TV discovery")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) updateSourceDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := sourceIDFromPath(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", err.Error())
		return
	}
	var body library.SourceDiscoveryPolicy
	if !decodeJSON(w, r, &body) {
		return
	}
	source, err := s.library.UpdateSourceDiscovery(r.Context(), id, body)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, "invalid_source_discovery", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, source)
}

type tvDiscoveryMutationRequest struct {
	MediaItemIDs []int64 `json:"mediaItemIds"`
	ShowPath     string  `json:"showPath"`
	ShowTitle    string  `json:"showTitle"`
	ShowYear     *int    `json:"showYear"`
	SeasonNumber int     `json:"seasonNumber"`
}

func (s *server) confirmSourceDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := sourceIDFromPath(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", err.Error())
		return
	}
	var body tvDiscoveryMutationRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if len(body.MediaItemIDs) == 0 {
		if strings.TrimSpace(body.ShowPath) == "" {
			writeError(w, http.StatusBadRequest, "invalid_tv_assignment", "show path is required when confirming a season")
			return
		}
		items, listErr := s.library.ListTVDiscovery(r.Context(), id)
		if listErr != nil {
			writeError(w, http.StatusNotFound, "source_not_found", "Media source not found")
			return
		}
		for _, item := range items {
			if item.State != "pending" || (body.ShowPath != "" && item.ShowPath != body.ShowPath) || item.SeasonNumber != body.SeasonNumber {
				continue
			}
			body.MediaItemIDs = append(body.MediaItemIDs, item.MediaItemID)
			if body.ShowTitle == "" {
				body.ShowTitle = item.ShowTitle
			}
			if body.ShowPath == "" {
				body.ShowPath = item.ShowPath
			}
		}
	}
	err = s.library.ConfirmTVDiscovery(r.Context(), id, body.MediaItemIDs, library.TVDiscoveryAssignment{ShowPath: body.ShowPath, ShowTitle: strings.TrimSpace(body.ShowTitle), ShowYear: body.ShowYear, SeasonNumber: body.SeasonNumber})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_tv_assignment", err.Error())
		return
	}
	items, err := s.library.ListTVDiscovery(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load TV discovery")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) revokeSourceDiscovery(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := sourceIDFromPath(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", err.Error())
		return
	}
	var body tvDiscoveryMutationRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.library.RevokeTVDiscovery(r.Context(), id, body.MediaItemIDs); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_tv_assignment", err.Error())
		return
	}
	items, err := s.library.ListTVDiscovery(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load TV discovery")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) deleteSource(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", "Invalid source id")
		return
	}
	if err := s.library.DeleteSource(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "source_not_found", "Media source not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) scanSource(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireSession(w, r, true)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_source", "Invalid source id")
		return
	}
	job, err := s.library.QueueScan(r.Context(), id)
	if err != nil {
		if errors.Is(err, library.ErrScanAlreadyActive) {
			writeError(w, http.StatusConflict, "scan_already_active", err.Error())
			return
		}
		writeError(w, http.StatusNotFound, "source_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}
