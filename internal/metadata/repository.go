package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/mediagrap/mediagrap/internal/files"
)

type Repository interface {
	GetRecord(ctx context.Context, itemID int64) (Record, error)
	SaveRecord(ctx context.Context, record Record) error
	ReplaceMovieRecord(ctx context.Context, record Record) (Record, error)
	SaveMovieSelection(ctx context.Context, record Record, plans []WritePlan) (Record, error)
	HydrateRecord(ctx context.Context, record Record) (bool, error)
	GetTVRecord(ctx context.Context, showID int64) (TVRecord, error)
	SaveTVEdit(ctx context.Context, edit TVEdit, record TVRecord) error
	SaveTVRecord(ctx context.Context, record TVRecord) error
	SaveTVTracking(ctx context.Context, record TVRecord, dataAt string, seasons []TVTrackingSeasonInput) error
	MarkTVTrackingUnavailable(ctx context.Context, showID int64, provider, providerID, message string) error
	ReplaceTVRecord(ctx context.Context, record TVRecord) (TVRecord, error)
	SaveTVSelection(ctx context.Context, record TVRecord, season, episode *int, plans []WritePlan) (TVRecord, error)
	ReplaceTVEpisodes(ctx context.Context, match TVRecord, season int, episode *int, episodes []TVEpisodeDetails) error
	GetWritePlan(ctx context.Context, id string) (WritePlan, error)
	SaveWritePlans(ctx context.Context, plans []WritePlan) error
	BeginWrite(ctx context.Context, plan WritePlan, tv TVRecord) error
	FinishWrite(ctx context.Context, plan WritePlan, state string) error
	SetWritePlanIndexState(ctx context.Context, id, state, detail string) error
	GetArtworkPlan(ctx context.Context, id string) (ArtworkPlan, error)
	SaveArtworkPlan(ctx context.Context, plan ArtworkPlan) error
	UpdateArtworkPlanState(ctx context.Context, id, state string) error
	SetArtworkPlanIndexState(ctx context.Context, id, state, detail string) error
	ReplaceArtworkCandidates(ctx context.Context, itemID int64, provider string, candidates []ArtworkCandidate) error
	ListArtworkCandidates(ctx context.Context, itemID int64) ([]ArtworkCandidate, error)
	GetArtworkCandidate(ctx context.Context, id string) (ArtworkCandidate, error)
	SetArtworkAsset(ctx context.Context, asset ArtworkAsset, mediaItemID int64) error
	ReplaceTVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int, candidates []TVArtworkCandidate) error
	ListTVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int) ([]TVArtworkCandidate, error)
	GetTVArtworkCandidate(ctx context.Context, id string) (TVArtworkCandidate, error)
	SaveTVArtworkPlan(ctx context.Context, plan TVArtworkPlan) error
	GetTVArtworkPlan(ctx context.Context, id string) (TVArtworkPlan, error)
	UpdateTVArtworkPlanState(ctx context.Context, id, state string) error
	ClaimTVArtworkPlan(ctx context.Context, id string) (bool, error)
	SetTVArtworkAsset(ctx context.Context, asset TVArtworkAsset, showID int64) error
	SetTVArtworkAssets(ctx context.Context, assets []TVArtworkAsset, showID int64) error
	SetTVArtworkPlanAssetIdentity(ctx context.Context, planID string, asset TVArtworkAsset) error
	SetTVArtworkPlanIndexState(ctx context.Context, id, state, detail string) error
	InsertAuditEntry(ctx context.Context, action string, mediaItemID int64, targetPath, detail string) error
	InsertTVAuditEntry(ctx context.Context, action string, showID int64, targetPath, detail string) error
}

type sqliteRepository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) Repository {
	return &sqliteRepository{db: db}
}

func (r *sqliteRepository) GetRecord(ctx context.Context, itemID int64) (Record, error) {
	return getRecord(ctx, r.db, itemID)
}

