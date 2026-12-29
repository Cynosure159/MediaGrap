package metadata

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mediagrap/mediagrap/internal/jobs"
)

const TVSeasonJobKind = "tv_season_scrape"
const TVSeasonTargetLimit = 1000

var ErrTVJobConflict = errors.New("TV season job conflicts with current identity, availability, or execution state")
var ErrTVJobLimit = errors.New("TV season jobs support at most 1000 locally indexed episodes")
var ErrTVJobNotFound = errors.New("TV season job not found")
var ErrTVEnqueueChanged = errors.New("the catalog or job database changed during snapshot preparation; retry enqueue")

type TVJobRunner interface {
	RegisterJobHandler(string, func(context.Context, jobs.Job, func(int, string)) error)
	Job(context.Context, int64) (jobs.Job, error)
	OpenTVJobRoot(string) (*os.Root, error)
}

// TVJobService owns only the explicit persisted season scrape-and-write operation.
// Its plans are target rows, never independently applicable browser write plans.
type TVJobService struct {
	db           *sql.DB
	metadata     *Service
	runner       TVJobRunner
	logger       *slog.Logger
	backlogLimit int
}

func NewTVJobService(db *sql.DB, metadata *Service, runner TVJobRunner, logger *slog.Logger) *TVJobService {
	if logger == nil {
		logger = slog.Default()
	}
	s := &TVJobService{db: db, metadata: metadata, runner: runner, logger: logger, backlogLimit: 100000}
	runner.RegisterJobHandler(TVSeasonJobKind, s.run)
	return s
}

func (s *TVJobService) SetBacklogLimit(limit int) {
	if limit > 0 {
		s.backlogLimit = limit
	}
}

type TVJobTarget struct {
	ID            int    `json:"id"`
	Kind          string `json:"kind"`
	MediaItemID   int64  `json:"mediaItemId"`
	EpisodeNumber int    `json:"episodeNumber"`
	TargetPath    string `json:"targetPath"`
	Status        string `json:"status"`
	MetadataSaved bool   `json:"metadataSaved"`
	NFOWritten    bool   `json:"nfoWritten"`
	ErrorMessage  string `json:"errorMessage"`
}

type TVJobSummary struct {
	Job           jobs.Job       `json:"job"`
	ShowID        int64          `json:"showId"`
	SeasonNumber  int            `json:"seasonNumber"`
	Provider      string         `json:"provider"`
	ProviderID    string         `json:"providerId"`
	Counts        map[string]int `json:"counts"`
	NeedsReview   bool           `json:"needsReview"`
	RetryEligible bool           `json:"retryEligible"`
}
type TVJobResult struct {
	TVJobSummary
	Targets []TVJobTarget `json:"targets"`
}

type tvJobSnapshot struct {
	jobID         int64
	invalidated   bool
	SourceID      int64
	SourceCreated string
	RootPath      string
	RootIdentity  string
	ShowID        int64
	ShowCreated   string
	ShowPath      string
	ShowIdentity  string
	Season        int
	Provider      string
	ProviderID    string
	LockedFields  []string
}
type tvTargetSnapshot struct {
	Kind         string
	MediaID      int64
	Episode      int
	MediaPath    string
	MediaCreated string
	MediaBefore  tvFingerprint
	TargetPath   string
	Before       tvFingerprint
	Directories  map[string]string
}
type tvStoredTarget struct {
	TVJobTarget
	snapshot    tvTargetSnapshot
	attempt     int
	invalidated bool
}

func tvHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func tvJSON(value any) (string, string) {
	data, _ := json.Marshal(value)
	return string(data), tvHash(data)
}

