package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

func (s *server) tvBatchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/tv/batch-plans", s.previewTVBatch)
	mux.HandleFunc("POST /api/v1/tv/shows/{id}/batch-plans", s.previewTVShowBatch)
	mux.HandleFunc("GET /api/v1/tv/batch-plans/{planId}", s.getTVBatchPlan)
	mux.HandleFunc("POST /api/v1/tv/batch-plans/{planId}/enqueue", s.enqueueTVBatch)
	mux.HandleFunc("POST /api/v1/tv/batch-plans/{planId}/confirm", s.enqueueTVBatch)
	mux.HandleFunc("GET /api/v1/tv/batch-jobs/{jobId}", s.getTVBatchJob)
	mux.HandleFunc("POST /api/v1/tv/batch-jobs/{jobId}/retry-failed", s.retryTVBatch)
	mux.HandleFunc("GET /api/v1/tv/batch-jobs/{jobId}/targets/{targetId}/review", s.reviewTVBatchTarget)
}

func (s *server) tvBatchAvailable(w http.ResponseWriter) bool {
	if s.runtime.TVBatch == nil {
		writeError(w, http.StatusServiceUnavailable, "tv_batch_unavailable", "TV batch operations unavailable")
		return false
	}
	return true
}

func writeTVBatchError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, metadata.ErrTVBatchNotFound):
		writeError(w, http.StatusNotFound, "tv_batch_not_found", err.Error())
	case errors.Is(err, metadata.ErrTVBatchExpired):
		writeError(w, http.StatusGone, "tv_batch_expired", err.Error())
	case errors.Is(err, metadata.ErrTVBatchNoExecutable):
		writeError(w, http.StatusConflict, "tv_batch_no_executable", err.Error())
	case errors.Is(err, metadata.ErrTVBatchConflict):
		writeError(w, http.StatusConflict, "tv_batch_conflict", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "tv_batch_failed", err.Error())
	}
}

func parseTVBatchPlanID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.TrimSpace(r.PathValue("planId"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_tv_batch_plan", "Invalid TV batch plan id")
		return "", false
	}
	return id, true
}

func parseTVBatchJobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("jobId"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_tv_batch_job", "Invalid TV batch job id")
		return 0, false
	}
	return id, true
}

func (s *server) previewTVBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok || !s.tvBatchAvailable(w) {
		return
	}
	var body struct {
		Targets []metadata.TVBatchTargetRequest `json:"targets"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	plan, err := s.runtime.TVBatch.Preview(r.Context(), body.Targets)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) previewTVShowBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok || !s.tvBatchAvailable(w) {
		return
	}
	showID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || showID < 1 {
		writeError(w, http.StatusBadRequest, "invalid_show", "Invalid TV show id")
		return
	}
	var body struct {
		Targets []metadata.TVBatchTargetRequest `json:"targets"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if len(body.Targets) == 0 {
		body.Targets = []metadata.TVBatchTargetRequest{{ShowID: showID, Scope: "show", NFO: true}}
	}
	for i := range body.Targets {
		if body.Targets[i].ShowID == 0 {
			body.Targets[i].ShowID = showID
		}
	}
	plan, err := s.runtime.TVBatch.Preview(r.Context(), body.Targets)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) getTVBatchPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok || !s.tvBatchAvailable(w) {
		return
	}
	id, ok := parseTVBatchPlanID(w, r)
	if !ok {
		return
	}
	plan, err := s.runtime.TVBatch.Plan(r.Context(), id)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) enqueueTVBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok || !s.tvBatchAvailable(w) {
		return
	}
	id, ok := parseTVBatchPlanID(w, r)
	if !ok {
		return
	}
	var body struct {
		TargetIDs []int `json:"targetIds"`
	}
	if data, readErr := io.ReadAll(r.Body); readErr == nil && len(strings.TrimSpace(string(data))) > 0 {
		if json.Unmarshal(data, &body) != nil {
			writeError(w, http.StatusBadRequest, "invalid_tv_batch_selection", "Invalid TV batch target selection")
			return
		}
	}
	result, err := s.runtime.TVBatch.ConfirmSelected(r.Context(), id, body.TargetIDs)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *server) getTVBatchJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok || !s.tvBatchAvailable(w) {
		return
	}
	id, ok := parseTVBatchJobID(w, r)
	if !ok {
		return
	}
	result, err := s.runtime.TVBatch.Result(r.Context(), id)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) retryTVBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok || !s.tvBatchAvailable(w) {
		return
	}
	id, ok := parseTVBatchJobID(w, r)
	if !ok {
		return
	}
	result, err := s.runtime.TVBatch.RetryFailed(r.Context(), id)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}

func (s *server) reviewTVBatchTarget(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok || !s.tvBatchAvailable(w) {
		return
	}
	jobID, ok := parseTVBatchJobID(w, r)
	if !ok {
		return
	}
	targetID, err := strconv.Atoi(r.PathValue("targetId"))
	if err != nil || targetID < 1 {
		writeError(w, http.StatusBadRequest, "invalid_tv_batch_target", "Invalid TV batch target id")
		return
	}
	result, err := s.runtime.TVBatch.Result(r.Context(), jobID)
	if err != nil {
		writeTVBatchError(w, err)
		return
	}
	for _, target := range result.Targets {
		if target.ID == targetID {
			writeJSON(w, http.StatusOK, map[string]any{"job": result.Job, "planId": result.PlanID, "target": target})
			return
		}
	}
	writeError(w, http.StatusNotFound, "tv_batch_target_not_found", "TV batch target not found")
}
