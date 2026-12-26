package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type sourceDiscoveryQueryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func normalizeSourceType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "mixed", "all", "hybrid", "":
		if strings.TrimSpace(value) == "" {
			return "mixed"
		}
		return "mixed"
	case "movie", "movies", "film", "films":
		return "movie"
	case "tv", "show", "shows", "series", "episode", "episodes":
		return "tv"
	default:
		return ""
	}
}

func sourcePermissions(root string) string {
	info, err := os.Stat(root)
	if err != nil {
		return "unavailable"
	}
	return info.Mode().Perm().String()
}

func recognitionExamples(sourceType string) []RecognitionExample {
	switch normalizeSourceType(sourceType) {
	case "tv":
		return []RecognitionExample{
			{Path: "Show/Season 01/01.mkv", ResultKey: "tv_candidate", Result: "TV candidate · Season 01 · Episode 01", Confidence: "candidate"},
			{Path: "Show/Season 01/Show.S01E02.mkv", ResultKey: "tv_episode", Result: "TV episode · Season 01 · Episode 02", Confidence: "high"},
			{Path: "Show/Show - 1x03 - Title.mkv", ResultKey: "tv_episode", Result: "TV episode · Season 01 · Episode 03", Confidence: "high"},
		}
	case "movie":
		return []RecognitionExample{
			{Path: "Movie (2024)/Movie.mkv", ResultKey: "movie", Result: "Movie", Confidence: "high"},
			{Path: "Movie.2024.1080p.mkv", ResultKey: "movie_year", Result: "Movie · year 2024", Confidence: "high"},
		}
	default:
		return []RecognitionExample{
			{Path: "Movie (2024)/Movie.mkv", ResultKey: "movie", Result: "Movie", Confidence: "high"},
			{Path: "Show/Season 01/Show.S01E01.mkv", ResultKey: "tv_episode", Result: "TV episode · Season 01 · Episode 01", Confidence: "high"},
			{Path: "Show/Season 01/01.mkv", ResultKey: "numeric_movie", Result: "Movie candidate · numeric title stays movie", Confidence: "manual"},
		}
	}
}

func (s *Service) listSourceExclusionRules(ctx context.Context, sourceID int64) ([]SourceExclusionRule, error) {
	return listSourceExclusionRulesFromDB(ctx, s.db, sourceID)
}

func listSourceExclusionRulesFromDB(ctx context.Context, db *sql.DB, sourceID int64) ([]SourceExclusionRule, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, match_kind, pattern FROM source_exclusion_rules WHERE source_id=? ORDER BY match_kind, pattern, id`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := make([]SourceExclusionRule, 0)
	for rows.Next() {
		var rule SourceExclusionRule
		if err := rows.Scan(&rule.ID, &rule.MatchKind, &rule.Pattern); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func replaceSourceExclusionRules(ctx context.Context, q sourceDiscoveryQueryer, sourceID int64, rules []SourceExclusionRule) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM source_exclusion_rules WHERE source_id=?`, sourceID); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		kind := strings.ToLower(strings.TrimSpace(rule.MatchKind))
		if kind == "" {
			kind = "path"
		}
		if kind != "path" && kind != "name" {
			return fmt.Errorf("source exclusion match kind must be path or name")
		}
		rawPattern := strings.TrimSpace(rule.Pattern)
		cleanPattern := filepath.Clean(filepath.FromSlash(rawPattern))
		pattern := filepath.ToSlash(cleanPattern)
		if rawPattern == "" || cleanPattern == "." || cleanPattern == ".." || filepath.IsAbs(cleanPattern) || strings.HasPrefix(cleanPattern, ".."+string(filepath.Separator)) {
			return fmt.Errorf("source exclusion pattern must be a relative path or name")
		}
		key := kind + "\x00" + pattern
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if _, err := q.ExecContext(ctx, `INSERT INTO source_exclusion_rules(source_id,match_kind,pattern) VALUES(?,?,?)`, sourceID, kind, pattern); err != nil {
			return err
		}
	}
	return nil
}