func (s *TVJobService) snapshot(ctx context.Context, q tvQuerier, showID int64, season int) (tvJobSnapshot, error) {
	var b tvJobSnapshot
	b.ShowID, b.Season = showID, season
	var locked string
	err := q.QueryRowContext(ctx, `SELECT sh.source_id,s.created_at,s.root_path,sh.created_at,sh.relative_path,tm.provider,tm.provider_id,tm.locked_fields_json FROM tv_shows sh JOIN sources s ON s.id=sh.source_id JOIN tv_metadata tm ON tm.show_id=sh.id WHERE sh.id=? AND s.enabled=1 AND tm.title!=''`, showID).Scan(&b.SourceID, &b.SourceCreated, &b.RootPath, &b.ShowCreated, &b.ShowPath, &b.Provider, &b.ProviderID, &locked)
	if err == nil {
		_ = json.Unmarshal([]byte(locked), &b.LockedFields)
	}
	if err != nil || season < 0 || b.Provider != "tmdb" || strings.TrimSpace(b.ProviderID) == "" {
		return b, ErrTVJobConflict
	}
	return b, nil
}

func (s *TVJobService) Enqueue(ctx context.Context, showID int64, season int) (TVJobResult, error) {
	// Reserve a connection, not a transaction: filesystem work must not hold
	// SQLite write ownership. Changes on any other connection invalidate enqueue.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return TVJobResult{}, err
	}
	defer conn.Close()
	var version int64
	if err = conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version); err != nil {
		return TVJobResult{}, err
	}
	b, err := s.snapshot(ctx, conn, showID, season)
	if err != nil {
		return TVJobResult{}, err
	}
	if _, ok := s.metadata.provider.(TVProvider); !ok {
		return TVJobResult{}, ErrTVJobConflict
	}
	targets, err := s.freeze(ctx, conn, &b)
	if err != nil {
		return TVJobResult{}, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return TVJobResult{}, err
	}
	defer tx.Rollback()
	// First statement takes SQLite's write lane. Snapshot/FS work is outside this transaction.
	result, err := tx.ExecContext(ctx, `INSERT INTO jobs(kind,source_id,state,progress_total,max_retries) SELECT ?,?,'queued',?,2 WHERE NOT EXISTS(SELECT 1 FROM tv_season_jobs b JOIN jobs j ON j.id=b.job_id WHERE b.show_id=? AND b.season_number=? AND (j.state IN ('queued','running') OR b.execution_active=1))`, TVSeasonJobKind, b.SourceID, len(targets), showID, season)
	if err != nil {
		return TVJobResult{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return TVJobResult{}, ErrTVJobConflict
	}
	if err = checkTVEnqueueVersion(ctx, tx, version); err != nil {
		return TVJobResult{}, err
	}
	if err = s.checkBacklog(ctx, tx); err != nil {
		return TVJobResult{}, err
	}
	// Reject a source/provider/catalog mutation that raced snapshot preparation.
	if err = s.checkDatabase(ctx, tx, b, nil); err != nil {
		return TVJobResult{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return TVJobResult{}, err
	}
	data, digest := tvJSON(b)
	if _, err = tx.ExecContext(ctx, `INSERT INTO tv_season_jobs(job_id,source_id,show_id,season_number,snapshot_json,snapshot_hash) VALUES(?,?,?,?,?,?)`, id, b.SourceID, showID, season, data, digest); err != nil {
		return TVJobResult{}, err
	}
	for i, t := range targets {
		if err = s.checkDatabase(ctx, tx, b, &t); err != nil {
			return TVJobResult{}, err
		}
		data, digest = tvJSON(t)
		if _, err = tx.ExecContext(ctx, `INSERT INTO tv_season_job_targets(job_id,target_id,media_item_id,snapshot_json,snapshot_hash) VALUES(?,?,?,?,?)`, id, i+1, t.MediaID, data, digest); err != nil {
			return TVJobResult{}, err
		}
	}
	if err = tvJobEvent(ctx, tx, id, "TV season scrape and NFO write queued"); err != nil {
		return TVJobResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return TVJobResult{}, err
	}
	_ = conn.Close()
	s.logger.Info("TV season job queued", "job_id", id, "show_id", showID, "season_number", season, "target_count", len(targets))
	return s.Result(ctx, id)
}

// Called only after the insertion transaction has acquired write ownership on
// the same connection used to read the preflight version.
func checkTVEnqueueVersion(ctx context.Context, tx *sql.Tx, before int64) error {
	var after int64
	if err := tx.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&after); err != nil {
		return err
	}
	if before != after {
		return ErrTVEnqueueChanged
	}
	return nil
}