func getRecord(ctx context.Context, db tvQuerier, itemID int64) (Record, error) {
	var record Record
	var year, runtime sql.NullInt64
	var genres, directors, writers, studios, cast, locked string
	var rating sql.NullFloat64
	var votes sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT media_item_id,provider,provider_id,title,original_title,year,overview,runtime_minutes,genres_json,poster_url,backdrop_url,rating,votes,content_rating,directors_json,writers_json,studios_json,cast_json,locked_fields_json,updated_at FROM media_metadata WHERE media_item_id=?`, itemID).
		Scan(&record.MediaItemID, &record.Provider, &record.ProviderID, &record.Title, &record.OriginalTitle, &year, &record.Overview, &runtime, &genres, &record.PosterURL, &record.BackdropURL, &rating, &votes, &record.ContentRating, &directors, &writers, &studios, &cast, &locked, &record.UpdatedAt)
	if err == sql.ErrNoRows {
		return normalized(Record{MediaItemID: itemID, Genres: []string{}, LockedFields: []string{}}), nil
	}
	if err != nil {
		return Record{}, err
	}
	if year.Valid {
		v := int(year.Int64)
		record.Year = &v
	}
	if runtime.Valid {
		v := int(runtime.Int64)
		record.RuntimeMinutes = &v
	}
	if rating.Valid {
		record.Rating = &rating.Float64
	}
	if votes.Valid {
		v := int(votes.Int64)
		record.Votes = &v
	}
	_ = json.Unmarshal([]byte(genres), &record.Genres)
	_ = json.Unmarshal([]byte(directors), &record.Directors)
	_ = json.Unmarshal([]byte(writers), &record.Writers)
	_ = json.Unmarshal([]byte(studios), &record.Studios)
	_ = json.Unmarshal([]byte(cast), &record.Cast)
	_ = json.Unmarshal([]byte(locked), &record.LockedFields)
	return normalized(record), nil
}

func (r *sqliteRepository) SaveRecord(ctx context.Context, record Record) error {
	_, err := saveRecord(ctx, r.db, record, movieSaveManual)
	return err
}

// HydrateRecord atomically preserves any saved title, including a save that
// raced with NFO preparation. Ordinary user saves remain unconditional.
func (r *sqliteRepository) HydrateRecord(ctx context.Context, record Record) (bool, error) {
	return saveRecord(ctx, r.db, record, movieSaveHydration)
}

// ReplaceMovieRecord merges the latest persisted locks atomically after provider
// retrieval. No network or filesystem work runs under a database transaction.
func (r *sqliteRepository) ReplaceMovieRecord(ctx context.Context, record Record) (Record, error) {
	if strings.TrimSpace(record.Title) == "" {
		return Record{}, errors.New("title is required")
	}
	if _, err := saveRecord(ctx, r.db, record, movieSaveProvider); err != nil {
		return Record{}, err
	}
	return r.GetRecord(ctx, record.MediaItemID)
}

type metadataWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func saveRecord(ctx context.Context, db metadataWriter, record Record, mode movieSaveMode) (bool, error) {
	locks, err := validatedMovieLocks(record.LockedFields)
	if err != nil {
		return false, err
	}
	preserveLocks := locks == nil || mode == movieSaveProvider
	record.LockedFields = locks
	record = normalized(record)
	genres, _ := json.Marshal(record.Genres)
	directors, _ := json.Marshal(record.Directors)
	writers, _ := json.Marshal(record.Writers)
	studios, _ := json.Marshal(record.Studios)
	cast, _ := json.Marshal(record.Cast)
	locked, _ := json.Marshal(record.LockedFields)
	result, err := db.ExecContext(ctx, `INSERT INTO media_metadata(media_item_id,provider,provider_id,title,original_title,year,overview,runtime_minutes,genres_json,poster_url,backdrop_url,rating,votes,content_rating,directors_json,writers_json,studios_json,cast_json,locked_fields_json,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,datetime('now')) ON CONFLICT(media_item_id) DO UPDATE SET `+movieUpdateColumns(mode, preserveLocks)+` WHERE ?=0 OR media_metadata.title=''`, record.MediaItemID, record.Provider, record.ProviderID, strings.TrimSpace(record.Title), strings.TrimSpace(record.OriginalTitle), record.Year, strings.TrimSpace(record.Overview), record.RuntimeMinutes, string(genres), record.PosterURL, record.BackdropURL, record.Rating, record.Votes, strings.TrimSpace(record.ContentRating), string(directors), string(writers), string(studios), string(cast), string(locked), mode == movieSaveHydration)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed > 0, err
}

func (r *sqliteRepository) GetTVRecord(ctx context.Context, showID int64) (TVRecord, error) {
	return getTVRecord(ctx, r.db, showID, nil)
}

func getTVRecord(ctx context.Context, db tvQuerier, showID int64, scope *TVEdit) (TVRecord, error) {
	var record TVRecord
	var year, votes sql.NullInt64
	var rating sql.NullFloat64
	var genres, cast, locked string
	err := db.QueryRowContext(ctx, `SELECT show_id,provider,provider_id,tvdb_id,imdb_id,title,original_title,year,overview,genres_json,poster_url,backdrop_url,rating,votes,status,network,cast_json,locked_fields_json,updated_at FROM tv_metadata WHERE show_id=?`, showID).
		Scan(&record.ShowID, &record.Provider, &record.ProviderID, &record.TVDBID, &record.IMDbID, &record.Title, &record.OriginalTitle, &year, &record.Overview, &genres, &record.PosterURL, &record.BackdropURL, &rating, &votes, &record.Status, &record.Network, &cast, &locked, &record.UpdatedAt)
	if err == sql.ErrNoRows {
		record.ShowID = showID
	} else if err != nil {
		return TVRecord{}, err
	}
	if year.Valid {
		v := int(year.Int64)
		record.Year = &v
	}
	if votes.Valid {
		v := int(votes.Int64)
		record.Votes = &v
	}
	if rating.Valid {
		record.Rating = &rating.Float64
	}
	_ = json.Unmarshal([]byte(genres), &record.Genres)
	_ = json.Unmarshal([]byte(cast), &record.Cast)
	_ = json.Unmarshal([]byte(locked), &record.LockedFields)

	if scope != nil && scope.Kind == "show" {
		return normalizedTV(record), nil
	}
	seasonQuery := `SELECT season_number,title,overview FROM tv_seasons WHERE show_id=? AND title<>''`
	args := []any{showID}
	if scope != nil {
		seasonQuery += " AND season_number=?"
		args = append(args, scope.SeasonNumber)
	}
	rows, err := db.QueryContext(ctx, seasonQuery+" ORDER BY season_number", args...)
	if err != nil {
		return TVRecord{}, err
	}
	for rows.Next() {
		var season TVSeasonDetails
		if err := rows.Scan(&season.SeasonNumber, &season.Title, &season.Overview); err != nil {
			rows.Close()
			return TVRecord{}, err
		}
		record.Seasons = append(record.Seasons, season)
	}
	if err := rows.Err(); err != nil {
		return TVRecord{}, err
	}
	if scope != nil && scope.Kind == "season" {
		return normalizedTV(record), nil
	}
	episodeQuery := `SELECT season_number,episode_number,title,overview,air_date,runtime_minutes,still_url FROM tv_episode_metadata WHERE show_id=?`
	if scope != nil {
		episodeQuery += " AND season_number=? AND episode_number=?"
		args = append(args, scope.EpisodeNumber)
	}
	episodesRows, err := db.QueryContext(ctx, episodeQuery+" ORDER BY season_number,episode_number", args...)
	if err != nil {
		return TVRecord{}, err
	}
	defer episodesRows.Close()

	record.Episodes = []TVEpisodeDetails{}
	for episodesRows.Next() {
		var episode TVEpisodeDetails
		var runtime sql.NullInt64
		if err := episodesRows.Scan(&episode.SeasonNumber, &episode.EpisodeNumber, &episode.Title, &episode.Overview, &episode.AirDate, &runtime, &episode.StillURL); err != nil {
			return TVRecord{}, err
		}
		if runtime.Valid {
			v := int(runtime.Int64)
			episode.RuntimeMinutes = &v
		}
		record.Episodes = append(record.Episodes, episode)
	}
	if scope != nil {
		return normalizedTV(record), episodesRows.Err()
	}
	return normalizedTVRecord(record), episodesRows.Err()
}

const insertTVShow = `INSERT INTO tv_metadata(show_id,provider,provider_id,tvdb_id,imdb_id,title,original_title,year,overview,genres_json,poster_url,backdrop_url,rating,votes,status,network,cast_json,locked_fields_json,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,datetime('now'))`

func tvShowArgs(record TVRecord) []any {
	record = normalizedTV(record)
	genres, _ := json.Marshal(record.Genres)
	cast, _ := json.Marshal(record.Cast)
	locked, _ := json.Marshal(record.LockedFields)
	return []any{
		record.ShowID, record.Provider, record.ProviderID, strings.TrimSpace(record.TVDBID), strings.TrimSpace(record.IMDbID),
		strings.TrimSpace(record.Title), strings.TrimSpace(record.OriginalTitle), record.Year, strings.TrimSpace(record.Overview),
		string(genres), record.PosterURL, record.BackdropURL, record.Rating, record.Votes,
		strings.TrimSpace(record.Status), strings.TrimSpace(record.Network), string(cast), string(locked),
	}
}

func (r *sqliteRepository) SaveTVRecord(ctx context.Context, record TVRecord) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := saveTVRecordMode(ctx, tx, record, tvSaveManual); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *sqliteRepository) SaveTVTracking(ctx context.Context, record TVRecord, dataAt string, seasons []TVTrackingSeasonInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO tv_tracking(show_id,provider,provider_id,state,data_at,error_message,updated_at) VALUES(?,?,?,'ready',?,'',datetime('now')) ON CONFLICT(show_id) DO UPDATE SET provider=excluded.provider,provider_id=excluded.provider_id,state='ready',data_at=excluded.data_at,error_message='',updated_at=datetime('now')`, record.ShowID, record.Provider, record.ProviderID, dataAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tv_tracking_seasons WHERE show_id=?`, record.ShowID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tv_tracking_episodes WHERE show_id=?`, record.ShowID); err != nil {
		return err
	}
	for _, season := range seasons {
		if season.SeasonNumber < 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tv_tracking_seasons(show_id,season_number,remote_episode_count,data_at) VALUES(?,?,?,?)`, record.ShowID, season.SeasonNumber, len(season.Episodes), dataAt); err != nil {
			return err
		}
		for _, episode := range season.Episodes {
			if episode.SeasonNumber != season.SeasonNumber || episode.EpisodeNumber < 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO tv_tracking_episodes(show_id,season_number,episode_number,title,air_date,is_special,data_at) VALUES(?,?,?,?,?,?,?)`, record.ShowID, season.SeasonNumber, episode.EpisodeNumber, strings.TrimSpace(episode.Title), strings.TrimSpace(episode.AirDate), season.SeasonNumber == 0, dataAt); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) MarkTVTrackingUnavailable(ctx context.Context, showID int64, provider, providerID, message string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO tv_tracking(show_id,provider,provider_id,state,data_at,error_message,updated_at) VALUES(?,?,?,'unavailable','',?,datetime('now')) ON CONFLICT(show_id) DO UPDATE SET provider=excluded.provider,provider_id=excluded.provider_id,state='unavailable',error_message=excluded.error_message,updated_at=datetime('now')`, showID, provider, providerID, strings.TrimSpace(message))
	return err
}

func (r *sqliteRepository) ReplaceTVRecord(ctx context.Context, record TVRecord) (TVRecord, error) {
	if strings.TrimSpace(record.Title) == "" {
		return TVRecord{}, errors.New("TV show title is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return TVRecord{}, err
	}
	defer tx.Rollback()
	if err := saveTVRecordMode(ctx, tx, record, tvSaveProvider); err != nil {
		return TVRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return TVRecord{}, err
	}
	return r.GetTVRecord(ctx, record.ShowID)
}

// saveTVRecord is used by the direct candidate selection transaction. Its
// provider mode preserves the persisted field locks while replacing unlocked
// provider values.
func saveTVRecord(ctx context.Context, tx *sql.Tx, record TVRecord) error {
	return saveTVRecordMode(ctx, tx, record, tvSaveProvider)
}

func saveTVRecordMode(ctx context.Context, tx *sql.Tx, record TVRecord, mode tvSaveMode) error {
	locks, err := validatedTVLocks(record.LockedFields)
	if err != nil {
		return err
	}
	preserveLocks := locks == nil || mode == tvSaveProvider || (mode == tvSaveManual && record.Provider == "nfo")
	hadEpisodes := record.Episodes != nil
	record.LockedFields = locks
	record = normalizedTV(record)
	genres, _ := json.Marshal(record.Genres)
	cast, _ := json.Marshal(record.Cast)
	locked, _ := json.Marshal(record.LockedFields)
	// A show detail request can finish reading NFO after a user has saved a draft.
	result, err := tx.ExecContext(ctx, `INSERT INTO tv_metadata(show_id,provider,provider_id,tvdb_id,imdb_id,title,original_title,year,overview,genres_json,poster_url,backdrop_url,rating,votes,status,network,cast_json,locked_fields_json,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,datetime('now')) ON CONFLICT(show_id) DO UPDATE SET `+tvUpdateColumns(mode, preserveLocks)+` WHERE excluded.provider <> 'nfo' OR tv_metadata.title = ''`, record.ShowID, record.Provider, record.ProviderID, strings.TrimSpace(record.TVDBID), strings.TrimSpace(record.IMDbID), strings.TrimSpace(record.Title), strings.TrimSpace(record.OriginalTitle), record.Year, strings.TrimSpace(record.Overview), string(genres), record.PosterURL, record.BackdropURL, record.Rating, record.Votes, strings.TrimSpace(record.Status), strings.TrimSpace(record.Network), string(cast), string(locked))
	if err != nil {
		return err
	}

	updated, err := result.RowsAffected()
	if err != nil || updated == 0 {
		return err
	}

	var episodeLocked int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM json_each(locked_fields_json) WHERE value='episodes') FROM tv_metadata WHERE show_id=?`, record.ShowID).Scan(&episodeLocked); err != nil {
		return err
	}
	if episodeLocked != 0 && mode == tvSaveProvider {
		return nil
	}
	if record.Provider == "nfo" {
		for _, season := range record.Seasons {
			if _, err = tx.ExecContext(ctx, `UPDATE tv_seasons SET title=?, overview=? WHERE show_id=? AND season_number=? AND title=''`, season.Title, season.Overview, record.ShowID, season.SeasonNumber); err != nil {
				return err
			}
		}
	} else if (mode == tvSaveProvider || hadEpisodes) && episodeLocked == 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM tv_episode_metadata WHERE show_id=?`, record.ShowID); err != nil {
			return err
		}
		return insertTVEpisodes(ctx, tx, record.ShowID, record.Episodes, false)
	}

	return insertTVEpisodes(ctx, tx, record.ShowID, record.Episodes, record.Provider == "nfo")
}

const insertTVEpisode = `INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,overview,air_date,runtime_minutes,still_url) VALUES(?,?,?,?,?,?,?,?)`

func tvEpisodeArgs(showID int64, episode TVEpisodeDetails) []any {
	return []any{showID, episode.SeasonNumber, episode.EpisodeNumber, strings.TrimSpace(episode.Title), strings.TrimSpace(episode.Overview), strings.TrimSpace(episode.AirDate), episode.RuntimeMinutes, episode.StillURL}
}

func insertTVEpisodes(ctx context.Context, tx *sql.Tx, showID int64, episodes []TVEpisodeDetails, fillMissing bool) error {
	query := insertTVEpisode
	if fillMissing {
		query += ` ON CONFLICT(show_id,season_number,episode_number) DO NOTHING`
	}
	for _, episode := range episodes {
		if _, err := tx.ExecContext(ctx, query, tvEpisodeArgs(showID, episode)...); err != nil {
			return err
		}
	}
	return nil
}

func (r *sqliteRepository) ReplaceTVEpisodes(ctx context.Context, match TVRecord, season int, episode *int, episodes []TVEpisodeDetails) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceTVEpisodes(ctx, tx, match, season, episode, episodes); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceTVEpisodes(ctx context.Context, tx *sql.Tx, match TVRecord, season int, episode *int, episodes []TVEpisodeDetails) error {
	var showID int64
	err := tx.QueryRowContext(ctx, `UPDATE tv_metadata SET updated_at=datetime('now') WHERE show_id=? AND provider=? AND provider_id=? RETURNING show_id`, match.ShowID, match.Provider, match.ProviderID).Scan(&showID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("TV show match changed during scrape")
	}
	if err != nil {
		return err
	}
	var episodeLocked int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM json_each(locked_fields_json) WHERE value='episodes') FROM tv_metadata WHERE show_id=?`, showID).Scan(&episodeLocked); err != nil {
		return err
	}
	if episodeLocked != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tv_episode_metadata WHERE show_id=? AND season_number=? AND (? IS NULL OR episode_number=?)`, showID, season, episode, episode); err != nil {
		return err
	}
	return insertTVEpisodes(ctx, tx, showID, episodes, false)
}

func (r *sqliteRepository) GetArtworkPlan(ctx context.Context, id string) (ArtworkPlan, error) {
	var plan ArtworkPlan
	err := r.db.QueryRowContext(ctx, `SELECT id,media_item_id,state,created_at,COALESCE(index_state,'pending'),COALESCE(index_error,'') FROM artwork_plans WHERE id=?`, id).
		Scan(&plan.ID, &plan.MediaItemID, &plan.State, &plan.CreatedAt, &plan.IndexState, &plan.IndexError)
	if err != nil {
		return ArtworkPlan{}, errors.New("artwork plan not found")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT kind,candidate_id,provider,provider_asset_id,source_url,preview_url,language,likes,width,height,mime_type,target_path FROM artwork_plan_assets WHERE artwork_plan_id=? ORDER BY id`, id)
	if err != nil {
		return ArtworkPlan{}, err
	}
	defer rows.Close()
	plan.Assets = []ArtworkAsset{}
	for rows.Next() {
		var asset ArtworkAsset
		if err := rows.Scan(&asset.Kind, &asset.CandidateID, &asset.Provider, &asset.ProviderAssetID, &asset.SourceURL, &asset.PreviewURL, &asset.Language, &asset.Likes, &asset.Width, &asset.Height, &asset.MimeType, &asset.TargetPath); err != nil {
			return ArtworkPlan{}, err
		}
		asset.WillReplace, asset.Conflict, _ = files.ValidateTarget(asset.TargetPath)
		plan.Assets = append(plan.Assets, asset)
	}
	return plan, rows.Err()
}

