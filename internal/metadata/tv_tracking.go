package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	TVTrackingStateUnknown     = "unknown"
	TVTrackingStateReady       = "ready"
	TVTrackingStateUnavailable = "unavailable"

	TVTrackingStatusCovered       = "covered"
	TVTrackingStatusMissingSeason = "missing_season"
	TVTrackingStatusMissingAired  = "missing_aired"
	TVTrackingStatusUnaired       = "unaired"
	TVTrackingStatusInsufficient  = "insufficient_data"
	TVTrackingStatusOffline       = "offline"
	TVTrackingStatusSpecial       = "special"
	TVTrackingStatusUnknown       = "unknown"
	TVTrackingSeasonComplete      = "complete"
)

var (
	ErrTVTrackingNotConfigured   = errors.New("TV show has no saved provider match")
	ErrTVTrackingProviderMissing = errors.New("TV metadata provider is unavailable")
)

// TVTrackingSummary is a read-only view of remote episode availability joined
// with indexed local coverage. It deliberately keeps provider payloads out of
// the API and reports only the fields needed to decide what to review.
type TVTrackingSummary struct {
	ShowID       int64              `json:"showId"`
	SourceID     int64              `json:"sourceId"`
	RelativePath string             `json:"relativePath"`
	Provider     string             `json:"provider"`
	ProviderID   string             `json:"providerId"`
	State        string             `json:"state"`
	Coverage     string             `json:"coverage"`
	DataAt       string             `json:"dataAt,omitempty"`
	Error        string             `json:"error,omitempty"`
	Seasons      []TVTrackingSeason `json:"seasons"`
}

type TVTrackingSeason struct {
	SeasonNumber       int                 `json:"seasonNumber"`
	Status             string              `json:"status"`
	RemoteEpisodeCount int                 `json:"remoteEpisodeCount"`
	CoveredCount       int                 `json:"coveredCount"`
	OfflineCount       int                 `json:"offlineCount"`
	Episodes           []TVTrackingEpisode `json:"episodes"`
}

type TVTrackingEpisode struct {
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
	Code          string `json:"code"`
	Title         string `json:"title"`
	AirDate       string `json:"airDate"`
	Status        string `json:"status"`
	Special       bool   `json:"special"`
}

type TVTrackingSeasonInput struct {
	SeasonNumber int
	Episodes     []TVEpisodeDetails
}

type tvTrackingCoverage struct {
	active  int
	offline int
}

func formatTVTrackingCode(season, episode int) string {
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

func validTVAirDate(value string) (time.Time, bool) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	return parsed, err == nil
}