func (s *TVJobService) checkBacklog(ctx context.Context, tx *sql.Tx) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM system_events WHERE dispatched_at IS NULL)+(SELECT COUNT(*) FROM webhook_deliveries WHERE state IN ('queued','retry_wait','delivering'))`).Scan(&n); err != nil {
		return err
	}
	if n >= s.backlogLimit {
		return errors.New("integration backlog capacity reached")
	}
	return nil
}
func tvJobEvent(ctx context.Context, tx *sql.Tx, id int64, message string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO job_events(job_id,state,progress_current,progress_total,message) SELECT id,state,progress_current,progress_total,? FROM jobs WHERE id=?`, message, id)
	return err
}

type tvQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *TVJobService) checkDatabase(ctx context.Context, q tvQuerier, b tvJobSnapshot, t *tvTargetSnapshot) error {
	var n int
	if b.jobID != 0 {
		if err := q.QueryRowContext(ctx, `SELECT identity_invalidated FROM tv_season_jobs WHERE job_id=?`, b.jobID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return ErrTVJobConflict
		}
		if t != nil {
			if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_season_job_targets WHERE job_id=? AND media_item_id=? AND identity_invalidated=1`, b.jobID, t.MediaID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return ErrTVJobConflict
			}
		}
	}
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources s JOIN tv_shows sh ON sh.source_id=s.id JOIN tv_metadata tm ON tm.show_id=sh.id WHERE s.id=? AND s.created_at=? AND s.root_path=? AND s.enabled=1 AND sh.id=? AND sh.created_at=? AND sh.relative_path=? AND tm.provider=? AND tm.provider_id=? AND tm.title!=''`, b.SourceID, b.SourceCreated, b.RootPath, b.ShowID, b.ShowCreated, b.ShowPath, b.Provider, b.ProviderID).Scan(&n)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrTVJobConflict
	}
	if t == nil {
		return nil
	}
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_items m JOIN tv_episodes e ON e.media_item_id=m.id WHERE m.id=? AND m.source_id=? AND m.relative_path=? AND m.discovered_at=? AND m.missing=0 AND e.show_id=? AND e.season_number=? AND e.episode_start=?`, t.MediaID, b.SourceID, t.MediaPath, t.MediaCreated, b.ShowID, b.Season, t.Episode).Scan(&n)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrTVJobConflict
	}
	if t.Kind == "season" {
		return checkSeasonNFOOwner(ctx, q, b, t.TargetPath)
	}
	return nil
}

// Each season owns the directory of its first indexed episode. Only the season
// target needs this check, both at enqueue and before publishing a frozen job.
func checkSeasonNFOOwner(ctx context.Context, q tvQuerier, b tvJobSnapshot, target string) error {
	rows, err := q.QueryContext(ctx, `SELECT (
		SELECT m.relative_path FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
		WHERE e.show_id=s.show_id AND e.season_number=s.season_number AND m.source_id=? AND m.missing=0
		ORDER BY e.episode_start,m.relative_path LIMIT 1
	) FROM tv_seasons s WHERE s.show_id=? AND s.season_number<>?`, b.SourceID, b.ShowID, b.Season)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path sql.NullString
		if err := rows.Scan(&path); err != nil {
			return err
		}
		if path.Valid && filepath.Dir(path.String) == filepath.Dir(target) {
			return fmt.Errorf("%w: %w", ErrTVJobConflict, ErrSharedSeasonNFO)
		}
	}
	return rows.Err()
}

func (s *TVJobService) load(ctx context.Context, id int64) (tvJobSnapshot, []tvStoredTarget, bool, error) {
	var b tvJobSnapshot
	var data, digest string
	var active bool
	err := s.db.QueryRowContext(ctx, `SELECT snapshot_json,snapshot_hash,execution_active,identity_invalidated FROM tv_season_jobs WHERE job_id=?`, id).Scan(&data, &digest, &active, &b.invalidated)
	if errors.Is(err, sql.ErrNoRows) {
		return b, nil, false, ErrTVJobNotFound
	}
	if err != nil {
		return b, nil, false, err
	}
	if tvHash([]byte(data)) != digest || json.Unmarshal([]byte(data), &b) != nil {
		return b, nil, false, ErrTVJobConflict
	}
	b.jobID = id
	rows, err := s.db.QueryContext(ctx, `SELECT target_id,snapshot_json,snapshot_hash,status,attempt,metadata_saved,nfo_written,error_code,identity_invalidated FROM tv_season_job_targets WHERE job_id=? ORDER BY target_id`, id)
	if err != nil {
		return b, nil, false, err
	}
	defer rows.Close()
	targets := []tvStoredTarget{}
	for rows.Next() {
		var t tvStoredTarget
		if err = rows.Scan(&t.ID, &data, &digest, &t.Status, &t.attempt, &t.MetadataSaved, &t.NFOWritten, &t.ErrorMessage, &t.invalidated); err != nil {
			return b, nil, false, err
		}
		if tvHash([]byte(data)) != digest || json.Unmarshal([]byte(data), &t.snapshot) != nil {
			return b, nil, false, ErrTVJobConflict
		}
		t.Kind, t.MediaItemID, t.EpisodeNumber, t.TargetPath = t.snapshot.Kind, t.snapshot.MediaID, t.snapshot.Episode, t.snapshot.TargetPath
		if !filepath.IsLocal(t.TargetPath) {
			return b, nil, false, ErrTVJobConflict
		}
		targets = append(targets, t)
	}
	return b, targets, active, rows.Err()
}
func (s *TVJobService) Result(ctx context.Context, id int64) (TVJobResult, error) {
	b, targets, active, err := s.load(ctx, id)
	if err != nil {
		return TVJobResult{}, err
	}
	job, err := s.runner.Job(ctx, id)
	if err != nil {
		return TVJobResult{}, err
	}
	r := TVJobResult{TVJobSummary: TVJobSummary{Job: job, ShowID: b.ShowID, SeasonNumber: b.Season, Provider: b.Provider, ProviderID: b.ProviderID, Counts: map[string]int{"pending": 0, "running": 0, "succeeded": 0, "failed": 0, "needs_review": 0}}, Targets: []TVJobTarget{}}
	eligibleFailures := 0
	for _, t := range targets {
		if t.Status == "failed" && !t.invalidated {
			eligibleFailures++
		}
		r.Targets = append(r.Targets, t.TVJobTarget)
		r.Counts[t.Status]++
	}
	r.NeedsReview = r.Counts["needs_review"] > 0
	r.RetryEligible = tvRetryEligible(job, active || b.invalidated, eligibleFailures)
	if r.RetryEligible {
		var competing int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_season_jobs b JOIN jobs j ON j.id=b.job_id WHERE b.show_id=? AND b.season_number=? AND b.job_id!=? AND (b.execution_active=1 OR j.state IN ('queued','running'))`, b.ShowID, b.Season, id).Scan(&competing); err != nil {
			return TVJobResult{}, err
		}
		r.RetryEligible = competing == 0
	}
	return r, nil
}
func tvRetryState(state string) bool {
	return state == jobs.StateFailed || state == jobs.StateCancelled || state == jobs.StateInterrupted
}
func tvRetryEligible(job jobs.Job, blocked bool, eligibleFailures int) bool {
	return !blocked && eligibleFailures > 0 && tvRetryState(job.State) && job.RetryCount < job.MaxRetries
}
func (s *TVJobService) List(ctx context.Context, showID int64, season int) ([]TVJobSummary, error) {
	rows, err := s.db.QueryContext(ctx, `WITH history AS (
		SELECT * FROM tv_season_jobs WHERE show_id=?1 AND season_number=?2 ORDER BY job_id DESC LIMIT 20
	)
	SELECT j.id,j.kind,j.source_id,j.state,j.progress_current,j.progress_total,j.message,j.error_message,j.payload,
		j.retry_count,j.max_retries,j.created_at,COALESCE(j.started_at,''),COALESCE(j.completed_at,''),j.updated_at,
		json_extract(h.snapshot_json,'$.Provider'),json_extract(h.snapshot_json,'$.ProviderID'),
		h.identity_invalidated OR EXISTS (SELECT 1 FROM tv_season_jobs b JOIN jobs active ON active.id=b.job_id
			WHERE b.show_id=?1 AND b.season_number=?2 AND (b.execution_active=1 OR active.state IN ('queued','running'))),
		COUNT(*) FILTER (WHERE t.status='pending'), COUNT(*) FILTER (WHERE t.status='running'),
		COUNT(*) FILTER (WHERE t.status='succeeded'), COUNT(*) FILTER (WHERE t.status='failed'),
		COUNT(*) FILTER (WHERE t.status='needs_review'), COUNT(*) FILTER (WHERE t.status='failed' AND t.identity_invalidated=0)
	FROM history h JOIN jobs j ON j.id=h.job_id LEFT JOIN tv_season_job_targets t ON t.job_id=h.job_id
	GROUP BY h.job_id ORDER BY h.job_id DESC`, showID, season)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TVJobSummary{}
	for rows.Next() {
		summary := TVJobSummary{ShowID: showID, SeasonNumber: season}
		job := &summary.Job
		var blocked bool
		var pending, running, succeeded, failed, review, eligible int
		if err := rows.Scan(&job.ID, &job.Kind, &job.SourceID, &job.State, &job.ProgressCurrent, &job.ProgressTotal, &job.Message, &job.ErrorMessage, &job.Payload,
			&job.RetryCount, &job.MaxRetries, &job.CreatedAt, &job.StartedAt, &job.CompletedAt, &job.UpdatedAt,
			&summary.Provider, &summary.ProviderID, &blocked, &pending, &running, &succeeded, &failed, &review, &eligible); err != nil {
			return nil, err
		}
		summary.Counts = map[string]int{"pending": pending, "running": running, "succeeded": succeeded, "failed": failed, "needs_review": review}
		summary.NeedsReview = review > 0
		summary.RetryEligible = tvRetryEligible(*job, blocked, eligible)
		items = append(items, summary)
	}
	return items, rows.Err()
}
func (s *TVJobService) RetryFailed(ctx context.Context, id int64) (TVJobResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TVJobResult{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET state='queued',progress_current=(SELECT COUNT(*) FROM tv_season_job_targets WHERE job_id=jobs.id AND status='succeeded'),retry_count=retry_count+1,started_at=NULL,completed_at=NULL,next_run_at=NULL,error_message='',message='TV failed targets retry queued',updated_at=datetime('now') WHERE id=? AND kind=? AND state IN ('failed','cancelled','interrupted') AND retry_count<max_retries AND EXISTS(SELECT 1 FROM tv_season_jobs WHERE job_id=jobs.id AND execution_active=0 AND identity_invalidated=0) AND EXISTS(SELECT 1 FROM tv_season_job_targets WHERE job_id=jobs.id AND status='failed' AND identity_invalidated=0) AND NOT EXISTS(SELECT 1 FROM tv_season_jobs other JOIN jobs j ON j.id=other.job_id JOIN tv_season_jobs own ON own.job_id=jobs.id WHERE other.show_id=own.show_id AND other.season_number=own.season_number AND other.job_id!=own.job_id AND (j.state IN ('queued','running') OR other.execution_active=1))`, id, TVSeasonJobKind)
	if err != nil {
		return TVJobResult{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return TVJobResult{}, ErrTVJobConflict
	}
	if err = s.checkBacklog(ctx, tx); err != nil {
		return TVJobResult{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tv_season_job_targets SET status='pending',attempt=(SELECT retry_count FROM jobs WHERE id=?),error_code='',content='',content_hash='' WHERE job_id=? AND status='failed' AND identity_invalidated=0`, id, id)
	if err != nil {
		return TVJobResult{}, err
	}
	if err = tvJobEvent(ctx, tx, id, "Only safely failed TV targets queued for retry"); err != nil {
		return TVJobResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return TVJobResult{}, err
	}
	s.logger.Info("TV failed targets retry queued", "job_id", id)
	return s.Result(ctx, id)
}