func (r *sqliteRepository) SaveArtworkPlan(ctx context.Context, plan ArtworkPlan) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT INTO artwork_plans(id,media_item_id,state) VALUES(?,?,?)`, plan.ID, plan.MediaItemID, plan.State); err != nil {
		return err
	}
	for _, asset := range plan.Assets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO artwork_plan_assets(artwork_plan_id,kind,candidate_id,provider,provider_asset_id,source_url,preview_url,language,likes,width,height,mime_type,target_path) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, plan.ID, asset.Kind, asset.CandidateID, asset.Provider, asset.ProviderAssetID, asset.SourceURL, asset.PreviewURL, asset.Language, asset.Likes, asset.Width, asset.Height, asset.MimeType, asset.TargetPath); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) ReplaceArtworkCandidates(ctx context.Context, itemID int64, provider string, candidates []ArtworkCandidate) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM artwork_candidates WHERE media_item_id=? AND provider=?`, itemID, provider); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO artwork_candidates(id,media_item_id,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, candidate.ID, itemID, provider, candidate.ProviderAssetID, candidate.Kind, candidate.SourceURL, candidate.PreviewURL, candidate.Language, candidate.Likes, candidate.Width, candidate.Height, candidate.MimeType); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func scanArtworkCandidate(scanner interface{ Scan(...any) error }) (ArtworkCandidate, error) {
	var candidate ArtworkCandidate
	err := scanner.Scan(&candidate.ID, &candidate.MediaItemID, &candidate.Provider, &candidate.ProviderAssetID, &candidate.Kind, &candidate.SourceURL, &candidate.PreviewURL, &candidate.Language, &candidate.Likes, &candidate.Width, &candidate.Height, &candidate.MimeType)
	return candidate, err
}

