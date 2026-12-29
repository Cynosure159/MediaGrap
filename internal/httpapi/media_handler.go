package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
)

type metadataRequest struct {
	metadata.Record
	CandidateID string `json:"candidateId"`
}

type artworkPlanRequest struct {
	metadata.Record
	Selections []metadata.ArtworkSelection `json:"selections"`
}

type namingPreviewRequest struct {
	Pattern string `json:"pattern"`
}

type mediaVersionFilterRequest struct {
	Name                    string `json:"name"`
	HasChineseAudio         bool   `json:"hasChineseAudio"`
	MissingChineseSubtitles bool   `json:"missingChineseSubtitles"`
}

func (s *server) listMedia(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := s.library.ListMedia(r.Context(), r.URL.Query().Get("q"), page, size, library.CatalogOptions{Filter: r.URL.Query().Get("filter"), Sort: r.URL.Query().Get("sort")})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to list media")
		return
	}
	for index := range result.Items {
		if result.Items[index].Title == "" {
			location, locationErr := s.library.LocateMedia(r.Context(), result.Items[index].ID)
			if locationErr == nil {
				if hydrateErr := s.metadata.HydrateExistingNFO(r.Context(), result.Items[index].ID, location.AbsolutePath); hydrateErr == nil {
					if record, recordErr := s.metadata.Record(r.Context(), result.Items[index].ID); recordErr == nil {
						result.Items[index].Title = record.Title
						result.Items[index].Year = record.Year
						if record.PosterURL != "" {
							result.Items[index].PosterURL = record.PosterURL
						}
					}
				}
			}
		}
		result.Items[index].LocalPoster = hasLocalArtwork(result.Items[index], "poster")
		if result.Items[index].LocalPoster {
			result.Items[index].PosterURL = mediaLocalArtworkURL(result.Items[index].ID, "poster")
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) getMedia(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	location.Item.LocalPoster = hasLocalArtwork(location.Item, "poster")
	if location.Item.LocalPoster {
		location.Item.PosterURL = mediaLocalArtworkURL(id, "poster")
	}
	record, err := s.metadata.Record(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load metadata")
		return
	}
	origin := "draft"
	warning := ""
	if record.Title == "" {
		hydrateErr := s.metadata.HydrateExistingNFO(r.Context(), id, location.AbsolutePath)
		_, mediaStatErr := os.Stat(location.AbsolutePath)
		sourceUnavailable := mediaStatErr != nil
		switch {
		case sourceUnavailable && (hydrateErr == nil || errors.Is(hydrateErr, metadata.ErrExistingNFO)):
			record = mergeIndexedMetadata(record, location.Item)
			warning = "source_unavailable"
			s.logger.Warn("movie detail falling back to indexed data", "media_item_id", id, "code", warning)
		case errors.Is(hydrateErr, metadata.ErrExistingNFO):
			// A readable media target with rejected XML is a real sidecar problem.
			// Do not expose paths or raw XML/parser content in responses or logs.
			warning = "invalid_nfo"
			s.logger.Warn("movie detail falling back to indexed data", "media_item_id", id, "code", warning)
		case hydrateErr != nil:
			writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load metadata")
			return
		}
		if warning != "source_unavailable" {
			record, err = s.metadata.Record(r.Context(), id)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load metadata")
				return
			}
			if record.Title != "" {
				origin = "nfo"
			} else {
				origin = "empty"
			}
		} else {
			origin = "indexed"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"item":            location.Item,
		"metadata":        record,
		"metadataOrigin":  origin,
		"metadataWarning": warning,
		"writable":        location.Writable,
		"writeBlocked":    location.WriteBlocked,
	})
}

func indexedMetadata(item library.MediaItem) metadata.Record {
	return metadata.Record{
		MediaItemID:  item.ID,
		Title:        item.TitleHint,
		Year:         item.YearHint,
		Genres:       []string{},
		Directors:    []string{},
		Writers:      []string{},
		Studios:      []string{},
		Cast:         []metadata.Person{},
		LockedFields: []string{},
	}
}

func mergeIndexedMetadata(record metadata.Record, item library.MediaItem) metadata.Record {
	if record.MediaItemID == 0 {
		record.MediaItemID = item.ID
	}
	if strings.TrimSpace(record.Title) == "" {
		record.Title = item.TitleHint
	}
	if record.Year == nil {
		record.Year = item.YearHint
	}
	return record
}

func (s *server) getMediaInspection(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	inspection, err := s.library.InspectMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	writeJSON(w, http.StatusOK, inspection)
}

