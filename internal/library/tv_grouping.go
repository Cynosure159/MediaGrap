package library

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
)

// sqlQueryer is implemented by both *sql.DB and *sql.Tx so legacy grouping
// reconciliation can run at startup or atomically inside a scan's final commit.
type sqlQueryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// reconcileTVGrouping repairs records created by the old classifier that kept
// a nested "<Show>/Specials" directory as its own tv_shows row. It only moves
// episode rows whose current path classification resolves to another show,
// reuses/creates the parent show and season, and moves saved episode metadata
// (plus copies show metadata when the parent has none). Legacy show rows are
// retained so saved metadata, artwork references and audit/job foreign keys are
// not destroyed. The operation is idempotent and leaves correct rows untouched.
func (s *Service) reconcileTVGrouping(ctx context.Context, q sqlQueryer, sourceID *int64) (int, error) {
	var table int
	if err := q.QueryRowContext(ctx, `SELECT 1 FROM sqlite_master WHERE type='table' AND name='tv_shows'`).Scan(&table); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}

	query := `SELECT id, source_id, relative_path FROM tv_shows
		WHERE (LOWER(relative_path) LIKE '%/specials' OR LOWER(relative_path) LIKE '%/specials/%')`
	args := []any{}
	if sourceID != nil {
		query += ` AND source_id=?`
		args = append(args, *sourceID)
	}
	query += ` ORDER BY id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	type legacyShow struct {
		id, sourceID int64
		path         string
	}
	var legacy []legacyShow
	for rows.Next() {
		var show legacyShow
		if err := rows.Scan(&show.id, &show.sourceID, &show.path); err != nil {
			rows.Close()
			return 0, err
		}
		// A source-relative top-level "Specials" is a literal show identity;
		// only nested specials directories are folded into their parent show.
		if filepath.Dir(show.path) == "." {
			continue
		}
		legacy = append(legacy, show)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(legacy) == 0 {
		return 0, nil
	}

	moved := 0
	for _, show := range legacy {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		episodes, err := q.QueryContext(ctx, `SELECT e.media_item_id,e.season_number,m.relative_path
			FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
			WHERE e.show_id=? ORDER BY e.media_item_id`, show.id)
		if err != nil {
			return moved, err
		}
		type legacyEpisode struct {
			mediaItemID int64
			season      int
			relative    string
		}
		var list []legacyEpisode
		for episodes.Next() {
			var ep legacyEpisode
			if err := episodes.Scan(&ep.mediaItemID, &ep.season, &ep.relative); err != nil {
				episodes.Close()
				return moved, err
			}
			list = append(list, ep)
		}
		if err := episodes.Err(); err != nil {
			episodes.Close()
			return moved, err
		}
		if err := episodes.Close(); err != nil {
			return moved, err
		}

		targets := make(map[int64]struct{})
		for _, ep := range list {
			if err := ctx.Err(); err != nil {
				return moved, err
			}
			targetPath, targetTitle, targetYear := tvShowHint(ep.relative)
			if targetTitle == "" || targetPath == "." || targetPath == show.path {
				continue
			}
			targetID, err := ensureReconcileShow(ctx, q, show.sourceID, targetPath, targetTitle, targetYear)
			if err != nil {
				return moved, err
			}
			seasonID, err := ensureReconcileSeason(ctx, q, targetID, ep.season)
			if err != nil {
				return moved, err
			}
			result, err := q.ExecContext(ctx, `UPDATE tv_episodes SET show_id=?,season_id=? WHERE media_item_id=? AND show_id=?`, targetID, seasonID, ep.mediaItemID, show.id)
			if err != nil {
				return moved, err
			}
			if changed, err := result.RowsAffected(); err == nil && changed > 0 {
				moved++
				targets[targetID] = struct{}{}
			}
		}

		// If a full scan already reassigned the episodes, the legacy row has no
		// episodes left; still carry its saved metadata to the canonical parent
		// show when that show exists.
		if len(targets) == 0 {
			targetPath, targetTitle, _ := canonicalShowPath(show.path)
			if targetTitle == "" || targetPath == "." || targetPath == show.path {
				continue
			}
			var targetID int64
			if err := q.QueryRowContext(ctx, `SELECT id FROM tv_shows WHERE source_id=? AND relative_path=?`, show.sourceID, targetPath).Scan(&targetID); err == nil {
				targets[targetID] = struct{}{}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return moved, err
			}
		}
		if len(targets) == 0 {
			continue
		}

		// Carry saved episode metadata to the parent show so scraped titles,
		// overviews and stills remain visible. Existing parent values win; only
		// blank fields are filled from the legacy record. Legacy show metadata
		// itself is retained.
		var metadataCount int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_episode_metadata WHERE show_id=?`, show.id).Scan(&metadataCount); err != nil {
			return moved, err
		}
		for targetID := range targets {
			if metadataCount > 0 {
				if err := mergeLegacyEpisodeMetadata(ctx, q, targetID, show.id); err != nil {
					return moved, err
				}
			}
			if err := copyLegacyShowMetadataIfMissing(ctx, q, targetID, show.id); err != nil {
				return moved, err
			}
		}
		if metadataCount > 0 {
			if _, err := q.ExecContext(ctx, `DELETE FROM tv_episode_metadata WHERE show_id=?`, show.id); err != nil {
				return moved, err
			}
		}
	}
	return moved, nil
}