func (r *sqliteRepository) ListArtworkCandidates(ctx context.Context, itemID int64) ([]ArtworkCandidate, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,media_item_id,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type FROM artwork_candidates WHERE media_item_id=? ORDER BY kind, likes DESC, id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ArtworkCandidate, 0)
	for rows.Next() {
		candidate, err := scanArtworkCandidate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, candidate)
	}
	return items, rows.Err()
}

func (r *sqliteRepository) GetArtworkCandidate(ctx context.Context, id string) (ArtworkCandidate, error) {
	candidate, err := scanArtworkCandidate(r.db.QueryRowContext(ctx, `SELECT id,media_item_id,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type FROM artwork_candidates WHERE id=?`, id))
	if err != nil {
		return ArtworkCandidate{}, errors.New("artwork candidate not found")
	}
	return candidate, nil
}

func (r *sqliteRepository) SetArtworkAsset(ctx context.Context, asset ArtworkAsset, mediaItemID int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO artwork_assets(media_item_id,kind,provider,provider_asset_id,target_path) VALUES(?,?,?,?,?) ON CONFLICT(media_item_id,kind) DO UPDATE SET provider=excluded.provider,provider_asset_id=excluded.provider_asset_id,target_path=excluded.target_path,updated_at=datetime('now')`, mediaItemID, asset.Kind, asset.Provider, asset.ProviderAssetID, asset.TargetPath)
	return err
}

func (r *sqliteRepository) ReplaceTVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int, candidates []TVArtworkCandidate) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM tv_artwork_candidates WHERE show_id=? AND scope=? AND season_number=?`, showID, scope, nullableSeason(seasonNumber)); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tv_artwork_candidates(id,show_id,scope,season_number,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type,sort_order) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, candidate.ID, candidate.ShowID, candidate.Scope, nullableSeason(candidate.SeasonNumber), candidate.Provider, candidate.ProviderAssetID, candidate.Kind, candidate.SourceURL, candidate.PreviewURL, candidate.Language, candidate.Likes, candidate.Width, candidate.Height, candidate.MimeType, candidate.SortOrder); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) ListTVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int) ([]TVArtworkCandidate, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,show_id,scope,season_number,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type,sort_order FROM tv_artwork_candidates WHERE show_id=? AND scope=? AND season_number=? ORDER BY kind, sort_order, id`, showID, scope, nullableSeason(seasonNumber))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TVArtworkCandidate{}
	for rows.Next() {
		candidate, err := scanTVArtworkCandidate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, candidate)
	}
	return items, rows.Err()
}

func (r *sqliteRepository) GetTVArtworkCandidate(ctx context.Context, id string) (TVArtworkCandidate, error) {
	candidate, err := scanTVArtworkCandidate(r.db.QueryRowContext(ctx, `SELECT id,show_id,scope,season_number,provider,provider_asset_id,kind,source_url,preview_url,language,likes,width,height,mime_type,sort_order FROM tv_artwork_candidates WHERE id=?`, id))
	if err != nil {
		return TVArtworkCandidate{}, errors.New("TV artwork candidate not found")
	}
	return candidate, nil
}

func scanTVArtworkCandidate(scanner interface{ Scan(...any) error }) (TVArtworkCandidate, error) {
	var candidate TVArtworkCandidate
	var season sql.NullInt64
	err := scanner.Scan(&candidate.ID, &candidate.ShowID, &candidate.Scope, &season, &candidate.Provider, &candidate.ProviderAssetID, &candidate.Kind, &candidate.SourceURL, &candidate.PreviewURL, &candidate.Language, &candidate.Likes, &candidate.Width, &candidate.Height, &candidate.MimeType, &candidate.SortOrder)
	if season.Valid && season.Int64 >= 0 {
		value := int(season.Int64)
		candidate.SeasonNumber = &value
	}
	return candidate, err
}

func (r *sqliteRepository) SaveTVArtworkPlan(ctx context.Context, plan TVArtworkPlan) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO tv_artwork_plans(id,show_id,state) VALUES(?,?,?)`, plan.ID, plan.ShowID, plan.State); err != nil {
		return err
	}
	for _, asset := range plan.Assets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tv_artwork_plan_assets(artwork_plan_id,scope,season_number,kind,candidate_id,provider,provider_asset_id,source_url,preview_url,language,likes,width,height,mime_type,target_path,target_size,target_modified_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, plan.ID, asset.Scope, nullableSeason(asset.SeasonNumber), asset.Kind, asset.CandidateID, asset.Provider, asset.ProviderAssetID, asset.SourceURL, asset.PreviewURL, asset.Language, asset.Likes, asset.Width, asset.Height, asset.MimeType, asset.TargetPath, asset.TargetSize, asset.TargetModifiedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) GetTVArtworkPlan(ctx context.Context, id string) (TVArtworkPlan, error) {
	var plan TVArtworkPlan
	if err := r.db.QueryRowContext(ctx, `SELECT id,show_id,state,created_at,COALESCE(index_state,'pending'),COALESCE(index_error,'') FROM tv_artwork_plans WHERE id=?`, id).Scan(&plan.ID, &plan.ShowID, &plan.State, &plan.CreatedAt, &plan.IndexState, &plan.IndexError); err != nil {
		return TVArtworkPlan{}, errors.New("TV artwork plan not found")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT scope,season_number,kind,candidate_id,provider,provider_asset_id,source_url,preview_url,language,likes,width,height,mime_type,target_path,target_size,target_modified_at FROM tv_artwork_plan_assets WHERE artwork_plan_id=? ORDER BY id`, id)
	if err != nil {
		return TVArtworkPlan{}, err
	}
	defer rows.Close()
	plan.Assets = []TVArtworkAsset{}
	for rows.Next() {
		var asset TVArtworkAsset
		var season sql.NullInt64
		if err := rows.Scan(&asset.Scope, &season, &asset.Kind, &asset.CandidateID, &asset.Provider, &asset.ProviderAssetID, &asset.SourceURL, &asset.PreviewURL, &asset.Language, &asset.Likes, &asset.Width, &asset.Height, &asset.MimeType, &asset.TargetPath, &asset.TargetSize, &asset.TargetModifiedAt); err != nil {
			return TVArtworkPlan{}, err
		}
		if season.Valid && season.Int64 >= 0 {
			value := int(season.Int64)
			asset.SeasonNumber = &value
		}
		asset.WillReplace, asset.Conflict, _ = files.ValidateTarget(asset.TargetPath)
		plan.Assets = append(plan.Assets, asset)
	}
	return plan, rows.Err()
}

func (r *sqliteRepository) UpdateTVArtworkPlanState(ctx context.Context, id, state string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE tv_artwork_plans SET state=?,applied_at=CASE WHEN ?='applied' THEN datetime('now') ELSE NULL END WHERE id=?`, state, state, id)
	return err
}