// TVTracking returns a current read-only report. A missing tracking row is a
// normal state for an unmatched or never-refreshed show and is reported as
// unknown rather than as an empty, complete season.
func (s *Service) TVTracking(ctx context.Context, showID int64) (TVTrackingSummary, error) {
	if showID < 1 {
		return TVTrackingSummary{}, errors.New("TV show id is required")
	}
	var summary TVTrackingSummary
	var provider, providerID, state, dataAt, trackingError string
	if err := s.db.QueryRowContext(ctx, `SELECT sh.source_id,sh.relative_path,
		COALESCE(tm.provider,''),COALESCE(tm.provider_id,''),
		COALESCE(tt.provider,''),COALESCE(tt.provider_id,''),COALESCE(tt.state,'unknown'),
		COALESCE(tt.data_at,''),COALESCE(tt.error_message,'')
		FROM tv_shows sh
		LEFT JOIN tv_metadata tm ON tm.show_id=sh.id
		LEFT JOIN tv_tracking tt ON tt.show_id=sh.id
		WHERE sh.id=?`, showID).
		Scan(&summary.SourceID, &summary.RelativePath, &provider, &providerID, &summary.Provider, &summary.ProviderID, &state, &dataAt, &trackingError); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TVTrackingSummary{}, errors.New("TV show not found")
		}
		return TVTrackingSummary{}, err
	}
	if summary.Provider == "" {
		summary.Provider = provider
	}
	if summary.ProviderID == "" {
		summary.ProviderID = providerID
	}
	summary.ShowID = showID
	summary.State = state
	summary.DataAt = dataAt
	summary.Error = trackingError

	remote := make(map[int][]TVTrackingEpisode)
	rows, err := s.db.QueryContext(ctx, `SELECT season_number,episode_number,title,air_date,is_special
		FROM tv_tracking_episodes WHERE show_id=? ORDER BY season_number,episode_number`, showID)
	if err != nil {
		return TVTrackingSummary{}, err
	}
	for rows.Next() {
		var episode TVTrackingEpisode
		var special int
		if err := rows.Scan(&episode.SeasonNumber, &episode.EpisodeNumber, &episode.Title, &episode.AirDate, &special); err != nil {
			rows.Close()
			return TVTrackingSummary{}, err
		}
		episode.Code = formatTVTrackingCode(episode.SeasonNumber, episode.EpisodeNumber)
		episode.Special = special != 0 || episode.SeasonNumber == 0
		remote[episode.SeasonNumber] = append(remote[episode.SeasonNumber], episode)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return TVTrackingSummary{}, err
	}
	if err := rows.Close(); err != nil {
		return TVTrackingSummary{}, err
	}

	type seasonCount struct {
		season int
		count  int
	}
	remoteCounts := make(map[int]int)
	seasonRows, err := s.db.QueryContext(ctx, `SELECT season_number,remote_episode_count
		FROM tv_tracking_seasons WHERE show_id=? ORDER BY season_number`, showID)
	if err != nil {
		return TVTrackingSummary{}, err
	}
	var remoteSeasons []seasonCount
	for seasonRows.Next() {
		var item seasonCount
		if err := seasonRows.Scan(&item.season, &item.count); err != nil {
			seasonRows.Close()
			return TVTrackingSummary{}, err
		}
		remoteCounts[item.season] = item.count
		remoteSeasons = append(remoteSeasons, item)
	}
	if err := seasonRows.Err(); err != nil {
		seasonRows.Close()
		return TVTrackingSummary{}, err
	}
	if err := seasonRows.Close(); err != nil {
		return TVTrackingSummary{}, err
	}

	local, err := s.localTVTrackingCoverage(ctx, showID)
	if err != nil {
		return TVTrackingSummary{}, err
	}
	seasonSet := make(map[int]struct{}, len(remoteSeasons)+len(local))
	for _, item := range remoteSeasons {
		seasonSet[item.season] = struct{}{}
	}
	for season := range local {
		seasonSet[season] = struct{}{}
	}
	seasonNumbers := make([]int, 0, len(seasonSet))
	for season := range seasonSet {
		seasonNumbers = append(seasonNumbers, season)
	}
	sort.Ints(seasonNumbers)
	for _, season := range seasonNumbers {
		episodes := remote[season]
		coverage := local[season]
		seasonStatus := trackingSeasonStatus(season, episodes, coverage, remoteCounts[season])
		item := TVTrackingSeason{
			SeasonNumber:       season,
			Status:             seasonStatus,
			RemoteEpisodeCount: remoteCounts[season],
			CoveredCount:       coverageCount(episodes, coverage, false),
			OfflineCount:       coverageCount(episodes, coverage, true),
			Episodes:           make([]TVTrackingEpisode, 0, len(episodes)),
		}
		for _, episode := range episodes {
			itemEpisode := episode
			itemEpisode.Status = trackingEpisodeStatus(episode, coverage)
			item.Episodes = append(item.Episodes, itemEpisode)
		}
		summary.Seasons = append(summary.Seasons, item)
	}
	if summary.Seasons == nil {
		summary.Seasons = []TVTrackingSeason{}
	}
	remoteEpisodeRows := 0
	for _, episodes := range remote {
		remoteEpisodeRows += len(episodes)
	}
	if remoteEpisodeRows == 0 {
		summary.Coverage = TVTrackingStateUnknown
	} else {
		summary.Coverage = "known"
	}
	return summary, nil
}