func (s *server) getMediaVersionGroup(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, false)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	var filter *library.MediaVersionFilter
	if rawID := strings.TrimSpace(r.URL.Query().Get("filterId")); rawID != "" {
		filterID, parseErr := strconv.ParseInt(rawID, 10, 64)
		if parseErr != nil || filterID < 1 {
			writeError(w, http.StatusBadRequest, "invalid_filter", "Invalid saved filter")
			return
		}
		saved, filterErr := s.library.GetMediaVersionFilter(r.Context(), session.User.ID, filterID)
		if filterErr != nil {
			writeError(w, http.StatusNotFound, "filter_not_found", "Saved filter not found")
			return
		}
		filter = &saved
	} else {
		switch strings.TrimSpace(r.URL.Query().Get("filter")) {
		case "", "all":
		case "has_chinese_audio":
			filter = &library.MediaVersionFilter{HasChineseAudio: true}
		case "missing_chinese_subtitles":
			filter = &library.MediaVersionFilter{MissingChineseSubtitles: true}
		default:
			writeError(w, http.StatusBadRequest, "invalid_filter", "Unknown version filter")
			return
		}
	}
	group, err := s.library.GetMediaVersionGroup(r.Context(), id, filter)
	if errors.Is(err, library.ErrMediaVersionUnconfirmed) {
		writeError(w, http.StatusConflict, "media_unconfirmed", "Confirm a provider match before comparing versions")
		return
	}
	if err != nil && strings.Contains(err.Error(), "media item not found") {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to compare media versions")
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (s *server) listMediaVersionFilters(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, false)
	if !ok {
		return
	}
	filters, err := s.library.ListMediaVersionFilters(r.Context(), session.User.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load saved version filters")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": filters})
}

func (s *server) saveMediaVersionFilter(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, true)
	if !ok {
		return
	}
	var body mediaVersionFilterRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	filter, err := s.library.SaveMediaVersionFilter(r.Context(), session.User.ID, library.MediaVersionFilter{
		Name: body.Name, HasChineseAudio: body.HasChineseAudio, MissingChineseSubtitles: body.MissingChineseSubtitles,
	})
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "already exists") {
			status = http.StatusConflict
		}
		writeError(w, status, "invalid_filter", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, filter)
}

