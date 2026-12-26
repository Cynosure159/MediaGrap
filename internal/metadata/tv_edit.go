package metadata

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// TVEdit identifies a single indexed scope. EpisodeID selects a file, while
// EpisodeNumber is the server-resolved start of its Kodi episode range.
type TVEdit struct {
	ShowID        int64  `json:"showId"`
	Kind          string `json:"kind"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeID     int64  `json:"episodeId,omitempty"`
	EpisodeNumber int    `json:"episodeNumber,omitempty"`
	Title         string `json:"title"`
	Overview      string `json:"overview"`
}

func (s *Service) tvEditRecord(ctx context.Context, edit TVEdit, input TVNFOInput, loadLocal bool) (TVRecord, error) {
	if edit.ShowID < 1 || edit.Kind != input.Kind || edit.SeasonNumber != input.SeasonNumber ||
		edit.EpisodeNumber != input.EpisodeNumber || (edit.Kind == "episode" && edit.EpisodeID != input.MediaItemID) ||
		strings.TrimSpace(edit.Title) == "" {
		return TVRecord{}, errors.New("invalid TV edit")
	}
	record, err := s.TVRecord(ctx, edit.ShowID)
	if err != nil {
		return TVRecord{}, err
	}
	if loadLocal {
		var warnings []TVNFOWarning
		record, _, warnings = s.ReadExistingTVNFO(record, []TVNFOInput{input})
		if len(warnings) != 0 {
			return TVRecord{}, errors.New("cannot import this TV NFO. Check the selected file")
		}
	}
	switch edit.Kind {
	case "show":
		record.Title, record.Overview = edit.Title, edit.Overview
	case "season":
		record.Seasons = []TVSeasonDetails{{SeasonNumber: edit.SeasonNumber, Title: edit.Title, Overview: edit.Overview}}
	case "episode":
		episode := TVEpisodeDetails{SeasonNumber: edit.SeasonNumber, EpisodeNumber: edit.EpisodeNumber}
		for _, existing := range record.Episodes {
			if existing.SeasonNumber == edit.SeasonNumber && existing.EpisodeNumber == edit.EpisodeNumber {
				episode = existing
				break
			}
		}
		episode.Title, episode.Overview = edit.Title, edit.Overview
		record.Episodes = []TVEpisodeDetails{episode}
	default:
		return TVRecord{}, errors.New("invalid TV edit scope")
	}
	return record, nil
}

func (s *Service) SaveTVEdit(ctx context.Context, edit TVEdit, input TVNFOInput, saveLibraryOnly bool) error {
	loadLocal := true
	if saveLibraryOnly {
		_, statErr := os.Stat(filepath.Dir(input.TargetPath))
		loadLocal = statErr == nil
	}
	record, err := s.tvEditRecord(ctx, edit, input, loadLocal)
	if err != nil {
		return err
	}
	return s.repo.SaveTVEdit(ctx, edit, record)
}

func (r *sqliteRepository) SaveTVEdit(ctx context.Context, edit TVEdit, record TVRecord) error {
	return saveTVEdit(ctx, r.db, edit, record)
}

func saveTVEdit(ctx context.Context, db metadataWriter, edit TVEdit, record TVRecord) error {
	if edit.Kind == "season" || edit.Kind == "episode" {
		var locked int
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM json_each(locked_fields_json) WHERE value='episodes') FROM tv_metadata WHERE show_id=?`, edit.ShowID).Scan(&locked); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if locked != 0 {
			return nil
		}
	}
	switch edit.Kind {
	case "show":
		if record.Provider == "" {
			record.Provider = "manual"
		}
		_, err := db.ExecContext(ctx, insertTVShow+`
			ON CONFLICT(show_id) DO UPDATE SET
			title=CASE WHEN EXISTS (SELECT 1 FROM json_each(tv_metadata.locked_fields_json) WHERE value='title') THEN tv_metadata.title ELSE excluded.title END,
			overview=CASE WHEN EXISTS (SELECT 1 FROM json_each(tv_metadata.locked_fields_json) WHERE value='overview') THEN tv_metadata.overview ELSE excluded.overview END,
			updated_at=datetime('now')`,
			tvShowArgs(record)...)
		return err
	case "season":
		result, err := db.ExecContext(ctx, `UPDATE tv_seasons SET title=?, overview=? WHERE show_id=? AND season_number=?`,
			edit.Title, edit.Overview, edit.ShowID, edit.SeasonNumber)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.New("TV season is unavailable")
		}
		return nil
	case "episode":
		ep := record.Episodes[0]
		_, err := db.ExecContext(ctx, insertTVEpisode+`
			ON CONFLICT(show_id,season_number,episode_number) DO UPDATE SET title=excluded.title,overview=excluded.overview`, tvEpisodeArgs(edit.ShowID, ep)...)
		return err
	}
	return errors.New("invalid TV edit scope")
}
