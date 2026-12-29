package httpapi

import (
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

func (s *server) getMovieNFORaw(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, 400, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil || !s.library.Allowed(location.AbsolutePath) {
		writeError(w, 404, "media_not_found", "Media item not found")
		return
	}
	target, data, exists, err := s.metadata.ReadMovieNFO(location.AbsolutePath)
	writeRawNFO(w, filepath.Join(filepath.Dir(location.Item.RelativePath), filepath.Base(target)), data, exists, err)
}

func writeRawNFO(w http.ResponseWriter, relative string, data []byte, exists bool, err error) {
	if err != nil {
		writeError(w, 400, "nfo_read_failed", "Cannot read NFO. Check file type, permissions and the 1 MiB limit.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"targetPath": relative, "content": string(data), "exists": exists})
}

func writePreviewError(w http.ResponseWriter, err error) {
	if errors.Is(err, metadata.ErrSharedMovieNFO) {
		writeError(w, 409, "nfo_conflict", metadata.ErrSharedMovieNFO.Error())
		return
	}
	if errors.Is(err, metadata.ErrNFOAudit) {
		writeError(w, 500, "nfo_audit_failed", "Unable to record preview audit")
		return
	}
	writeError(w, http.StatusBadRequest, "write_preview_failed", err.Error())
}

func writeNFOError(w http.ResponseWriter, err error, plan metadata.WritePlan) {
	saved := plan.MetadataSaved
	var results []metadata.NFOResult
	var partial *metadata.SelectionWriteError
	if errors.As(err, &partial) {
		saved, results = true, partial.Results
	} else if plan.ID != "" {
		results = []metadata.NFOResult{plan.Result()}
	}
	status, code, message := http.StatusBadRequest, "metadata_save_failed", "Unable to save metadata"
	switch {
	case errors.Is(err, metadata.ErrNFOReview):
		status, code, message = 500, "nfo_needs_review", "Check the file and audit log before continuing"
	case errors.Is(err, metadata.ErrNFOAudit):
		status, code, message = 500, "nfo_audit_failed", "Unable to record NFO audit"
	case errors.Is(err, metadata.ErrNFOScopeChanged):
		status, code, message = 409, "nfo_scope_changed", metadata.ErrNFOScopeChanged.Error()
	case errors.Is(err, metadata.ErrNFOStale):
		status, code, message = 409, "nfo_stale", metadata.ErrNFOStale.Error()
		if partial == nil {
			message = err.Error()
		}
	case errors.Is(err, metadata.ErrReadOnly):
		code, message = "source_read_only", "The media source is read-only"
	case errors.Is(err, metadata.ErrTVNFOConflict):
		status, code, message = 409, "tv_nfo_conflict", err.Error()
	case errors.Is(err, metadata.ErrSharedMovieNFO):
		status, code, message = 409, "nfo_conflict", metadata.ErrSharedMovieNFO.Error()
	case errors.Is(err, metadata.ErrNFOConflict):
		status, code, message = 409, "nfo_conflict", metadata.ErrNFOConflict.Error()
	case errors.Is(err, metadata.ErrProvider):
		status, code, message = 502, "provider_unavailable", "The metadata provider request failed"
	case errors.Is(err, metadata.ErrNFOWrite):
		status, code, message = 409, "nfo_write_failed", "Metadata saved. NFO write failed"
	case saved:
		status, code, message = 409, "nfo_partial", "Metadata saved. Not all NFO files were written"
	}
	written := len(results) > 0
	for _, item := range results {
		written = written && item.NFOWritten
	}
	writeJSON(w, status, map[string]any{
		"error":     map[string]string{"code": code, "message": message},
		"write":     map[string]any{"metadataSaved": saved, "nfoWritten": written, "auditFailed": errors.Is(err, metadata.ErrNFOAudit), "results": results},
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}
