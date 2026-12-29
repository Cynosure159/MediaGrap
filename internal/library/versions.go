package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ErrMediaVersionUnconfirmed is returned when a movie has no saved provider
// identity. Files are grouped only after a match has been persisted.
var ErrMediaVersionUnconfirmed = errors.New("media item has no confirmed work id")

var ErrMediaVersionFilterNotFound = errors.New("media version filter not found")

// MediaVersionTrack is a normalized audio or subtitle stream. A track with an
// unknown language is kept in the response so a missing tag is never mistaken
// for a confirmed language.
type MediaVersionTrack struct {
	Source         string `json:"source"`
	Path           string `json:"path,omitempty"`
	Language       string `json:"language"`
	LanguageStatus string `json:"languageStatus"`
	Codec          string `json:"codec,omitempty"`
	Title          string `json:"title,omitempty"`
}

type MediaVersionTechnical struct {
	SizeBytes      int64               `json:"sizeBytes"`
	Resolution     string              `json:"resolution"`
	Width          int                 `json:"width"`
	Height         int                 `json:"height"`
	HDR            string              `json:"hdr"`
	ProbeStatus    string              `json:"probeStatus"`
	AudioStatus    string              `json:"audioStatus"`
	SubtitleStatus string              `json:"subtitleStatus"`
	Audio          []MediaVersionTrack `json:"audio"`
	Subtitles      []MediaVersionTrack `json:"subtitles"`
}

type MediaVersion struct {
	ID             int64                 `json:"id"`
	SourceID       int64                 `json:"sourceId"`
	SourceName     string                `json:"sourceName"`
	SourceRootPath string                `json:"sourceRootPath"`
	RelativePath   string                `json:"relativePath"`
	FileSize       int64                 `json:"fileSize"`
	ModifiedAt     string                `json:"modifiedAt"`
	Sidecars       []Sidecar             `json:"sidecars"`
	Inspection     MediaInspection       `json:"inspection"`
	Technical      MediaVersionTechnical `json:"technical"`
	DuplicateWith  []int64               `json:"duplicateWith"`
}

type MediaVersionDuplicateReport struct {
	MediaItemID      int64  `json:"mediaItemId"`
	OtherMediaItemID int64  `json:"otherMediaItemId"`
	Reason           string `json:"reason"`
}

type MediaVersionFilter struct {
	ID                      int64  `json:"id"`
	Name                    string `json:"name"`
	HasChineseAudio         bool   `json:"hasChineseAudio"`
	MissingChineseSubtitles bool   `json:"missingChineseSubtitles"`
}

type MediaVersionGroup struct {
	Provider           string                        `json:"provider"`
	ProviderID         string                        `json:"providerId"`
	Title              string                        `json:"title"`
	OriginalTitle      string                        `json:"originalTitle"`
	Year               *int                          `json:"year"`
	Versions           []MediaVersion                `json:"versions"`
	MatchingVersionIDs []int64                       `json:"matchingVersionIds"`
	DuplicateReports   []MediaVersionDuplicateReport `json:"duplicateReports"`
	AppliedFilter      *MediaVersionFilter           `json:"appliedFilter,omitempty"`
}