// Recover runs once at startup, before the media runner. In-flight intent is
// ambiguous even when a cancellation already changed the generic job state.
func (s *TVJobService) Recover(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE tv_season_job_targets SET status='needs_review',error_code='interrupted_intent' WHERE status='running'`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tv_season_jobs SET execution_active=0`); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.logger.Info("TV season target recovery completed")
	return nil
}

func (s *TVJobService) canRun(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var state string
	if err := s.db.QueryRowContext(ctx, `SELECT state FROM jobs WHERE id=?`, id).Scan(&state); err != nil {
		return err
	}
	if state != jobs.StateRunning {
		return context.Canceled
	}
	return nil
}
func (s *TVJobService) run(ctx context.Context, job jobs.Job, progress func(int, string)) error {
	result, err := s.db.ExecContext(ctx, `UPDATE tv_season_jobs SET execution_active=1 WHERE job_id=? AND execution_active=0 AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND state='running')`, job.ID, job.ID)
	if err != nil {
		return errors.New("TV execution claim failed")
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return context.Canceled
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Never release the execution guard if an intent cannot be classified.
		tx, e := s.db.BeginTx(cleanup, nil)
		if e != nil {
			return
		}
		defer tx.Rollback()
		if _, e = tx.ExecContext(cleanup, `UPDATE tv_season_job_targets SET status='needs_review',error_code='unresolved_intent' WHERE job_id=? AND status='running'`, job.ID); e != nil {
			return
		}
		if _, e = tx.ExecContext(cleanup, `UPDATE tv_season_jobs SET execution_active=0 WHERE job_id=?`, job.ID); e != nil {
			return
		}
		if e = tx.Commit(); e != nil {
			s.logger.Error("TV execution cleanup requires recovery", "job_id", job.ID)
		}
	}()
	b, targets, _, err := s.load(ctx, job.ID)
	if err != nil {
		return errors.New("TV snapshot unavailable")
	}
	if err = s.canRun(ctx, job.ID); err != nil {
		return err
	}
	provider, ok := s.metadata.provider.(TVProvider)
	if !ok {
		return errors.New("TV provider unavailable")
	}
	if err = s.checkDatabase(ctx, s.db, b, nil); err != nil {
		return s.failPending(ctx, job, "identity_changed")
	}
	s.logger.Info("TV season provider request started", "job_id", job.ID, "show_id", b.ShowID, "season_number", b.Season, "endpoint", "tv_season")
	remote, err := provider.TVSeason(ctx, b.ProviderID, b.Season)
	if s.canRun(ctx, job.ID) != nil {
		return context.Canceled
	}
	if err != nil {
		s.logger.Warn("TV season provider request failed", "job_id", job.ID, "endpoint", "tv_season")
		return s.failPending(ctx, job, "provider_failed")
	}
	s.logger.Info("TV season provider request completed", "job_id", job.ID, "result_count", len(remote), "endpoint", "tv_season")
	episodes := map[int]TVEpisodeDetails{}
	for _, ep := range remote {
		if ep.SeasonNumber == b.Season {
			if _, duplicate := episodes[ep.EpisodeNumber]; duplicate {
				return s.failPending(ctx, job, "provider_ambiguous")
			}
			episodes[ep.EpisodeNumber] = ep
		}
	}
	completed := 0
	for _, t := range targets {
		if t.Status == "succeeded" {
			completed++
		}
	}
	for _, t := range targets {
		if t.Status != "pending" || t.attempt != job.RetryCount {
			continue
		}
		if err = s.canRun(ctx, job.ID); err != nil {
			return err
		}
		if err = s.executeTarget(ctx, job, b, t, episodes); err != nil {
			return err
		}
		completed++
		progress(completed, "TV target processed")
	}
	r, err := s.Result(ctx, job.ID)
	if err != nil {
		return errors.New("TV results unavailable")
	}
	if r.Counts["succeeded"] != len(r.Targets) {
		return errors.New("TV season operation has incomplete targets; inspect results")
	}
	return nil
}
func (s *TVJobService) failPending(ctx context.Context, job jobs.Job, code string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tv_season_job_targets SET status='failed',error_code=? WHERE job_id=? AND status='pending' AND attempt=? AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND state='running')`, code, job.ID, job.RetryCount, job.ID)
	if err != nil {
		return errors.New("TV result persistence failed")
	}
	return fmt.Errorf("TV season operation failed: %s", code)
}