func (s *server) deleteMediaVersionFilter(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireSession(w, r, true)
	if !ok {
		return
	}
	filterID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || filterID < 1 {
		writeError(w, http.StatusBadRequest, "invalid_filter", "Invalid saved filter")
		return
	}
	if err := s.library.DeleteMediaVersionFilter(r.Context(), session.User.ID, filterID); errors.Is(err, library.ErrMediaVersionFilterNotFound) {
		writeError(w, http.StatusNotFound, "filter_not_found", "Saved filter not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to delete saved version filter")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) previewMediaNaming(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	var body namingPreviewRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	record, err := s.metadata.Record(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load metadata")
		return
	}
	title := record.Title
	if title == "" {
		title = location.Item.TitleHint
	}
	year := record.Year
	if year == nil {
		year = location.Item.YearHint
	}
	preview, err := s.library.PreviewNaming(r.Context(), id, body.Pattern, library.NamingValues{Title: title, OriginalTitle: record.OriginalTitle, Year: year})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_naming_pattern", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func mediaLocalArtworkURL(mediaID int64, kind string) string {
	return "/api/v1/media/" + strconv.FormatInt(mediaID, 10) + "/local-artwork/" + kind
}

func hasLocalArtwork(item library.MediaItem, kind string) bool {
	return library.HasLocalArtwork(item.Sidecars, kind)
}

func (s *server) getMediaLocalArtwork(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	kind := r.PathValue("kind")
	if kind != "poster" && kind != "fanart" {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	var target string
	for _, asset := range location.Item.Sidecars {
		candidate := filepath.Join(filepath.Dir(location.AbsolutePath), filepath.Base(asset.RelativePath))
		candidateItem := location.Item
		candidateItem.Sidecars = []library.Sidecar{asset}
		if hasLocalArtwork(candidateItem, kind) {
			target = candidate
			break
		}
	}
	if target == "" || !s.library.Allowed(target) {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	file, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	defer file.Close()
	if contentType := mime.TypeByExtension(filepath.Ext(target)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
}

// getMediaArtwork serves one discovered local image by an opaque asset ID.
// The ID must match a sidecar belonging to the requested media item, so callers
// cannot turn this endpoint into arbitrary filesystem access.
func (s *server) getMediaArtwork(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	relative, decodeErr := base64.RawURLEncoding.DecodeString(r.PathValue("asset"))
	if decodeErr != nil {
		writeError(w, http.StatusBadRequest, "invalid_artwork", "Invalid artwork asset")
		return
	}
	assetPath := string(relative)
	found := false
	for _, sidecar := range location.Item.Sidecars {
		if sidecar.Kind == "image" && sidecar.RelativePath == assetPath {
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	target := filepath.Join(filepath.Dir(location.AbsolutePath), filepath.Base(assetPath))
	if !s.library.Allowed(target) {
		writeError(w, http.StatusForbidden, "invalid_artwork", "Invalid artwork asset")
		return
	}
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	file, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusNotFound, "artwork_not_found", "Artwork not found")
		return
	}
	defer file.Close()
	if contentType := mime.TypeByExtension(filepath.Ext(target)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
}

func (s *server) getMediaCandidates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	year := location.Item.YearHint
	origin := "explicit"
	if query == "" {
		query, year, origin = s.library.MetadataSearchHint(location.Item)
	}
	s.logger.Info("TMDb movie search started", "media_item_id", id, "query_length", len([]rune(query)), "year", year, "query_origin", origin)
	candidates, err := s.metadata.Search(r.Context(), query, year)
	if err != nil {
		s.logger.Warn("TMDb movie search failed", "media_item_id", id, "error", err)
		writeError(w, http.StatusBadRequest, "provider_unavailable", err.Error())
		return
	}
	s.logger.Info("TMDb movie search completed", "media_item_id", id, "candidate_count", len(candidates))
	writeJSON(w, http.StatusOK, map[string]any{"items": candidates})
}

func (s *server) selectMediaCandidate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	var body metadataRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	if !location.Writable {
		writeNFOError(w, metadata.ErrReadOnly, metadata.WritePlan{})
		return
	}
	record, err := s.metadata.SelectAndWrite(r.Context(), id, body.CandidateID, location.AbsolutePath, location.Writable, s.library.Allowed)
	if err != nil {
		writeNFOError(w, err, metadata.WritePlan{})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		metadata.MovieSelection
		MetadataSaved bool `json:"metadataSaved"`
		NFOWritten    bool `json:"nfoWritten"`
	}{record, true, true})
}

func (s *server) saveMediaMetadata(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	var body metadataRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	body.MediaItemID = id
	record, err := s.metadata.Save(r.Context(), body.Record)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_metadata", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *server) previewMediaWritePlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	var body metadataRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	body.MediaItemID = id
	if !s.library.Allowed(location.AbsolutePath) {
		writeError(w, 409, "nfo_conflict", "Movie directory is unavailable")
		return
	}
	plan, err := s.metadata.Preview(r.Context(), body.Record, location.AbsolutePath, location.Writable)
	if err != nil {
		s.logger.Warn("Movie NFO preview failed", "media_item_id", id, "audit_failed", errors.Is(err, metadata.ErrNFOAudit))
		writePreviewError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) previewMediaArtworkPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	location, err := s.library.LocateMedia(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "media_not_found", "Media item not found")
		return
	}
	var body artworkPlanRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	body.MediaItemID = id
	var plan metadata.ArtworkPlan
	if len(body.Selections) > 0 {
		plan, err = s.metadata.PreviewArtworkSelection(r.Context(), id, body.Selections, location.AbsolutePath, location.Writable)
	} else {
		plan, err = s.metadata.PreviewArtwork(r.Context(), body.Record, location.AbsolutePath, location.Writable)
	}
	if err != nil {
		s.logger.Warn("Artwork preview failed", "media_item_id", id, "error", err)
		writeError(w, http.StatusBadRequest, "artwork_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) getMediaArtworkCandidates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	items, err := s.metadata.CachedArtworkCandidates(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "artwork_candidates_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) scrapeMediaArtworkCandidates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	items, err := s.metadata.ArtworkCandidates(r.Context(), id)
	if err != nil {
		s.logger.Warn("Artwork candidates scrape failed", "media_item_id", id, "error", err)
		writeError(w, http.StatusBadRequest, "artwork_candidates_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) getMediaArtworkPreview(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_media", "Invalid media id")
		return
	}
	preview, err := s.metadata.OpenArtworkPreview(r.Context(), id, r.PathValue("candidate"))
	if err != nil {
		s.logger.Warn("Artwork preview proxy failed", "media_item_id", id, "error", err)
		writeError(w, http.StatusBadGateway, "artwork_preview_failed", err.Error())
		return
	}
	defer preview.Body.Close()
	w.Header().Set("Content-Type", preview.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if preview.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(preview.ContentLength, 10))
	}
	_, _ = io.Copy(w, preview.Body)
}

func (s *server) deleteMedia(w http.ResponseWriter, r *http.Request) {
	s.deleteCatalog(w, r, s.library.DeleteMediaItem)
}

func (s *server) deleteCatalog(w http.ResponseWriter, r *http.Request, remove func(context.Context, int64) error) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid catalog id")
		return
	}
	if err := remove(r.Context(), id); err != nil {
		if errors.Is(err, library.ErrCatalogItemNotFound) {
			writeError(w, http.StatusNotFound, "catalog_not_found", "Catalog item not found")
			return
		}
		s.logger.Error("Catalog removal failed", "id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to remove catalog item")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}