func (r *sqliteRepository) ClaimTVArtworkPlan(ctx context.Context, id string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE tv_artwork_plans SET state='queued',applied_at=NULL WHERE id=? AND state='previewed'`, id)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func (r *sqliteRepository) SetTVArtworkAsset(ctx context.Context, asset TVArtworkAsset, showID int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO tv_artwork_assets(show_id,scope,season_number,kind,provider,provider_asset_id,target_path) VALUES(?,?,?,?,?,?,?) ON CONFLICT(show_id,scope,season_number,kind) DO UPDATE SET provider=excluded.provider,provider_asset_id=excluded.provider_asset_id,target_path=excluded.target_path,updated_at=datetime('now')`, showID, asset.Scope, nullableSeason(asset.SeasonNumber), asset.Kind, asset.Provider, asset.ProviderAssetID, asset.TargetPath)
	return err
}

func (r *sqliteRepository) SetTVArtworkAssets(ctx context.Context, assets []TVArtworkAsset, showID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const query = `INSERT INTO tv_artwork_assets(show_id,scope,season_number,kind,provider,provider_asset_id,target_path) VALUES(?,?,?,?,?,?,?) ON CONFLICT(show_id,scope,season_number,kind) DO UPDATE SET provider=excluded.provider,provider_asset_id=excluded.provider_asset_id,target_path=excluded.target_path,updated_at=datetime('now')`
	for _, asset := range assets {
		if _, err := tx.ExecContext(ctx, query, showID, asset.Scope, nullableSeason(asset.SeasonNumber), asset.Kind, asset.Provider, asset.ProviderAssetID, asset.TargetPath); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) SetTVArtworkPlanAssetIdentity(ctx context.Context, planID string, asset TVArtworkAsset) error {
	_, err := r.db.ExecContext(ctx, `UPDATE tv_artwork_plan_assets SET target_size=?,target_modified_at=? WHERE artwork_plan_id=? AND target_path=?`, asset.TargetSize, asset.TargetModifiedAt, planID, asset.TargetPath)
	return err
}

func (r *sqliteRepository) SetTVArtworkPlanIndexState(ctx context.Context, id, state, detail string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE tv_artwork_plans SET index_state=?,index_error=? WHERE id=?`, state, detail, id)
	return err
}

func nullableSeason(season *int) any {
	if season == nil {
		return -1
	}
	return *season
}

func (r *sqliteRepository) UpdateArtworkPlanState(ctx context.Context, id, state string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE artwork_plans SET state=?,applied_at=datetime('now') WHERE id=?`, state, id)
	return err
}

func (r *sqliteRepository) SetArtworkPlanIndexState(ctx context.Context, id, state, detail string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE artwork_plans SET index_state=?,index_error=? WHERE id=?`, state, detail, id)
	return err
}

func (r *sqliteRepository) InsertAuditEntry(ctx context.Context, action string, mediaItemID int64, targetPath, detail string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO audit_entries(action,media_item_id,target_path,detail) VALUES(?,?,?,?)`, action, mediaItemID, targetPath, detail)
	return err
}

func (r *sqliteRepository) InsertTVAuditEntry(ctx context.Context, action string, showID int64, targetPath, detail string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,target_path,detail) VALUES(?,?,?,?)`, action, showID, targetPath, detail)
	return err
}

func normalizedTVRecord(record TVRecord) TVRecord {
	if record.UpdatedAt == "" {
		record.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return normalizedTV(record)
}