type sourceScanConfig struct {
	sourceType string
	rules      []SourceExclusionRule
}

func (c sourceScanConfig) excludes(root, absolutePath string, directory bool) bool {
	if absolutePath == root {
		return false
	}
	relative, err := filepath.Rel(root, absolutePath)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return true
	}
	relative = filepath.ToSlash(relative)
	name := filepath.Base(relative)
	for _, rule := range c.rules {
		pattern := filepath.ToSlash(strings.TrimSpace(rule.Pattern))
		value := relative
		if rule.MatchKind == "name" {
			value = name
		}
		if value == pattern {
			return true
		}
		if strings.HasSuffix(pattern, "/**") {
			prefix := strings.TrimSuffix(pattern, "/**")
			if value == prefix || strings.HasPrefix(value, prefix+"/") {
				return true
			}
		}
		if matched, _ := filepath.Match(pattern, value); matched {
			return true
		}
		if directory && rule.MatchKind == "path" && strings.HasSuffix(pattern, "/*") {
			prefix := strings.TrimSuffix(pattern, "/*")
			if value == prefix || strings.HasPrefix(value, prefix+"/") {
				return true
			}
		}
	}
	return false
}

func (s *Service) sourceScanConfig(ctx context.Context, sourceID int64) (sourceScanConfig, error) {
	config := sourceScanConfig{sourceType: "mixed"}
	var sourceType string
	if err := s.db.QueryRowContext(ctx, `SELECT source_type FROM sources WHERE id=?`, sourceID).Scan(&sourceType); err != nil {
		return config, err
	}
	config.sourceType = normalizeSourceType(sourceType)
	rules, err := s.listSourceExclusionRules(ctx, sourceID)
	config.rules = rules
	return config, err
}

func relativePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(relative)
}