// canonicalShowPath resolves a legacy show directory path through the same
// nested season/Specials container stripping used for episode paths.
func canonicalShowPath(showPath string) (string, string, *int) {
	showDirectory := showPath
	for showDirectory != "." && showDirectory != string(filepath.Separator) {
		base := filepath.Base(showDirectory)
		if !seasonDirectoryPattern.MatchString(base) && !isNestedSpecialsDirectory(showDirectory) {
			break
		}
		showDirectory = filepath.Dir(showDirectory)
	}
	if showDirectory == "." {
		return ".", "", nil
	}
	title, year := parseHint(filepath.Base(showDirectory))
	return showDirectory, title, year
}

func ensureReconcileShow(ctx context.Context, q sqlQueryer, sourceID int64, path, title string, year *int) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM tv_shows WHERE source_id=? AND relative_path=?`, sourceID, path).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = q.QueryRowContext(ctx, `INSERT INTO tv_shows(source_id,relative_path,title_hint,year_hint) VALUES(?,?,?,?) RETURNING id`, sourceID, path, title, year).Scan(&id)
	return id, err
}

func ensureReconcileSeason(ctx context.Context, q sqlQueryer, showID int64, season int) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM tv_seasons WHERE show_id=? AND season_number=?`, showID, season).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = q.QueryRowContext(ctx, `INSERT INTO tv_seasons(show_id,season_number) VALUES(?,?) RETURNING id`, showID, season).Scan(&id)
	return id, err
}

func mergeLegacyEpisodeMetadata(ctx context.Context, q sqlQueryer, targetShowID, legacyShowID int64) error {
	_, err := q.ExecContext(ctx, `INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,overview,air_date,runtime_minutes,still_url)
		SELECT ?,season_number,episode_number,title,overview,air_date,runtime_minutes,still_url
		FROM tv_episode_metadata WHERE show_id=?
		ON CONFLICT(show_id,season_number,episode_number) DO UPDATE SET
			title=CASE WHEN tv_episode_metadata.title<>'' THEN tv_episode_metadata.title ELSE excluded.title END,
			overview=CASE WHEN tv_episode_metadata.overview<>'' THEN tv_episode_metadata.overview ELSE excluded.overview END,
			air_date=CASE WHEN tv_episode_metadata.air_date<>'' THEN tv_episode_metadata.air_date ELSE excluded.air_date END,
			runtime_minutes=COALESCE(tv_episode_metadata.runtime_minutes,excluded.runtime_minutes),
			still_url=CASE WHEN tv_episode_metadata.still_url<>'' THEN tv_episode_metadata.still_url ELSE excluded.still_url END`,
		targetShowID, legacyShowID)
	return err
}

func copyLegacyShowMetadataIfMissing(ctx context.Context, q sqlQueryer, targetShowID, legacyShowID int64) error {
	var existing int
	if err := q.QueryRowContext(ctx, `SELECT 1 FROM tv_metadata WHERE show_id=?`, targetShowID).Scan(&existing); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO tv_metadata(show_id,provider,provider_id,tvdb_id,imdb_id,title,original_title,year,overview,genres_json,poster_url,backdrop_url,rating,votes,status,network,cast_json,updated_at)
		SELECT ?,provider,provider_id,tvdb_id,imdb_id,title,original_title,year,overview,genres_json,poster_url,backdrop_url,rating,votes,status,network,cast_json,updated_at
		FROM tv_metadata WHERE show_id=?`, targetShowID, legacyShowID)
	return err
}

// isNestedSpecialsDirectory reports whether path names an exact Specials
// folder that is nested beneath a parent show, rather than a top-level show
// literally named Specials.
func isNestedSpecialsDirectory(path string) bool {
	return strings.EqualFold(filepath.Base(path), "Specials") && filepath.Dir(path) != "."
}
