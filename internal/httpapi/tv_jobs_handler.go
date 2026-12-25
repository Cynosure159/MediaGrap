package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

func (s *server) tvJobRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/tv/shows/{id}/seasons/{season}/scrape-jobs", s.enqueueTVSeasonJob)
	mux.HandleFunc("GET /api/v1/tv/shows/{id}/seasons/{season}/scrape-jobs", s.listTVSeasonJobs)
	mux.HandleFunc("GET /api/v1/tv/scrape-jobs/{jobId}", s.getTVSeasonJob)
	mux.HandleFunc("POST /api/v1/tv/scrape-jobs/{jobId}/retry-failed", s.retryTVSeasonJob)
}
func (s *server) tvJobsAvailable(w http.ResponseWriter) bool {
	if s.runtime.TVJobs == nil {
		writeError(w, http.StatusServiceUnavailable, "tv_jobs_unavailable", "TV season jobs unavailable")
		return false
	}
	return true
}
func tvJobScope(w http.ResponseWriter, r *http.Request) (int64, int, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	season, e := strconv.Atoi(r.PathValue("season"))
	if err != nil || e != nil || id < 1 || season < 0 {
		writeError(w, http.StatusBadRequest, "invalid_tv_scope", "Invalid show or season")
		return 0, 0, false
	}
	return id, season, true
}
func tvJobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("jobId"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_job", "Invalid job id")
		return 0, false
	}
	return id, true
}
func writeTVJobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, metadata.ErrTVJobNotFound):
		writeError(w, http.StatusNotFound, "tv_job_not_found", err.Error())
	case errors.Is(err, metadata.ErrTVEnqueueChanged):
		writeError(w, http.StatusConflict, "tv_enqueue_changed", err.Error())
	case errors.Is(err, metadata.ErrSharedSeasonNFO):
		writeError(w, http.StatusConflict, "tv_job_conflict", metadata.ErrSharedSeasonNFO.Error())
	case errors.Is(err, metadata.ErrTVJobConflict):
		writeError(w, http.StatusConflict, "tv_job_conflict", err.Error())
	case errors.Is(err, metadata.ErrTVJobLimit):
		writeError(w, http.StatusBadRequest, "tv_job_target_limit", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "tv_job_failed", "Unable to complete TV season job request")
	}
}
func (s *server) enqueueTVSeasonJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	if !s.tvJobsAvailable(w) {
		return
	}
	id, season, ok := tvJobScope(w, r)
	if !ok {
		return
	}
	var body struct {
		Operation string `json:"operation"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Operation != "scrape_and_write_nfo" {
		writeError(w, http.StatusBadRequest, "invalid_operation", "operation must be scrape_and_write_nfo")
		return
	}
	result, err := s.runtime.TVJobs.Enqueue(r.Context(), id, season)
	if err != nil {
		writeTVJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}
func (s *server) listTVSeasonJobs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	if !s.tvJobsAvailable(w) {
		return
	}
	id, season, ok := tvJobScope(w, r)
	if !ok {
		return
	}
	items, err := s.runtime.TVJobs.List(r.Context(), id, season)
	if err != nil {
		writeTVJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (s *server) getTVSeasonJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	if !s.tvJobsAvailable(w) {
		return
	}
	id, ok := tvJobID(w, r)
	if !ok {
		return
	}
	result, err := s.runtime.TVJobs.Result(r.Context(), id)
	if err != nil {
		writeTVJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func (s *server) retryTVSeasonJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	if !s.tvJobsAvailable(w) {
		return
	}
	id, ok := tvJobID(w, r)
	if !ok {
		return
	}
	result, err := s.runtime.TVJobs.RetryFailed(r.Context(), id)
	if err != nil {
		writeTVJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, result)
}