// GetMediaVersionGroup loads every available movie file carrying the selected
// item's confirmed provider ID. Each version is inspected independently, so a
// cache hit for one file never supplies another file's streams or sidecars.
func (s *Service) GetMediaVersionGroup(ctx context.Context, mediaID int64, filter *MediaVersionFilter) (MediaVersionGroup, error) {
	var selected struct {
		provider, providerID, title, originalTitle string
		year                                       sql.NullInt64
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(mm.provider,''), COALESCE(mm.provider_id,''),
		       COALESCE(mm.title,''), COALESCE(mm.original_title,''), mm.year
		FROM media_items m
		LEFT JOIN media_metadata mm ON mm.media_item_id=m.id
		WHERE m.id=? AND m.missing=0
		  AND NOT EXISTS(SELECT 1 FROM tv_episodes e WHERE e.media_item_id=m.id)`, mediaID).
		Scan(&selected.provider, &selected.providerID, &selected.title, &selected.originalTitle, &selected.year)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaVersionGroup{}, errors.New("media item not found")
	}
	if err != nil {
		return MediaVersionGroup{}, err
	}
	selected.providerID = strings.TrimSpace(selected.providerID)
	if selected.providerID == "" {
		return MediaVersionGroup{}, ErrMediaVersionUnconfirmed
	}

	type versionCandidate struct {
		item           MediaItem
		sourceName     string
		sourceRootPath string
	}
	candidates, err := func() ([]versionCandidate, error) {
		rows, err := s.db.QueryContext(ctx, `
			SELECT m.id, m.source_id, s.name, s.root_path, m.relative_path, m.title_hint, m.year_hint,
			       m.file_size, m.modified_at, COALESCE(mm.title,''),
			       COALESCE(mm.poster_url,''), mm.year
			FROM media_items m
			JOIN sources s ON s.id=m.source_id
			JOIN media_metadata mm ON mm.media_item_id=m.id
			WHERE m.missing=0 AND mm.provider_id=?
			  AND NOT EXISTS(SELECT 1 FROM tv_episodes e WHERE e.media_item_id=m.id)
			ORDER BY m.relative_path COLLATE NOCASE, m.id`, selected.providerID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		candidates := make([]versionCandidate, 0)
		for rows.Next() {
			var candidate versionCandidate
			var yearHint, metadataYear sql.NullInt64
			if err := rows.Scan(&candidate.item.ID, &candidate.item.SourceID, &candidate.sourceName, &candidate.sourceRootPath,
				&candidate.item.RelativePath, &candidate.item.TitleHint, &yearHint, &candidate.item.FileSize,
				&candidate.item.ModifiedAt, &candidate.item.Title, &candidate.item.PosterURL, &metadataYear); err != nil {
				return nil, err
			}
			if yearHint.Valid {
				value := int(yearHint.Int64)
				candidate.item.YearHint = &value
			}
			if metadataYear.Valid {
				value := int(metadataYear.Int64)
				candidate.item.Year = &value
			}
			candidates = append(candidates, candidate)
		}
		return candidates, rows.Err()
	}()
	if err != nil {
		return MediaVersionGroup{}, err
	}

	versions := make([]MediaVersion, 0, len(candidates))
	for _, candidate := range candidates {
		item := candidate.item
		inspection, inspectErr := s.InspectMedia(ctx, item.ID)
		if inspectErr != nil {
			if errors.Is(inspectErr, context.Canceled) || errors.Is(inspectErr, context.DeadlineExceeded) {
				return MediaVersionGroup{}, inspectErr
			}
			// Keep the version visible with an explicit unknown/unprobed state.
			// A path that became unavailable must not hide a confirmed sibling.
			inspection = unavailableInspection()
			s.logger.Warn("media version inspection unavailable", "media_item_id", item.ID, "error", inspectErr)
		}
		item.Sidecars = versionSidecars(inspection.Files)
		version := MediaVersion{
			ID: item.ID, SourceID: item.SourceID, SourceName: candidate.sourceName,
			SourceRootPath: candidate.sourceRootPath, RelativePath: item.RelativePath,
			FileSize: item.FileSize, ModifiedAt: item.ModifiedAt, Sidecars: item.Sidecars, Inspection: inspection,
			Technical: summarizeMediaVersion(item, inspection), DuplicateWith: []int64{},
		}
		versions = append(versions, version)
	}
	if len(versions) == 0 {
		return MediaVersionGroup{}, errors.New("media item not found")
	}

	group := MediaVersionGroup{
		Provider: selected.provider, ProviderID: selected.providerID,
		Title: selected.title, OriginalTitle: selected.originalTitle,
		Versions: versions, MatchingVersionIDs: make([]int64, 0, len(versions)),
		DuplicateReports: []MediaVersionDuplicateReport{},
	}
	if selected.year.Valid {
		value := int(selected.year.Int64)
		group.Year = &value
	}
	group.DuplicateReports = markVersionDuplicates(group.Versions)
	if filter != nil {
		copy := *filter
		group.AppliedFilter = &copy
	}
	for _, version := range group.Versions {
		if filter == nil || mediaVersionMatchesFilter(version, *filter) {
			group.MatchingVersionIDs = append(group.MatchingVersionIDs, version.ID)
		}
	}
	return group, nil
}

func unavailableInspection() MediaInspection {
	return MediaInspection{
		ProbeStatus: "unavailable", ProbeError: "inspection unavailable",
		Video: []VideoStream{}, Audio: []AudioStream{}, Subtitles: []SubtitleStream{},
		Files: []FileAuditEntry{}, SupplementalFiles: []FileAuditEntry{},
	}
}

func versionSidecars(files []FileAuditEntry) []Sidecar {
	result := make([]Sidecar, 0, len(files))
	for _, file := range files {
		if file.Kind == "video" {
			continue
		}
		result = append(result, Sidecar{RelativePath: file.RelativePath, Kind: file.Kind})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].RelativePath < result[j].RelativePath })
	return result
}

func summarizeMediaVersion(item MediaItem, inspection MediaInspection) MediaVersionTechnical {
	technical := MediaVersionTechnical{
		SizeBytes: item.FileSize, ProbeStatus: inspection.ProbeStatus,
		Resolution: "unknown", HDR: "unknown", Audio: []MediaVersionTrack{}, Subtitles: []MediaVersionTrack{},
	}
	if inspection.ProbeStatus == "ready" {
		technical.AudioStatus = "ready"
		technical.SubtitleStatus = "ready"
		if len(inspection.Video) > 0 {
			technical.HDR = "SDR"
		}
	} else {
		technical.AudioStatus = "unprobed"
		technical.SubtitleStatus = "unprobed"
	}
	for _, stream := range inspection.Video {
		if stream.Width*stream.Height > technical.Width*technical.Height {
			technical.Width, technical.Height = stream.Width, stream.Height
			technical.Resolution = resolutionLabel(stream.Width, stream.Height)
		}
		if technical.HDR == "SDR" && strings.TrimSpace(stream.HDR) != "" {
			technical.HDR = stream.HDR
		}
	}
	if technical.Width == 0 || technical.Height == 0 {
		technical.Resolution = "unknown"
	}
	if inspection.ProbeStatus != "ready" {
		technical.HDR = "unknown"
	}
	for _, stream := range inspection.Audio {
		language, status := normalizedTrackLanguage(stream.Language, inspection.ProbeStatus)
		technical.Audio = append(technical.Audio, MediaVersionTrack{Source: "embedded", Language: language, LanguageStatus: status, Codec: stream.Codec, Title: stream.Title})
	}
	for _, stream := range inspection.Subtitles {
		language, status := normalizedTrackLanguage(stream.Language, inspection.ProbeStatus)
		technical.Subtitles = append(technical.Subtitles, MediaVersionTrack{Source: "embedded", Language: language, LanguageStatus: status, Codec: stream.Codec, Title: stream.Title})
	}
	for _, file := range inspection.Files {
		if file.Kind != "audio" && file.Kind != "subtitle" {
			continue
		}
		if !file.Valid {
			continue
		}
		language, status := filenameTrackLanguage(file.RelativePath)
		track := MediaVersionTrack{Source: "external", Path: file.RelativePath, Language: language, LanguageStatus: status}
		if file.Kind == "audio" {
			technical.Audio = append(technical.Audio, track)
		} else {
			technical.Subtitles = append(technical.Subtitles, track)
		}
	}
	return technical
}

func normalizedTrackLanguage(value, probeStatus string) (string, string) {
	value = strings.ToLower(strings.TrimSpace(value))
	if probeStatus != "ready" {
		return "unknown", "unprobed"
	}
	if isUnknownLanguage(value) {
		return "unknown", "unknown"
	}
	if isChineseLanguage(value) {
		return "zh", "known"
	}
	return value, "known"
}

func filenameTrackLanguage(path string) (string, string) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	parts := strings.FieldsFunc(strings.ToLower(base), func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == ' ' || r == '[' || r == ']' || unicode.IsSpace(r)
	})
	for _, part := range parts {
		if isChineseLanguage(part) {
			return "zh", "known"
		}
		if isCommonTrackLanguage(part) {
			return part, "known"
		}
	}
	return "unknown", "unknown"
}

func isChineseLanguage(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if separator := strings.IndexAny(value, "-_"); separator > 0 {
		value = value[:separator]
	}
	switch value {
	case "zh", "zho", "chi", "cmn", "yue", "cn", "chs", "cht", "sc", "tc", "zhhans", "zhhant", "hans", "hant":
		return true
	default:
		return false
	}
}

func isUnknownLanguage(value string) bool {
	switch value {
	case "", "und", "unknown", "unk", "none", "n/a":
		return true
	default:
		return false
	}
}

func isCommonTrackLanguage(value string) bool {
	switch value {
	case "en", "eng", "ja", "jpn", "ko", "kor", "fr", "fra", "de", "deu", "es", "spa", "it", "ita", "pt", "por", "ru", "rus", "ar", "ara":
		return true
	default:
		return false
	}
}

func mediaVersionMatchesFilter(version MediaVersion, filter MediaVersionFilter) bool {
	if filter.HasChineseAudio && !hasChineseTrack(version.Technical.Audio) {
		return false
	}
	if filter.MissingChineseSubtitles && hasChineseTrack(version.Technical.Subtitles) {
		return false
	}
	return true
}

func hasChineseTrack(tracks []MediaVersionTrack) bool {
	for _, track := range tracks {
		if track.LanguageStatus == "known" && isChineseLanguage(track.Language) {
			return true
		}
	}
	return false
}

func markVersionDuplicates(versions []MediaVersion) []MediaVersionDuplicateReport {
	result := make([]MediaVersionDuplicateReport, 0)
	for i := range versions {
		left, leftOK := versionSignature(versions[i])
		if !leftOK {
			continue
		}
		for j := i + 1; j < len(versions); j++ {
			right, rightOK := versionSignature(versions[j])
			if !rightOK || left != right {
				continue
			}
			versions[i].DuplicateWith = append(versions[i].DuplicateWith, versions[j].ID)
			versions[j].DuplicateWith = append(versions[j].DuplicateWith, versions[i].ID)
			result = append(result, MediaVersionDuplicateReport{MediaItemID: versions[i].ID, OtherMediaItemID: versions[j].ID, Reason: "matching size, duration and video dimensions"})
		}
	}
	return result
}

func versionSignature(version MediaVersion) (string, bool) {
	if version.Inspection.ProbeStatus != "ready" || len(version.Inspection.Video) == 0 {
		return "", false
	}
	width, height := 0, 0
	for _, stream := range version.Inspection.Video {
		if stream.Width*stream.Height > width*height {
			width, height = stream.Width, stream.Height
		}
	}
	if width == 0 || height == 0 {
		return "", false
	}
	return fmt.Sprintf("%d|%dx%d|%s", version.FileSize, width, height, strconv.FormatFloat(version.Inspection.Format.DurationSeconds, 'f', 1, 64)), true
}

func (s *Service) ListMediaVersionFilters(ctx context.Context, userID int64) ([]MediaVersionFilter, error) {
	if userID <= 0 {
		return nil, errors.New("user id is required")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,has_chinese_audio,missing_chinese_subtitles FROM media_version_filters WHERE user_id=? ORDER BY updated_at DESC,id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	filters := make([]MediaVersionFilter, 0)
	for rows.Next() {
		var filter MediaVersionFilter
		var hasAudio, missingSubtitles int
		if err := rows.Scan(&filter.ID, &filter.Name, &hasAudio, &missingSubtitles); err != nil {
			return nil, err
		}
		filter.HasChineseAudio = hasAudio != 0
		filter.MissingChineseSubtitles = missingSubtitles != 0
		filters = append(filters, filter)
	}
	return filters, rows.Err()
}

func (s *Service) GetMediaVersionFilter(ctx context.Context, userID, filterID int64) (MediaVersionFilter, error) {
	if userID <= 0 || filterID <= 0 {
		return MediaVersionFilter{}, ErrMediaVersionFilterNotFound
	}
	var filter MediaVersionFilter
	var hasAudio, missingSubtitles int
	err := s.db.QueryRowContext(ctx, `SELECT id,name,has_chinese_audio,missing_chinese_subtitles FROM media_version_filters WHERE id=? AND user_id=?`, filterID, userID).Scan(&filter.ID, &filter.Name, &hasAudio, &missingSubtitles)
	if errors.Is(err, sql.ErrNoRows) {
		return MediaVersionFilter{}, ErrMediaVersionFilterNotFound
	}
	if err != nil {
		return MediaVersionFilter{}, err
	}
	filter.HasChineseAudio = hasAudio != 0
	filter.MissingChineseSubtitles = missingSubtitles != 0
	return filter, nil
}

func (s *Service) SaveMediaVersionFilter(ctx context.Context, userID int64, filter MediaVersionFilter) (MediaVersionFilter, error) {
	if userID <= 0 {
		return MediaVersionFilter{}, errors.New("user id is required")
	}
	filter.Name = strings.TrimSpace(filter.Name)
	if filter.Name == "" || len([]rune(filter.Name)) > 80 {
		return MediaVersionFilter{}, errors.New("filter name must be 1 to 80 characters")
	}
	if !filter.HasChineseAudio && !filter.MissingChineseSubtitles {
		return MediaVersionFilter{}, errors.New("filter must select at least one condition")
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO media_version_filters(user_id,name,has_chinese_audio,missing_chinese_subtitles) VALUES(?,?,?,?)`, userID, filter.Name, boolInt(filter.HasChineseAudio), boolInt(filter.MissingChineseSubtitles))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return MediaVersionFilter{}, errors.New("a filter with this name already exists")
		}
		return MediaVersionFilter{}, err
	}
	filter.ID, err = result.LastInsertId()
	return filter, err
}

func (s *Service) DeleteMediaVersionFilter(ctx context.Context, userID, filterID int64) error {
	if userID <= 0 || filterID <= 0 {
		return ErrMediaVersionFilterNotFound
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM media_version_filters WHERE id=? AND user_id=?`, filterID, userID)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrMediaVersionFilterNotFound
	}
	return nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