func (s *Service) ListTVDiscovery(ctx context.Context, sourceID int64) ([]TVDiscoveryCandidate, error) {
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, sourceID).Scan(&root); err != nil {
		return nil, errors.New("source not found")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.media_item_id,d.source_id,m.relative_path,m.title_hint,d.show_path,d.show_title,d.show_year,d.season_number,d.episode_start,d.episode_end,d.state
		FROM tv_discovery_candidates d JOIN media_items m ON m.id=d.media_item_id
		WHERE d.source_id=? AND m.missing=0 ORDER BY d.show_path,d.season_number,d.episode_start,m.relative_path`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TVDiscoveryCandidate, 0)
	writable := isWritable(root)
	for rows.Next() {
		var item TVDiscoveryCandidate
		var year sql.NullInt64
		if err := rows.Scan(&item.MediaItemID, &item.SourceID, &item.RelativePath, &item.TitleHint, &item.ShowPath, &item.ShowTitle, &year, &item.SeasonNumber, &item.EpisodeStart, &item.EpisodeEnd, &item.State); err != nil {
			return nil, err
		}
		if year.Valid {
			value := int(year.Int64)
			item.ShowYear = &value
		}
		item.Writable = writable
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// A directory containing multiple inferred show identities is surfaced as
	// ambiguous so the browser keeps the assignment explicit.
	groups := make(map[string]map[string]struct{})
	for _, item := range result {
		key := fmt.Sprintf("%s\x00%d", filepath.Dir(item.RelativePath), item.SeasonNumber)
		if groups[key] == nil {
			groups[key] = map[string]struct{}{}
		}
		groups[key][item.ShowTitle] = struct{}{}
	}
	for i := range result {
		key := fmt.Sprintf("%s\x00%d", filepath.Dir(result[i].RelativePath), result[i].SeasonNumber)
		result[i].Ambiguous = len(groups[key]) > 1
	}
	return result, nil
}

type TVDiscoveryAssignment struct {
	ShowPath     string
	ShowTitle    string
	ShowYear     *int
	SeasonNumber int
}

func (s *Service) ConfirmTVDiscovery(ctx context.Context, sourceID int64, mediaIDs []int64, assignment TVDiscoveryAssignment) error {
	assignment.ShowTitle = strings.TrimSpace(assignment.ShowTitle)
	if assignment.ShowTitle == "" || assignment.SeasonNumber < 0 || len(mediaIDs) == 0 {
		return errors.New("show title, season and at least one candidate are required")
	}
	if assignment.ShowPath != "" {
		if err := validateDiscoveryShowPath(assignment.ShowPath); err != nil {
			return err
		}
		assignment.ShowPath = filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(assignment.ShowPath))))
	}
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	for _, mediaID := range mediaIDs {
		var itemSource int64
		var relative string
		var first, last int
		var proposedPath, proposedTitle string
		var proposedYear sql.NullInt64
		if err := transaction.QueryRowContext(ctx, `SELECT source_id,relative_path FROM media_items WHERE id=? AND missing=0`, mediaID).Scan(&itemSource, &relative); err != nil {
			return errors.New("media candidate not found")
		}
		if itemSource != sourceID {
			return errors.New("media candidate belongs to another source")
		}
		if err := transaction.QueryRowContext(ctx, `SELECT episode_start,episode_end,show_path,show_title,show_year FROM tv_discovery_candidates WHERE media_item_id=?`, mediaID).Scan(&first, &last, &proposedPath, &proposedTitle, &proposedYear); err != nil {
			// Explicit SxxExx items can be assigned directly after an API caller
			// has already inspected the indexed path.
			if parsedSeason, parsedFirst, parsedLast, ok := parseEpisodeHint(filepath.Base(relative)); ok {
				assignment.SeasonNumber, first, last = parsedSeason, parsedFirst, parsedLast
			} else {
				return errors.New("media item is not a TV discovery candidate")
			}
		}
		showPath := strings.TrimSpace(assignment.ShowPath)
		if showPath == "" {
			showPath = proposedPath
		}
		if showPath == "" {
			showPath = syntheticShowPath(filepath.Dir(relative), assignment.ShowTitle)
		}
		showYear := assignment.ShowYear
		if showYear == nil && proposedYear.Valid {
			value := int(proposedYear.Int64)
			showYear = &value
		}
		if _, err := transaction.ExecContext(ctx, `INSERT INTO tv_assignments(media_item_id,source_id,show_path,show_title,show_year,season_number,episode_start,episode_end,state,updated_at) VALUES(?,?,?,?,?,?,?,?,'confirmed',datetime('now')) ON CONFLICT(media_item_id) DO UPDATE SET source_id=excluded.source_id,show_path=excluded.show_path,show_title=excluded.show_title,show_year=excluded.show_year,season_number=excluded.season_number,episode_start=excluded.episode_start,episode_end=excluded.episode_end,state='confirmed',updated_at=datetime('now')`, mediaID, sourceID, showPath, assignment.ShowTitle, showYear, assignment.SeasonNumber, first, last); err != nil {
			return err
		}
		if _, err := transaction.ExecContext(ctx, `INSERT INTO tv_discovery_candidates(media_item_id,source_id,show_path,show_title,show_year,season_number,episode_start,episode_end,state,updated_at) VALUES(?,?,?,?,?,?,?,?,'confirmed',datetime('now')) ON CONFLICT(media_item_id) DO UPDATE SET source_id=excluded.source_id,show_path=excluded.show_path,show_title=excluded.show_title,show_year=excluded.show_year,season_number=excluded.season_number,episode_start=excluded.episode_start,episode_end=excluded.episode_end,state='confirmed',updated_at=datetime('now')`, mediaID, sourceID, showPath, assignment.ShowTitle, showYear, assignment.SeasonNumber, first, last); err != nil {
			return err
		}
		if err := upsertTVEpisode(ctx, transaction, mediaID, sourceID, showPath, assignment.ShowTitle, showYear, assignment.SeasonNumber, first, last); err != nil {
			return err
		}
	}
	return transaction.Commit()
}

func (s *Service) RevokeTVDiscovery(ctx context.Context, sourceID int64, mediaIDs []int64) error {
	if len(mediaIDs) == 0 {
		return errors.New("at least one candidate is required")
	}
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	for _, mediaID := range mediaIDs {
		var itemSource int64
		if err := transaction.QueryRowContext(ctx, `SELECT source_id FROM media_items WHERE id=?`, mediaID).Scan(&itemSource); err != nil || itemSource != sourceID {
			return errors.New("media candidate belongs to another source")
		}
		var candidateSource int64
		if err := transaction.QueryRowContext(ctx, `SELECT source_id FROM tv_discovery_candidates WHERE media_item_id=?`, mediaID).Scan(&candidateSource); err != nil || candidateSource != sourceID {
			return errors.New("media item is not a TV discovery candidate")
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE tv_assignments SET state='revoked',updated_at=datetime('now') WHERE media_item_id=?`, mediaID); err != nil {
			return err
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE tv_discovery_candidates SET state='revoked',updated_at=datetime('now') WHERE media_item_id=?`, mediaID); err != nil {
			return err
		}
		if _, err := transaction.ExecContext(ctx, `DELETE FROM tv_episodes WHERE media_item_id=?`, mediaID); err != nil {
			return err
		}
	}
	return transaction.Commit()
}

func validateDiscoveryShowPath(value string) error {
	path := filepath.Clean(filepath.FromSlash(strings.TrimSpace(value)))
	if filepath.IsAbs(path) || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return errors.New("show path must stay relative to the source")
	}
	return nil
}

func upsertTVEpisode(ctx context.Context, q sourceDiscoveryQueryer, mediaID, sourceID int64, showPath, showTitle string, showYear *int, season, first, last int) error {
	var showID int64
	if err := q.QueryRowContext(ctx, `SELECT id FROM tv_shows WHERE source_id=? AND relative_path=?`, sourceID, showPath).Scan(&showID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := q.QueryRowContext(ctx, `INSERT INTO tv_shows(source_id,relative_path,title_hint,year_hint) VALUES(?,?,?,?) RETURNING id`, sourceID, showPath, showTitle, showYear).Scan(&showID); err != nil {
			return err
		}
	} else if _, err := q.ExecContext(ctx, `UPDATE tv_shows SET title_hint=?,year_hint=?,updated_at=datetime('now') WHERE id=?`, showTitle, showYear, showID); err != nil {
		return err
	}
	var seasonID int64
	if err := q.QueryRowContext(ctx, `SELECT id FROM tv_seasons WHERE show_id=? AND season_number=?`, showID, season).Scan(&seasonID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := q.QueryRowContext(ctx, `INSERT INTO tv_seasons(show_id,season_number) VALUES(?,?) RETURNING id`, showID, season).Scan(&seasonID); err != nil {
			return err
		}
	}
	_, err := q.ExecContext(ctx, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,?,?,?,?,?,?) ON CONFLICT(media_item_id) DO UPDATE SET show_id=excluded.show_id,season_id=excluded.season_id,season_number=excluded.season_number,episode_start=excluded.episode_start,episode_end=excluded.episode_end,title_hint=excluded.title_hint`, mediaID, showID, seasonID, season, first, last, "")
	return err
}

func syntheticShowPath(directory, title string) string {
	if directory == "." || directory == "" {
		directory = "."
	}
	slug := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, strings.TrimSpace(title))
	slug = strings.Trim(slug, "_")
	if slug == "" {
		slug = "show"
	}
	return filepath.Join(directory, ".mediagrap-show-"+slug)
}