func (s *Service) localTVTrackingCoverage(ctx context.Context, showID int64) (map[int]map[int]tvTrackingCoverage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.season_number,e.episode_start,e.episode_end,m.missing
		FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id WHERE e.show_id=?`, showID)
	if err != nil {
		return nil, err
	}
	coverage := make(map[int]map[int]tvTrackingCoverage)
	for rows.Next() {
		var season, first, last int
		var missing bool
		if err := rows.Scan(&season, &first, &last, &missing); err != nil {
			rows.Close()
			return nil, err
		}
		if last < first {
			last = first
		}
		if coverage[season] == nil {
			coverage[season] = make(map[int]tvTrackingCoverage)
		}
		for episode := first; episode <= last; episode++ {
			item := coverage[season][episode]
			if missing {
				item.offline++
			} else {
				item.active++
			}
			coverage[season][episode] = item
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	return coverage, rows.Close()
}

func trackingEpisodeStatus(episode TVTrackingEpisode, coverage map[int]tvTrackingCoverage) string {
	if episode.Special || episode.SeasonNumber == 0 {
		return TVTrackingStatusSpecial
	}
	item := coverage[episode.EpisodeNumber]
	if item.active > 0 {
		return TVTrackingStatusCovered
	}
	if item.offline > 0 {
		return TVTrackingStatusOffline
	}
	date, valid := validTVAirDate(episode.AirDate)
	if !valid {
		return TVTrackingStatusInsufficient
	}
	if date.After(time.Now().UTC()) {
		return TVTrackingStatusUnaired
	}
	return TVTrackingStatusMissingAired
}

func trackingSeasonStatus(season int, episodes []TVTrackingEpisode, local map[int]tvTrackingCoverage, remoteCount int) string {
	if season == 0 {
		return TVTrackingStatusSpecial
	}
	if len(episodes) == 0 {
		if remoteCount == 0 {
			return TVTrackingStatusUnknown
		}
		return TVTrackingStatusInsufficient
	}
	counts := map[string]int{}
	hasEpisodeCoverage := false
	for _, episode := range episodes {
		counts[trackingEpisodeStatus(episode, local)]++
		item := local[episode.EpisodeNumber]
		if item.active > 0 || item.offline > 0 {
			hasEpisodeCoverage = true
		}
	}
	if counts[TVTrackingStatusInsufficient] > 0 {
		return TVTrackingStatusInsufficient
	}
	if counts[TVTrackingStatusMissingAired] > 0 && !hasEpisodeCoverage {
		return TVTrackingStatusMissingSeason
	}
	if counts[TVTrackingStatusMissingAired] > 0 {
		return TVTrackingStatusMissingAired
	}
	if counts[TVTrackingStatusOffline] > 0 {
		return TVTrackingStatusOffline
	}
	if counts[TVTrackingStatusUnaired] == len(episodes) {
		return TVTrackingStatusUnaired
	}
	return TVTrackingSeasonComplete
}

func coverageCount(episodes []TVTrackingEpisode, local map[int]tvTrackingCoverage, offline bool) int {
	count := 0
	for _, episode := range episodes {
		item := local[episode.EpisodeNumber]
		if offline {
			if item.offline > 0 && item.active == 0 {
				count++
			}
		} else if item.active > 0 {
			count++
		}
	}
	return count
}

// RefreshTVTracking performs the only remote update for C1. It is called by
// an explicit, CSRF-protected browser action and never writes media files or
// NFOs. Existing tracking rows remain available when a provider request fails.
func (s *Service) RefreshTVTracking(ctx context.Context, showID int64) (TVTrackingSummary, error) {
	if showID < 1 {
		return TVTrackingSummary{}, errors.New("TV show id is required")
	}
	record, err := s.TVRecord(ctx, showID)
	if err != nil {
		return TVTrackingSummary{}, err
	}
	if strings.TrimSpace(record.ProviderID) == "" {
		return TVTrackingSummary{}, ErrTVTrackingNotConfigured
	}
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return TVTrackingSummary{}, ErrTVTrackingProviderMissing
	}
	const providerName = "tmdb"
	const detailsEndpoint = "tv_details"
	detailsStarted := time.Now()
	s.logger.Info("TV tracking provider request started", "show_id", showID, "provider", providerName, "endpoint", detailsEndpoint, "status", "started", "duration_ms", 0, "result_count", 0)
	details, err := provider.TV(ctx, record.ProviderID)
	if err != nil {
		s.logger.Warn("TV tracking provider request failed", "show_id", showID, "provider", providerName, "endpoint", detailsEndpoint, "status", "failed", "duration_ms", time.Since(detailsStarted).Milliseconds(), "result_count", 0)
		_ = s.repo.MarkTVTrackingUnavailable(ctx, showID, providerName, record.ProviderID, err.Error())
		return TVTrackingSummary{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	if strings.TrimSpace(details.Title) == "" {
		err = errors.New("provider returned an empty TV title")
		s.logger.Warn("TV tracking provider request failed", "show_id", showID, "provider", providerName, "endpoint", detailsEndpoint, "status", "invalid_result", "duration_ms", time.Since(detailsStarted).Milliseconds(), "result_count", 1)
		_ = s.repo.MarkTVTrackingUnavailable(ctx, showID, providerName, record.ProviderID, err.Error())
		return TVTrackingSummary{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	s.logger.Info("TV tracking provider request completed", "show_id", showID, "provider", providerName, "endpoint", detailsEndpoint, "status", "success", "duration_ms", time.Since(detailsStarted).Milliseconds(), "result_count", 1, "season_count", len(details.SeasonNumbers))
	seasonNumbers := append([]int(nil), details.SeasonNumbers...)
	if len(seasonNumbers) == 0 {
		seasonNumbers, err = s.indexedTVSeasonNumbers(ctx, showID)
		if err != nil {
			return TVTrackingSummary{}, err
		}
	}
	seen := make(map[int]struct{}, len(seasonNumbers))
	inputs := make([]TVTrackingSeasonInput, 0, len(seasonNumbers))
	for _, season := range seasonNumbers {
		if season < 0 {
			continue
		}
		if _, exists := seen[season]; exists {
			continue
		}
		seen[season] = struct{}{}
		seasonStarted := time.Now()
		seasonEndpoint := "tv_season"
		s.logger.Info("TV tracking provider request started", "show_id", showID, "provider", providerName, "endpoint", seasonEndpoint, "season_number", season, "status", "started", "duration_ms", 0, "result_count", 0)
		episodes, fetchErr := provider.TVSeason(ctx, record.ProviderID, season)
		if fetchErr != nil {
			s.logger.Warn("TV tracking provider request failed", "show_id", showID, "provider", providerName, "endpoint", seasonEndpoint, "season_number", season, "status", "failed", "duration_ms", time.Since(seasonStarted).Milliseconds(), "result_count", 0)
			_ = s.repo.MarkTVTrackingUnavailable(ctx, showID, providerName, record.ProviderID, fetchErr.Error())
			return TVTrackingSummary{}, fmt.Errorf("%w: %w", ErrProvider, fetchErr)
		}
		s.logger.Info("TV tracking provider request completed", "show_id", showID, "provider", providerName, "endpoint", seasonEndpoint, "season_number", season, "status", "success", "duration_ms", time.Since(seasonStarted).Milliseconds(), "result_count", len(episodes))
		inputs = append(inputs, TVTrackingSeasonInput{SeasonNumber: season, Episodes: episodes})
	}
	if details.ID == "" {
		details.ID = record.ProviderID
	}
	refreshed := record
	refreshed.Provider = "tmdb"
	refreshed.ProviderID = details.ID
	dataAt := time.Now().UTC().Format(time.RFC3339)
	if err := s.repo.SaveTVTracking(ctx, refreshed, dataAt, inputs); err != nil {
		return TVTrackingSummary{}, err
	}
	s.logger.Info("TV tracking refreshed", "show_id", showID, "provider", providerName, "season_count", len(inputs), "data_at", dataAt)
	return s.TVTracking(ctx, showID)
}

func (s *Service) indexedTVSeasonNumbers(ctx context.Context, showID int64) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT season_number FROM tv_seasons WHERE show_id=? ORDER BY season_number`, showID)
	if err != nil {
		return nil, err
	}
	var result []int
	for rows.Next() {
		var season int
		if err := rows.Scan(&season); err != nil {
			rows.Close()
			return nil, err
		}
		result = append(result, season)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	return result, rows.Close()
}
