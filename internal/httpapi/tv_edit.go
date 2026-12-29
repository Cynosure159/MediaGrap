package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

type tvEditRequest struct {
	Kind         string  `json:"kind"`
	SeasonNumber *int    `json:"seasonNumber"`
	EpisodeID    *int64  `json:"episodeId"`
	Title        string  `json:"title"`
	Overview     *string `json:"overview"`
}

func (s *server) saveTVMetadata(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_tv_metadata", "Unable to read TV metadata")
		return
	}
	var marker struct {
		Kind *string `json:"kind"`
	}
	if err := json.Unmarshal(body, &marker); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_tv_metadata", "Invalid TV metadata")
		return
	}
	if marker.Kind == nil {
		if _, ok := s.requireSession(w, r, true); !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeError(w, http.StatusBadRequest, "invalid_show", "Invalid TV show id")
			return
		}
		if _, err := s.library.TVShow(r.Context(), id); err != nil {
			writeError(w, http.StatusNotFound, "show_not_found", "TV show not found")
			return
		}
		var record metadata.TVRecord
		if err := json.Unmarshal(body, &record); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_tv_metadata", "Invalid TV metadata")
			return
		}
		record.ShowID = id
		saved, err := s.metadata.SaveTV(r.Context(), record)
		if err != nil {
			writeError(w, http.StatusBadRequest, "tv_metadata_save_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	edit, input, ok := s.tvEditRequest(w, r, false)
	if !ok {
		return
	}
	const saveLibraryOnly = true
	if err := s.metadata.SaveTVEdit(r.Context(), edit, input, saveLibraryOnly); err != nil {
		s.logger.Warn("TV metadata save failed", "show_id", edit.ShowID, "kind", input.Kind, "media_item_id", input.MediaItemID, "error", err)
		writeError(w, http.StatusBadRequest, "tv_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, edit)
}

func (s *server) tvEditRequest(w http.ResponseWriter, r *http.Request, forWrite bool) (metadata.TVEdit, metadata.TVNFOInput, bool) {
	var edit metadata.TVEdit
	var input metadata.TVNFOInput
	if _, ok := s.requireSession(w, r, true); !ok {
		return edit, input, false
	}
	var body tvEditRequest
	if !decodeJSON(w, r, &body) {
		return edit, input, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 || strings.TrimSpace(body.Title) == "" || body.Overview == nil {
		writeError(w, http.StatusBadRequest, "invalid_tv_edit", "A show, title and overview are required")
		return edit, input, false
	}
	edit = metadata.TVEdit{ShowID: id, Kind: body.Kind, Title: strings.TrimSpace(body.Title), Overview: strings.TrimSpace(*body.Overview)}
	validScope := body.Kind == "show" && body.SeasonNumber == nil && body.EpisodeID == nil ||
		body.Kind == "season" && body.SeasonNumber != nil && body.EpisodeID == nil ||
		body.Kind == "episode" && body.SeasonNumber != nil && body.EpisodeID != nil
	if !validScope {
		writeError(w, http.StatusBadRequest, "invalid_tv_scope", "Invalid TV edit scope")
		return edit, input, false
	}
	if body.SeasonNumber != nil {
		edit.SeasonNumber = *body.SeasonNumber
	}
	if body.EpisodeID != nil {
		edit.EpisodeID = *body.EpisodeID
	}
	input, err = s.tvEditTarget(r.Context(), edit, forWrite)
	if err != nil {
		s.logger.Warn("TV edit target unavailable", "show_id", id, "kind", edit.Kind, "for_write", forWrite, "error", err)
		writeError(w, http.StatusConflict, "tv_target_unavailable", err.Error())
		return edit, input, false
	}
	edit.EpisodeNumber = input.EpisodeNumber
	return edit, input, true
}

func (s *server) tvEditTarget(ctx context.Context, edit metadata.TVEdit, forWrite bool) (metadata.TVNFOInput, error) {
	var target metadata.TVNFOInput
	detail, err := s.library.TVShow(ctx, edit.ShowID)
	if err != nil || len(detail.Episodes) == 0 {
		return target, errors.New("TV show is unavailable")
	}
	if forWrite && !detail.Writable {
		return target, errors.New("the media source is read-only")
	}
	root, err := s.tvSourceRoot(ctx, detail.Show.SourceID)
	if err != nil {
		return target, errors.New("TV source not found")
	}
	inputs := tvNFOInputs(root, detail)
	for _, input := range inputs {
		if input.Kind == edit.Kind && input.SeasonNumber == edit.SeasonNumber &&
			(edit.Kind != "episode" || input.MediaItemID == edit.EpisodeID) {
			target = input
			break
		}
	}
	if target.MediaItemID == 0 || !s.library.Allowed(target.TargetPath) {
		return target, errors.New("TV selection is no longer available")
	}
	if edit.Kind == "episode" {
		for _, episode := range detail.Episodes {
			if episode.ID != edit.EpisodeID && episode.SeasonNumber == edit.SeasonNumber && episode.EpisodeStart == target.EpisodeNumber {
				return target, errors.New("multiple media files share this episode's metadata. Resolve the duplicate before editing")
			}
		}
	}
	if forWrite && target.Shared {
		if target.Kind == "season" {
			return target, metadata.ErrSharedSeasonNFO
		}
		return target, errors.New("other TV entries share this NFO target")
	}
	// Saving a draft only changes the indexed database record. Keep it
	// available while the source is offline and defer filesystem validation to
	// the explicit preview/write path.
	if !forWrite {
		return target, nil
	}
	source, err := s.library.OpenTVJobRoot(root)
	if err != nil {
		return target, errors.New("TV source is unavailable")
	}
	defer source.Close()
	for _, episode := range detail.Episodes {
		if episode.ID == target.MediaItemID {
			info, err := source.Lstat(episode.RelativePath)
			if err != nil || !info.Mode().IsRegular() {
				return target, errors.New("TV media file is unavailable")
			}
			break
		}
	}
	parent, err := filepath.Rel(root, filepath.Dir(target.TargetPath))
	if err != nil || !filepath.IsLocal(parent) {
		return target, errors.New("invalid TV NFO directory")
	}
	info, err := source.Lstat(parent)
	if err != nil || !info.IsDir() {
		return target, errors.New("TV NFO directory is unavailable")
	}
	return target, nil
}

func (s *server) previewTVNFOPlans(w http.ResponseWriter, r *http.Request) {
	edit, input, ok := s.tvEditRequest(w, r, true)
	if !ok {
		return
	}
	plans, err := s.metadata.PreviewTVEdit(r.Context(), edit, input)
	if err != nil {
		s.logger.Warn("TV NFO preview failed", "show_id", edit.ShowID, "media_item_id", input.MediaItemID, "kind", edit.Kind, "error", err)
		writePreviewError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": plans})
}

func (s *server) resolveTVWriteTarget(ctx context.Context, edit metadata.TVEdit) (metadata.TVNFOInput, error) {
	return s.tvEditTarget(ctx, edit, true)
}
