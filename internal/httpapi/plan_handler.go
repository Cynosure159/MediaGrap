package httpapi

import (
	"net/http"
	"time"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

func (s *server) getWritePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id := r.PathValue("id")
	plan, err := s.metadata.Plan(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "plan_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) applyWritePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id := r.PathValue("id")
	plan, err := s.metadata.ApplyBrowserPlan(r.Context(), id, s.library.Allowed, s.resolveTVWriteTarget)
	if err != nil {
		s.logger.Warn("NFO apply failed", "plan_id", id, "error", err)
		writeNFOError(w, err, plan)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		metadata.WritePlan
		Results []metadata.NFOResult `json:"results"`
	}{plan, []metadata.NFOResult{plan.Result()}})
}

func (s *server) retryWritePlanIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	plan, err := s.metadata.RetryWritePlanIndex(r.Context(), r.PathValue("id"))
	if err != nil {
		s.logger.Warn("NFO index refresh retry failed", "plan_id", r.PathValue("id"), "error", err)
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "index_refresh_failed", "message": "NFO was already written; the catalog index still needs updating"},
			"write": map[string]any{"metadataSaved": plan.MetadataSaved, "nfoWritten": plan.NFOWritten, "results": []metadata.NFOResult{plan.Result()}, "indexState": plan.IndexState, "indexError": plan.IndexError},
		})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		metadata.WritePlan
		Results []metadata.NFOResult `json:"results"`
	}{plan, []metadata.NFOResult{plan.Result()}})
}

func (s *server) getArtworkPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id := r.PathValue("id")
	plan, err := s.metadata.ArtworkPlan(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "plan_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) applyArtworkPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id := r.PathValue("id")
	plan, err := s.metadata.QueueArtwork(r.Context(), id, s.library.Allowed)
	if err != nil {
		s.logger.Warn("Artwork apply failed", "plan_id", id, "error", err)
		writeError(w, http.StatusConflict, "artwork_write_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) retryArtworkIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	plan, err := s.metadata.RetryArtworkIndex(r.Context(), r.PathValue("id"))
	if err != nil {
		s.logger.Warn("Artwork index refresh retry failed", "plan_id", r.PathValue("id"), "media_item_id", plan.MediaItemID, "error", err)
		writeError(w, http.StatusConflict, "index_refresh_failed", "Artwork was already written; the catalog index still needs updating")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) getTVArtworkPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	plan, err := s.metadata.TVArtworkPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "plan_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) applyTVArtworkPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	plan, err := s.metadata.QueueTVArtwork(r.Context(), r.PathValue("id"), s.library.Allowed)
	if err != nil {
		writeError(w, http.StatusConflict, "tv_artwork_write_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) retryTVArtworkIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	plan, err := s.metadata.RetryTVArtworkIndex(r.Context(), r.PathValue("id"))
	if err != nil {
		s.logger.Warn("TV artwork index refresh retry failed", "plan_id", r.PathValue("id"), "show_id", plan.ShowID, "error", err)
		plan.Retryable = plan.Retryable || (plan.IndexState == "pending" && (plan.State == "applied" || plan.State == "failed"))
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     map[string]string{"code": "index_refresh_failed", "message": "TV artwork was already written; the catalog index still needs updating"},
			"plan":      plan,
			"retryable": plan.Retryable,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		})
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
