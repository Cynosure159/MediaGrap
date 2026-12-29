package library

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"golang.org/x/sys/unix"
)

var videoExtensions = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true}
var sidecarExtensions = map[string]string{".nfo": "nfo", ".jpg": "image", ".jpeg": "image", ".png": "image", ".webp": "image"}
var yearPattern = regexp.MustCompile(`(?i)[. _\-\[(](19\d{2}|20\d{2})[. _\-\])]`)
var seasonDirectoryPattern = regexp.MustCompile(`(?i)^(?:season[ ._-]*)?s?(\d{1,2})$`)
var episodePattern = regexp.MustCompile(`(?i)(?:^|[. _-])s(\d{1,2})e(\d{1,3})(?:e(\d{1,3}))?(?:$|[. _-])`)
var episodeXPattern = regexp.MustCompile(`(?i)(?:^|[. _-])(\d{1,2})x(\d{1,3})(?:-(\d{1,3}))?(?:$|[. _-])`)
var numericEpisodePattern = regexp.MustCompile(`^(\d{1,3})(?:-(\d{1,3}))?$`)

type Source struct {
	ID                      int64                 `json:"id"`
	Name                    string                `json:"name"`
	RootPath                string                `json:"rootPath"`
	SourceType              string                `json:"sourceType"`
	RecognitionMode         string                `json:"recognitionMode"`
	Enabled                 bool                  `json:"enabled"`
	ItemCount               int                   `json:"itemCount"`
	Writable                bool                  `json:"writable"`
	WriteBlocked            bool                  `json:"writeBlocked"`
	Permissions             string                `json:"permissions"`
	RecognitionExamples     []RecognitionExample  `json:"recognitionExamples"`
	ExclusionRules          []SourceExclusionRule `json:"exclusionRules"`
	ScanMode                string                `json:"scanMode"`
	ScheduleEnabled         bool                  `json:"scheduleEnabled"`
	ScheduleIntervalMinutes int                   `json:"scheduleIntervalMinutes"`
	NextScanAt              string                `json:"nextScanAt,omitempty"`
	LastScanAt              string                `json:"lastScanAt,omitempty"`
}

type SourceExclusionRule struct {
	ID        int64  `json:"id,omitempty"`
	MatchKind string `json:"matchKind"`
	Pattern   string `json:"pattern"`
}

type RecognitionExample struct {
	Path       string `json:"path"`
	ResultKey  string `json:"resultKey"`
	Result     string `json:"result"`
	Confidence string `json:"confidence"`
}

type SourceDiscoveryPolicy struct {
	SourceType      string                `json:"sourceType"`
	RecognitionMode string                `json:"recognitionMode,omitempty"`
	ExclusionRules  []SourceExclusionRule `json:"exclusionRules"`
}

type TVDiscoveryCandidate struct {
	MediaItemID  int64  `json:"mediaItemId"`
	SourceID     int64  `json:"sourceId"`
	RelativePath string `json:"relativePath"`
	TitleHint    string `json:"titleHint"`
	ShowPath     string `json:"showPath"`
	ShowTitle    string `json:"showTitle"`
	ShowYear     *int   `json:"showYear,omitempty"`
	SeasonNumber int    `json:"seasonNumber"`
	EpisodeStart int    `json:"episodeStart"`
	EpisodeEnd   int    `json:"episodeEnd"`
	State        string `json:"state"`
	Ambiguous    bool   `json:"ambiguous"`
	Writable     bool   `json:"writable"`
}

type SourcePolicy struct {
	ScanMode                string `json:"scanMode"`
	ScheduleEnabled         bool   `json:"scheduleEnabled"`
	ScheduleIntervalMinutes int    `json:"scheduleIntervalMinutes"`
}
type MediaItem struct {
	ID           int64     `json:"id"`
	SourceID     int64     `json:"sourceId"`
	RelativePath string    `json:"relativePath"`
	TitleHint    string    `json:"titleHint"`
	YearHint     *int      `json:"yearHint"`
	Year         *int      `json:"year,omitempty"`
	Title        string    `json:"title,omitempty"`
	PosterURL    string    `json:"posterUrl,omitempty"`
	LocalPoster  bool      `json:"localPoster"`
	FileSize     int64     `json:"fileSize"`
	ModifiedAt   string    `json:"modifiedAt"`
	Sidecars     []Sidecar `json:"sidecars"`
}
type MediaLocation struct {
	Item         MediaItem
	AbsolutePath string
	Writable     bool
	WriteBlocked bool
}
type Sidecar struct {
	RelativePath string `json:"relativePath"`
	Kind         string `json:"kind"`
	// Valid is omitted for the usual valid case. A false value is explicit so
	// old clients and fixtures continue to treat existing sidecars as ready.
	Valid *bool `json:"valid,omitempty"`
}
type Job = jobs.Job
type JobEvent = jobs.Event
type Page struct {
	Items    []MediaItem `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize"`
}
type TVShow struct {
	AddedAt        string `json:"addedAt"`
	LatestAirDate  string `json:"latestAirDate,omitempty"`
	TrackingState  string `json:"trackingState,omitempty"`
	TrackingDataAt string `json:"trackingDataAt,omitempty"`
	ID             int64  `json:"id"`
	SourceID       int64  `json:"sourceId"`
	RelativePath   string `json:"relativePath"`
	TitleHint      string `json:"titleHint"`
	Title          string `json:"title,omitempty"`
	OriginalTitle  string `json:"originalTitle,omitempty"`
	ProviderID     string `json:"providerId,omitempty"`
	TVDBID         string `json:"tvdbId,omitempty"`
	IMDbID         string `json:"imdbId,omitempty"`
	YearHint       *int   `json:"yearHint"`
	Year           *int   `json:"year,omitempty"`
	EpisodeCount   int    `json:"episodeCount"`
	SeasonCount    int    `json:"seasonCount"`
	PosterURL      string `json:"posterUrl,omitempty"`
}
type TVEpisode struct {
	MediaItem
	SeasonNumber int `json:"seasonNumber"`
	EpisodeStart int `json:"episodeStart"`
	EpisodeEnd   int `json:"episodeEnd"`
}
type TVShowDetail struct {
	Show         TVShow      `json:"show"`
	Episodes     []TVEpisode `json:"episodes"`
	Artwork      []TVArtwork `json:"artwork"`
	Writable     bool        `json:"writable"`
	WriteBlocked bool        `json:"writeBlocked"`
}
type TVArtwork struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	RelativePath string `json:"relativePath"`
}

type Service struct {
	db               *sql.DB
	repo             Repository
	roots            []string
	tvJobRoots       []tvJobRootAnchor
	locks            sync.Map
	inspectionLocks  sync.Map
	logger           *slog.Logger
	jobs             *jobs.Service
	prober           mediaProber
	readDirectory    func(string) ([]fs.DirEntry, error)
	scanReaders      int
	metadataHydrator interface {
		PrepareExistingNFO(context.Context, int64, string) (metadata.Record, bool, error)
		HydratePreparedNFO(context.Context, metadata.Record) error
	}
	mediaRefresher interface {
		RefreshMediaItems(context.Context, []int64) error
		RefreshTVShow(context.Context, int64) error
	}
}

func NewService(db *sql.DB, roots []string) *Service {
	logger := slog.Default()
	s := &Service{db: db, repo: NewRepository(db), roots: roots, tvJobRoots: tvJobRootAnchors(roots), logger: logger, jobs: jobs.NewService(db, logger), prober: ffprobeRunner{path: "ffprobe"}, readDirectory: os.ReadDir}
	s.registerScanJobHandler()
	s.registerRenameJobHandler()
	if db != nil {
		if moved, err := s.reconcileTVGrouping(context.Background(), db, nil); err != nil {
			logger.Warn("reconcile legacy TV grouping failed", "error", err)
		} else if moved > 0 {
			logger.Info("legacy TV grouping reconciled", "episode_count", moved)
		}
	}
	return s
}

func (s *Service) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
		s.jobs = jobs.NewService(s.db, logger)
		s.registerScanJobHandler()
		s.registerRenameJobHandler()
	}
}

func (s *Service) registerScanJobHandler() {
	s.jobs.RegisterHandler("source_relocation_preview", s.previewRelocation)
	s.jobs.RegisterHandlerWithProgress("scan", func(ctx context.Context, job jobs.Job, updateProgress jobs.ProgressFunc) error {
		if job.SourceID == nil {
			return errors.New("source id is required for scan job")
		}
		payload := struct {
			Mode           string `json:"mode"`
			AllowEmpty     bool   `json:"allowEmpty"`
			ConfirmedJobID int64  `json:"confirmedJobId,omitempty"`
		}{Mode: "incremental"}
		_ = json.Unmarshal([]byte(job.Payload), &payload)
		return s.scanWithOptions(ctx, job.ID, *job.SourceID, payload.Mode, updateProgress, payload.AllowEmpty)
	})
}

func (s *Service) SetMetadataHydrator(hydrator interface {
	PrepareExistingNFO(context.Context, int64, string) (metadata.Record, bool, error)
	HydratePreparedNFO(context.Context, metadata.Record) error
}) {
	s.metadataHydrator = hydrator
}

// SetMediaRefresher connects committed write jobs to the optional media
// service. The callback runs after the job transaction has committed and is
// never allowed to replay a filesystem handler.
func (s *Service) SetMediaRefresher(refresher interface {
	RefreshMediaItems(context.Context, []int64) error
	RefreshTVShow(context.Context, int64) error
}) {
	s.mediaRefresher = refresher
	if s.jobs == nil {
		return
	}
	s.jobs.SetTerminalObserver(func(ctx context.Context, job Job) {
		s.refreshCompletedJob(ctx, job)
	})
}

func (s *Service) SetPublicURL(value string) {
	if s.jobs != nil {
		s.jobs.SetPublicURL(value)
	}
}

func (s *Service) refreshCompletedJob(ctx context.Context, job Job) {
	if s.mediaRefresher == nil || job.State == jobs.StateQueued || job.State == jobs.StateRunning {
		return
	}
	var mediaIDs []int64
	var showIDs []int64
	var payload struct {
		PlanID string `json:"planId"`
	}
	_ = json.Unmarshal([]byte(job.Payload), &payload)
	switch job.Kind {
	case "rename_execute":
		var planState, itemsJSON string
		if err := s.db.QueryRowContext(ctx, `SELECT state,items_json FROM rename_plans WHERE id=?`, payload.PlanID).Scan(&planState, &itemsJSON); err == nil {
			var items []struct {
				MediaItemID int64  `json:"mediaItemId"`
				Status      string `json:"status"`
				Operation   string `json:"operation"`
				CurrentPath string `json:"currentPath"`
				PlannedPath string `json:"plannedPath"`
			}
			if json.Unmarshal([]byte(itemsJSON), &items) == nil {
				for _, item := range items {
					if item.MediaItemID < 1 || item.Operation == "keep" || (item.Status != "success" && item.Status != "needs_review") {
						continue
					}
					if planState == "applied" || s.renameItemWasPublished(ctx, payload.PlanID, item.MediaItemID, item.CurrentPath, item.PlannedPath) {
						mediaIDs = appendUniqueID(mediaIDs, item.MediaItemID)
					}
				}
			}
		}
	case "artwork_download":
		var id int64
		var state string
		if err := s.db.QueryRowContext(ctx, `SELECT media_item_id,state FROM artwork_plans WHERE id=?`, payload.PlanID).Scan(&id, &state); err == nil && (state == "applied" || s.artworkWasPublished(ctx, payload.PlanID, "artwork.apply")) {
			mediaIDs = appendUniqueID(mediaIDs, id)
		}
	case "tv_artwork_download":
		var id int64
		var state string
		if err := s.db.QueryRowContext(ctx, `SELECT show_id,state FROM tv_artwork_plans WHERE id=?`, payload.PlanID).Scan(&id, &state); err == nil && (state == "applied" || s.artworkWasPublished(ctx, payload.PlanID, "tv.artwork.apply")) {
			showIDs = appendUniqueID(showIDs, id)
		}
	case "tv_season_scrape":
		var id int64
		if err := s.db.QueryRowContext(ctx, `SELECT show_id FROM tv_season_jobs WHERE job_id=? AND EXISTS (
			SELECT 1 FROM tv_season_job_targets
			WHERE job_id=? AND (
				status='succeeded' OR nfo_written=1 OR
				(status='needs_review' AND error_code IN (
					'publication_uncertain',
					'publication_sync_uncertain',
					'publication_verification_failed',
					'root_changed_after_publication',
					'unresolved_intent'
				))
			)
		)`, job.ID, job.ID).Scan(&id); err == nil {
			showIDs = appendUniqueID(showIDs, id)
		}
	case "tv_batch_fill":
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT show_id FROM tv_batch_job_targets WHERE job_id=? AND (
			status='succeeded' OR nfo_written=1 OR image_written=1 OR
			(status='needs_review' AND error_code IN (
				'publication_uncertain',
				'publication_sync_uncertain',
				'publication_verification_failed',
				'root_changed_after_publication',
				'unresolved_intent',
				'result_commit_failed'
			))
		) ORDER BY show_id`, job.ID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					showIDs = appendUniqueID(showIDs, id)
				}
			}
		}
	case "automation_apply", "automation_task":
		var id int64
		if err := s.db.QueryRowContext(ctx, `SELECT media_id FROM automation_plans WHERE job_id=? AND EXISTS (SELECT 1 FROM automation_operations WHERE plan_id=automation_plans.id AND state='done')`, job.ID).Scan(&id); err == nil {
			mediaIDs = appendUniqueID(mediaIDs, id)
		}
	}
	if len(mediaIDs) > 0 {
		if err := s.mediaRefresher.RefreshMediaItems(ctx, mediaIDs); err != nil {
			s.logger.Warn("media server refresh failed after write job", "job_id", job.ID, "kind", job.Kind, "error", err)
		}
	}
	for _, id := range showIDs {
		if err := s.mediaRefresher.RefreshTVShow(ctx, id); err != nil {
			s.logger.Warn("media server refresh failed after TV write job", "job_id", job.ID, "kind", job.Kind, "show_id", id, "error", err)
		}
	}
}

func appendUniqueID(values []int64, id int64) []int64 {
	if id < 1 {
		return values
	}
	for _, value := range values {
		if value == id {
			return values
		}
	}
	return append(values, id)
}

func (s *Service) artworkWasPublished(ctx context.Context, planID, action string) bool {
	var published bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_entries WHERE action=? AND detail LIKE ?)`, action, "%plan="+planID+"%").Scan(&published); err != nil {
		return false
	}
	return published
}

func (s *Service) renameItemWasPublished(ctx context.Context, planID string, mediaID int64, currentPath, plannedPath string) bool {
	var published bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_entries WHERE action='file_rename' AND media_item_id=? AND detail LIKE ?)`, mediaID, "Plan "+planID+",%").Scan(&published); err == nil && published {
		return true
	}
	if currentPath == plannedPath || plannedPath == "" {
		return false
	}
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE id=? AND relative_path=?)`, mediaID, plannedPath).Scan(&published); err != nil {
		return false
	}
	return published
}

func (s *Service) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.name, s.root_path, s.source_type, s.enabled, s.write_blocked, s.scan_mode, s.schedule_enabled, s.schedule_interval_minutes, COALESCE(s.next_scan_at,''), COALESCE(s.last_scan_at,''), COUNT(m.id) FROM sources s LEFT JOIN media_items m ON m.source_id = s.id AND m.missing = 0 GROUP BY s.id ORDER BY s.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Source{}
	for rows.Next() {
		var source Source
		var enabled int
		var writeBlocked int
		var scheduleEnabled int
		if err := rows.Scan(&source.ID, &source.Name, &source.RootPath, &source.SourceType, &enabled, &writeBlocked, &source.ScanMode, &scheduleEnabled, &source.ScheduleIntervalMinutes, &source.NextScanAt, &source.LastScanAt, &source.ItemCount); err != nil {
			return nil, err
		}
		source.SourceType = normalizeSourceType(source.SourceType)
		source.RecognitionMode = source.SourceType
		source.Enabled = enabled == 1
		source.WriteBlocked = writeBlocked == 1
		source.ScheduleEnabled = scheduleEnabled == 1
		result = append(result, source)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range result {
		result[i].Writable = isWritable(result[i].RootPath)
		result[i].Permissions = sourcePermissions(result[i].RootPath)
		result[i].RecognitionExamples = recognitionExamples(result[i].SourceType)
		rules, err := s.listSourceExclusionRules(ctx, result[i].ID)
		if err != nil {
			return nil, err
		}
		result[i].ExclusionRules = rules
		result[i].Writable = !result[i].WriteBlocked && result[i].Writable
	}
	return result, nil
}

func (s *Service) UpdateSourcePolicy(ctx context.Context, sourceID int64, policy SourcePolicy) (Source, error) {
	if policy.ScanMode != "full" && policy.ScanMode != "incremental" {
		return Source{}, errors.New("scan mode must be full or incremental")
	}
	if policy.ScheduleIntervalMinutes < 15 || policy.ScheduleIntervalMinutes > 10080 {
		return Source{}, errors.New("scan interval must be between 15 and 10080 minutes")
	}
	next := any(nil)
	if policy.ScheduleEnabled {
		next = time.Now().UTC().Add(time.Duration(policy.ScheduleIntervalMinutes) * time.Minute).Format("2006-01-02 15:04:05")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE sources SET scan_mode=?,schedule_enabled=?,schedule_interval_minutes=?,next_scan_at=?,updated_at=datetime('now') WHERE id=?`, policy.ScanMode, policy.ScheduleEnabled, policy.ScheduleIntervalMinutes, next, sourceID)
	if err != nil {
		return Source{}, err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return Source{}, errors.New("source not found")
	}
	sources, err := s.ListSources(ctx)
	if err != nil {
		return Source{}, err
	}
	for _, source := range sources {
		if source.ID == sourceID {
			return source, nil
		}
	}
	return Source{}, errors.New("source not found")
}

func (s *Service) CreateSource(ctx context.Context, name, rootPath string) (Source, error) {
	return s.CreateSourceWithOptions(ctx, name, rootPath, SourceDiscoveryPolicy{SourceType: "mixed"})
}

func (s *Service) CreateSourceWithOptions(ctx context.Context, name, rootPath string, policy SourceDiscoveryPolicy) (Source, error) {
	name = strings.TrimSpace(name)
	rootPath = filepath.Clean(strings.TrimSpace(rootPath))
	if len(name) < 2 || len(name) > 120 {
		return Source{}, errors.New("source name must be 2 to 120 characters")
	}
	if !s.allowed(rootPath) {
		return Source{}, errors.New("source path is outside configured media roots")
	}
	sourceType := normalizeSourceType(policy.SourceType)
	if policy.RecognitionMode != "" {
		sourceType = normalizeSourceType(policy.RecognitionMode)
	}
	if sourceType == "" {
		return Source{}, errors.New("source type must be mixed, movie, or tv")
	}
	info, err := os.Stat(rootPath)
	if err != nil || !info.IsDir() {
		return Source{}, errors.New("source path must be an accessible directory")
	}
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer transaction.Rollback()
	result, err := transaction.ExecContext(ctx, `INSERT INTO sources(name, root_path, source_type) VALUES(?, ?, ?)`, name, rootPath, sourceType)
	if err != nil {
		return Source{}, fmt.Errorf("create source: %w", err)
	}
	id, _ := result.LastInsertId()
	if err := replaceSourceExclusionRules(ctx, transaction, id, policy.ExclusionRules); err != nil {
		return Source{}, err
	}
	if err := transaction.Commit(); err != nil {
		return Source{}, err
	}
	return s.sourceByID(ctx, id)
}

func (s *Service) UpdateSourceDiscovery(ctx context.Context, sourceID int64, policy SourceDiscoveryPolicy) (Source, error) {
	sourceType := normalizeSourceType(policy.SourceType)
	if policy.RecognitionMode != "" {
		sourceType = normalizeSourceType(policy.RecognitionMode)
	}
	if sourceType == "" {
		return Source{}, errors.New("source type must be mixed, movie, or tv")
	}
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer transaction.Rollback()
	result, err := transaction.ExecContext(ctx, `UPDATE sources SET source_type=?, updated_at=datetime('now') WHERE id=?`, sourceType, sourceID)
	if err != nil {
		return Source{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		return Source{}, errors.New("source not found")
	}
	if err := replaceSourceExclusionRules(ctx, transaction, sourceID, policy.ExclusionRules); err != nil {
		return Source{}, err
	}
	if err := transaction.Commit(); err != nil {
		return Source{}, err
	}
	return s.sourceByID(ctx, sourceID)
}

func (s *Service) sourceByID(ctx context.Context, sourceID int64) (Source, error) {
	sources, err := s.ListSources(ctx)
	if err != nil {
		return Source{}, err
	}
	for _, source := range sources {
		if source.ID == sourceID {
			return source, nil
		}
	}
	return Source{}, errors.New("source not found")
}

// DeleteSource removes only MediaGrap's source configuration and its indexed
// records. It never touches the mounted media files themselves.
func (s *Service) DeleteSource(ctx context.Context, sourceID int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sources WHERE id=?`, sourceID)
	if err != nil {
		return fmt.Errorf("delete source: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete source result: %w", err)
	}
	if deleted == 0 {
		return errors.New("source not found")
	}
	s.logger.Info("media source deleted", "source_id", sourceID)
	return nil
}

var ErrScanAlreadyActive = jobs.ErrScanAlreadyActive

// ErrScanNeedsConfirmation is returned when an existing source suddenly
// appears empty. The catalog remains visible and no rows are marked missing
// until the operator explicitly confirms that the source was intentionally
// cleared.
var ErrScanNeedsConfirmation = errors.New("scan_empty_confirmation_required")

var ErrScanSourceUnavailable = errors.New("scan_source_unavailable")

var ErrScanConfirmationNotAvailable = errors.New("scan_confirmation_not_available")

func (s *Service) QueueScan(ctx context.Context, sourceID int64) (Job, error) {
	var mode string
	if err := s.db.QueryRowContext(ctx, `SELECT scan_mode FROM sources WHERE id = ? AND enabled = 1`, sourceID).Scan(&mode); err != nil {
		return Job{}, errors.New("source not found")
	}
	payload, _ := json.Marshal(map[string]string{"mode": mode})
	return s.jobs.QueuePayload(ctx, "scan", &sourceID, payload)
}

// QueuePayload and RegisterJobHandler let adjacent bounded-context services
// use the same durable worker without exposing the jobs implementation to the
// HTTP layer.
func (s *Service) SetOutboxLimit(limit int) { s.jobs.SetOutboxLimit(limit) }

func (s *Service) QueuePayload(ctx context.Context, kind string, sourceID *int64, payload []byte) (Job, error) {
	return s.jobs.QueuePayload(ctx, kind, sourceID, payload)
}

func (s *Service) RegisterJobHandler(kind string, handler func(context.Context, Job, func(int, string)) error) {
	s.jobs.RegisterHandler(kind, handler)
}

func (s *Service) ListJobs(ctx context.Context) ([]Job, error) {
	return s.jobs.List(ctx)
}

func (s *Service) ActiveScans(ctx context.Context, after int64) ([]Job, error) {
	return s.jobs.ActiveScans(ctx, after)
}

func (s *Service) Job(ctx context.Context, id int64) (Job, error) {
	return s.jobs.Get(ctx, id)
}

func (s *Service) CancelJob(ctx context.Context, id int64) (Job, error) {
	return s.jobs.Cancel(ctx, id)
}

func (s *Service) RetryJob(ctx context.Context, id int64) (Job, error) {
	job, err := s.jobs.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if job.Kind == "scan" && job.ErrorMessage == ErrScanNeedsConfirmation.Error() {
		return Job{}, ErrScanConfirmationNotAvailable
	}
	return s.jobs.Retry(ctx, id)
}

// ConfirmEmptyScan queues a second full scan with the explicit empty-source
// acknowledgement. The original paused scan stays in history as the record
// that required confirmation.
func (s *Service) ConfirmEmptyScan(ctx context.Context, jobID int64) (Job, error) {
	if jobID < 1 {
		return Job{}, ErrScanConfirmationNotAvailable
	}
	var sourceID sql.NullInt64
	var state, kind, detail string
	if err := s.db.QueryRowContext(ctx, `SELECT source_id,kind,state,error_message FROM jobs WHERE id=?`, jobID).Scan(&sourceID, &kind, &state, &detail); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Job{}, jobs.ErrJobNotFound
		}
		return Job{}, err
	}
	if kind != "scan" || state != jobs.StateFailed || detail != ErrScanNeedsConfirmation.Error() || !sourceID.Valid || sourceID.Int64 < 1 {
		return Job{}, ErrScanConfirmationNotAvailable
	}
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=? AND enabled=1`, sourceID.Int64).Scan(&root); err != nil {
		return Job{}, ErrScanSourceUnavailable
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return Job{}, ErrScanSourceUnavailable
	}
	payload, _ := json.Marshal(map[string]any{"mode": "full", "allowEmpty": true, "confirmedJobId": jobID})
	return s.jobs.QueuePayload(ctx, "scan", &sourceID.Int64, payload)
}

func (s *Service) JobEventsAfter(ctx context.Context, cursor int64, limit int) ([]JobEvent, error) {
	return s.jobs.EventsAfter(ctx, cursor, limit)
}

func (s *Service) LatestJobEventID(ctx context.Context) (int64, error) {
	return s.jobs.LatestEventID(ctx)
}

type CatalogOptions struct {
	Filter string
	Sort   string
}

func (s *Service) ListMedia(ctx context.Context, query string, page, pageSize int, options ...CatalogOptions) (Page, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	query = strings.TrimSpace(query)
	filter, order := "", "COALESCE(NULLIF(mm.title, ''), m.title_hint) COLLATE NOCASE, m.id"
	if len(options) > 0 {
		switch options[0].Filter {
		case "unscraped":
			filter = " AND NOT EXISTS(SELECT 1 FROM sidecar_assets a WHERE a.media_item_id=m.id AND a.kind='nfo')"
		case "nfo_missing":
			filter = " AND NOT EXISTS(SELECT 1 FROM sidecar_assets a WHERE a.media_item_id=m.id AND a.kind='nfo' AND a.valid=1)"
		case "poster_missing":
			filter = ` AND NOT EXISTS(
				SELECT 1 FROM sidecar_assets a
				JOIN (SELECT 'poster' AS stem UNION ALL SELECT 'folder' UNION ALL SELECT 'cover') names
				WHERE a.media_item_id=m.id AND a.kind='image' AND (
					'/' || a.relative_path LIKE '%/' || names.stem || '.___' OR
					'/' || a.relative_path LIKE '%/' || names.stem || '.____'
				)
			)`
		case "poster_candidates", "remote_poster":
			filter = ` AND EXISTS(
				SELECT 1 FROM artwork_candidates ac
				WHERE ac.media_item_id=m.id AND ac.kind='poster'
			)`
		case "4k":
			filter = " AND (lower(m.relative_path) LIKE '%2160p%' OR lower(m.relative_path) LIKE '%4k%' OR lower(m.relative_path) LIKE '%uhd%')"
		case "1080p":
			filter = " AND (lower(m.relative_path) LIKE '%1080p%' OR lower(m.relative_path) LIKE '%fhd%') AND NOT (lower(m.relative_path) LIKE '%2160p%' OR lower(m.relative_path) LIKE '%4k%' OR lower(m.relative_path) LIKE '%uhd%')"
		}
		switch options[0].Sort {
		case "addedNewest":
			order = "m.discovered_at DESC, m.id DESC"
		case "addedOldest":
			order = "m.discovered_at, m.id"
		case "year":
			order = "COALESCE(mm.year,m.year_hint,0) DESC, m.id"
		case "size":
			order = "m.file_size DESC, m.id"
		}
	}
	pattern := "%" + query + "%"
	where := ` FROM media_items m LEFT JOIN media_metadata mm ON mm.media_item_id = m.id WHERE m.missing = 0 AND (
		m.title_hint LIKE ? COLLATE NOCASE OR
		mm.title LIKE ? COLLATE NOCASE OR
		mm.original_title LIKE ? COLLATE NOCASE OR
		m.relative_path LIKE ? COLLATE NOCASE OR
		mm.provider_id LIKE ? COLLATE NOCASE OR
		CAST(mm.year AS TEXT) LIKE ? OR
		CAST(m.year_hint AS TEXT) LIKE ?
	) AND NOT EXISTS(SELECT 1 FROM tv_episodes e WHERE e.media_item_id=m.id)` + filter
	searchArgs := []any{pattern, pattern, pattern, pattern, pattern, pattern, pattern}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*)"+where, searchArgs...).Scan(&total); err != nil {
		return Page{}, err
	}
	selectArgs := append(append([]any{}, searchArgs...), pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.source_id, m.relative_path, m.title_hint, m.year_hint, m.file_size, m.modified_at, mm.title, mm.poster_url, mm.year`+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", selectArgs...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	items := []MediaItem{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return Page{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if err := rows.Close(); err != nil {
		return Page{}, err
	}
	if err := s.loadIndexedSidecars(ctx, items); err != nil {
		return Page{}, err
	}
	return Page{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) ListTVShows(ctx context.Context, query string) ([]TVShow, error) {
	query = strings.TrimSpace(query)
	pattern := "%" + query + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT sh.id, sh.source_id, sh.relative_path, sh.title_hint, sh.year_hint, meta.year,
		COALESCE(meta.title, ''), COALESCE(meta.original_title, ''), COALESCE(meta.provider_id, ''), COALESCE(meta.tvdb_id, ''), COALESCE(meta.imdb_id, ''),
		COUNT(DISTINCT e.media_item_id), COUNT(DISTINCT e.season_number), sh.created_at, COALESCE(MAX(ep.air_date),''), COALESCE(tt.state,'unknown'), COALESCE(tt.data_at,'')
		FROM tv_shows sh JOIN tv_episodes e ON e.show_id=sh.id JOIN media_items m ON m.id=e.media_item_id
		LEFT JOIN tv_metadata meta ON meta.show_id=sh.id
		LEFT JOIN tv_tracking tt ON tt.show_id=sh.id
        LEFT JOIN tv_episode_metadata ep ON ep.show_id=e.show_id AND ep.season_number=e.season_number AND ep.episode_number BETWEEN e.episode_start AND e.episode_end
		WHERE (m.missing=0 OR tt.show_id IS NOT NULL) AND (
			sh.title_hint LIKE ? COLLATE NOCASE OR meta.title LIKE ? COLLATE NOCASE OR meta.original_title LIKE ? COLLATE NOCASE OR
			sh.relative_path LIKE ? COLLATE NOCASE OR meta.provider_id LIKE ? COLLATE NOCASE OR meta.tvdb_id LIKE ? COLLATE NOCASE OR
			meta.imdb_id LIKE ? COLLATE NOCASE OR CAST(meta.year AS TEXT) LIKE ? OR CAST(sh.year_hint AS TEXT) LIKE ?
		)
		GROUP BY sh.id ORDER BY COALESCE(NULLIF(meta.title, ''), sh.title_hint) COLLATE NOCASE, sh.id`, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shows := []TVShow{}
	for rows.Next() {
		var show TVShow
		if err := rows.Scan(&show.ID, &show.SourceID, &show.RelativePath, &show.TitleHint, &show.YearHint, &show.Year, &show.Title, &show.OriginalTitle, &show.ProviderID, &show.TVDBID, &show.IMDbID, &show.EpisodeCount, &show.SeasonCount, &show.AddedAt, &show.LatestAirDate, &show.TrackingState, &show.TrackingDataAt); err != nil {
			return nil, err
		}
		shows = append(shows, show)
	}
	return shows, rows.Err()
}

func (s *Service) TVShow(ctx context.Context, id int64) (TVShowDetail, error) {
	shows, err := s.ListTVShows(ctx, "")
	if err != nil {
		return TVShowDetail{}, err
	}
	var show *TVShow
	for index := range shows {
		if shows[index].ID == id {
			show = &shows[index]
			break
		}
	}
	if show == nil {
		return TVShowDetail{}, errors.New("TV show not found")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.source_id,m.relative_path,m.title_hint,m.year_hint,m.file_size,m.modified_at,e.season_number,e.episode_start,e.episode_end FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id WHERE e.show_id=? AND m.missing=0 ORDER BY e.season_number,e.episode_start,m.relative_path`, id)
	if err != nil {
		return TVShowDetail{}, err
	}
	defer rows.Close()
	detail := TVShowDetail{Show: *show, Episodes: []TVEpisode{}, Artwork: []TVArtwork{}}
	for rows.Next() {
		var episode TVEpisode
		var year sql.NullInt64
		if err := rows.Scan(&episode.ID, &episode.SourceID, &episode.RelativePath, &episode.TitleHint, &year, &episode.FileSize, &episode.ModifiedAt, &episode.SeasonNumber, &episode.EpisodeStart, &episode.EpisodeEnd); err != nil {
			return TVShowDetail{}, err
		}
		if year.Valid {
			value := int(year.Int64)
			episode.YearHint = &value
		}
		detail.Episodes = append(detail.Episodes, episode)
	}
	if err := rows.Err(); err != nil {
		return TVShowDetail{}, err
	}
	if err := rows.Close(); err != nil {
		return TVShowDetail{}, err
	}
	root := s.sourceRoot(ctx, show.SourceID)
	detail.WriteBlocked = s.sourceWriteBlocked(ctx, show.SourceID)
	detail.Writable = !detail.WriteBlocked && isWritable(root)
	invalid, err := s.invalidEpisodeSidecars(ctx, id)
	if err != nil {
		return TVShowDetail{}, err
	}
	snapshots := newDirectorySnapshotCache(ctx, s.readDirectory)
	for i := range detail.Episodes {
		directory := filepath.Dir(filepath.Join(root, detail.Episodes[i].RelativePath))
		snapshot, snapshotErr := snapshots.snapshot(directory)
		if snapshotErr != nil {
			detail.Episodes[i].Sidecars = []Sidecar{}
			continue
		}
		assets := snapshot.sidecars(root, detail.Episodes[i].RelativePath)
		for j := range assets {
			if invalid[assets[j].RelativePath] {
				assets[j].Valid = new(false)
			}
		}
		detail.Episodes[i].Sidecars = assets
	}
	detail.Artwork = s.tvArtwork(ctx, detail, snapshots)
	return detail, nil
}

func (s *Service) invalidEpisodeSidecars(ctx context.Context, showID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.relative_path FROM sidecar_assets a
		JOIN tv_episodes e ON e.media_item_id = a.media_item_id
		WHERE e.show_id = ? AND a.valid = 0`, showID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	invalid := make(map[string]bool)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		invalid[path] = true
	}
	return invalid, rows.Err()
}

// currentSidecarsForMedia builds a fresh snapshot for live discovery. It shares
// the service's enumeration dependency with scans so scan budgets also detect
// accidental per-video live discovery. Attribution rules remain in the snapshot.
func (s *Service) currentSidecarsForMedia(root, relative string) []Sidecar {
	if root == "" {
		return []Sidecar{}
	}
	entries, _ := s.readDirectory(filepath.Dir(filepath.Join(root, relative)))
	return newDirectorySnapshot(entries).sidecars(root, relative)
}

func (s *Service) sidecarsForMedia(ctx context.Context, id int64, root, relative string) []Sidecar {
	assets := s.currentSidecarsForMedia(root, relative)
	rows, err := s.db.QueryContext(ctx, `SELECT relative_path, valid FROM sidecar_assets WHERE media_item_id=?`, id)
	if err != nil {
		return assets
	}
	defer rows.Close()
	invalid := make(map[string]bool)
	for rows.Next() {
		var path string
		var valid int
		if rows.Scan(&path, &valid) == nil && valid == 0 {
			invalid[path] = true
		}
	}
	for i := range assets {
		if invalid[assets[i].RelativePath] {
			ready := false
			assets[i].Valid = &ready
		}
	}
	return assets
}

func directoryHasOneVideo(entries []os.DirEntry) bool {
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !videoExtensions[strings.ToLower(filepath.Ext(entry.Name()))] || isSampleVideo(entry.Name()) {
			continue
		}
		count++
	}
	return count == 1
}

func (s *Service) tvArtwork(ctx context.Context, detail TVShowDetail, snapshots *directorySnapshotCache) []TVArtwork {
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, detail.Show.SourceID).Scan(&root); err != nil {
		return []TVArtwork{}
	}
	directories := map[string]struct{}{filepath.Join(root, detail.Show.RelativePath): {}}
	for _, episode := range detail.Episodes {
		directories[filepath.Dir(filepath.Join(root, episode.RelativePath))] = struct{}{}
	}
	assets := []TVArtwork{}
	seen := make(map[string]struct{})
	for directory := range directories {
		snapshot, err := snapshots.snapshot(directory)
		if err != nil {
			continue
		}
		for _, entry := range snapshot.entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if sidecarExtensions[strings.ToLower(filepath.Ext(entry.Name()))] != "image" {
				continue
			}
			path := filepath.Join(directory, entry.Name())
			info, statErr := entry.Info()
			if statErr != nil || !info.Mode().IsRegular() {
				continue
			}
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil || !s.allowed(path) {
				continue
			}
			if _, ok := seen[relative]; ok {
				continue
			}
			seen[relative] = struct{}{}
			name := strings.ToLower(strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())))
			kind := "image"
			if name == "poster" || name == "folder" || name == "cover" {
				kind = "poster"
			} else if name == "fanart" || name == "backdrop" || name == "landscape" {
				kind = "fanart"
			}
			assets = append(assets, TVArtwork{ID: base64.RawURLEncoding.EncodeToString([]byte(relative)), Kind: kind, RelativePath: relative})
		}
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].RelativePath < assets[j].RelativePath })
	return assets
}
func (s *Service) Media(ctx context.Context, id int64) (MediaItem, error) {
	row := s.db.QueryRowContext(ctx, `SELECT m.id, m.source_id, m.relative_path, m.title_hint, m.year_hint, m.file_size, m.modified_at, mm.title, mm.poster_url, mm.year FROM media_items m LEFT JOIN media_metadata mm ON mm.media_item_id=m.id WHERE m.id=? AND m.missing=0`, id)
	item, err := scanItem(row)
	if err != nil {
		return MediaItem{}, errors.New("media item not found")
	}
	item.Sidecars = s.sidecarsForMedia(ctx, item.ID, s.sourceRoot(ctx, item.SourceID), item.RelativePath)
	item.LocalPoster = HasLocalArtwork(item.Sidecars, "poster")
	return item, nil
}
func (s *Service) LocateMedia(ctx context.Context, id int64) (MediaLocation, error) {
	item, err := s.Media(ctx, id)
	if err != nil {
		return MediaLocation{}, err
	}
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, item.SourceID).Scan(&root); err != nil {
		return MediaLocation{}, errors.New("media source not found")
	}
	path := filepath.Join(root, item.RelativePath)
	if !s.allowed(path) {
		return MediaLocation{}, errors.New("media path is outside configured roots")
	}
	writeBlocked := s.sourceWriteBlocked(ctx, item.SourceID)
	return MediaLocation{Item: item, AbsolutePath: path, Writable: !writeBlocked && isWritable(root), WriteBlocked: writeBlocked}, nil
}

func (s *Service) Allowed(path string) bool { return s.allowed(path) }

func (s *Service) sourceRoot(ctx context.Context, sourceID int64) string {
	var root string
	_ = s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, sourceID).Scan(&root)
	return root
}

func (s *Service) sourceWriteBlocked(ctx context.Context, sourceID int64) bool {
	var blocked int
	if err := s.db.QueryRowContext(ctx, `SELECT write_blocked FROM sources WHERE id=?`, sourceID).Scan(&blocked); err != nil {
		return true
	}
	return blocked == 1
}

// MetadataSearchHint prefers the movie directory name because it commonly
// contains the release title while the filename often includes codec and group tags.
// Files directly in a source root have no directory hint and use the file-derived one.
func (s *Service) MetadataSearchHint(item MediaItem) (string, *int, string) {
	directory := filepath.Dir(item.RelativePath)
	if directory != "." {
		if title, year := parseHint(filepath.Base(directory)); title != "" {
			return title, year, "parent_directory"
		}
	}
	return item.TitleHint, item.YearHint, "filename"
}

func scanItem(row interface{ Scan(...any) error }) (MediaItem, error) {
	var item MediaItem
	var year sql.NullInt64
	var title, posterURL sql.NullString
	var metadataYear sql.NullInt64
	err := row.Scan(&item.ID, &item.SourceID, &item.RelativePath, &item.TitleHint, &year, &item.FileSize, &item.ModifiedAt, &title, &posterURL, &metadataYear)
	if err != nil {
		return MediaItem{}, err
	}
	if year.Valid {
		v := int(year.Int64)
		item.YearHint = &v
	}
	if metadataYear.Valid {
		v := int(metadataYear.Int64)
		item.Year = &v
	}
	if title.Valid {
		item.Title = title.String
	}
	if posterURL.Valid {
		item.PosterURL = posterURL.String
	}
	return item, nil
}
func (s *Service) loadIndexedSidecars(ctx context.Context, items []MediaItem) error {
	if len(items) == 0 {
		return nil
	}
	placeholders := make([]string, len(items))
	args := make([]any, len(items))
	byID := make(map[int64][]Sidecar, len(items))
	for i, item := range items {
		placeholders[i] = "?"
		args[i] = item.ID
		byID[item.ID] = []Sidecar{}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT media_item_id, relative_path, kind, valid FROM sidecar_assets WHERE media_item_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY media_item_id, relative_path`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var mediaID int64
		var sidecar Sidecar
		var valid int
		if err := rows.Scan(&mediaID, &sidecar.RelativePath, &sidecar.Kind, &valid); err != nil {
			rows.Close()
			return err
		}
		if valid == 0 {
			ready := false
			sidecar.Valid = &ready
		}
		byID[mediaID] = append(byID[mediaID], sidecar)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for i := range items {
		items[i].Sidecars = byID[items[i].ID]
		items[i].LocalPoster = HasLocalArtwork(items[i].Sidecars, "poster")
	}
	return nil
}

func (s *Service) sidecars(ctx context.Context, id int64) ([]Sidecar, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT relative_path,kind FROM sidecar_assets WHERE media_item_id=? ORDER BY relative_path`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Sidecar{}
	for rows.Next() {
		var a Sidecar
		if err := rows.Scan(&a.RelativePath, &a.Kind); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Service) RunWorker(ctx context.Context) {
	schedulerDone := make(chan struct{})
	go func() { s.runScheduler(ctx); close(schedulerDone) }()
	s.jobs.RunWorker(ctx)
	<-schedulerDone
}

func (s *Service) runScheduler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.scheduleDueScans(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scheduleDueScans(ctx)
		}
	}
}

func (s *Service) scheduleDueScans(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,schedule_interval_minutes FROM sources WHERE enabled=1 AND schedule_enabled=1 AND (next_scan_at IS NULL OR next_scan_at<=datetime('now')) AND NOT EXISTS(SELECT 1 FROM jobs WHERE jobs.source_id=sources.id AND jobs.kind='scan' AND jobs.state IN ('queued','running'))`)
	if err != nil {
		return
	}
	type due struct {
		id       int64
		interval int
	}
	items := []due{}
	for rows.Next() {
		var item due
		if rows.Scan(&item.id, &item.interval) == nil {
			items = append(items, item)
		}
	}
	_ = rows.Close()
	for _, item := range items {
		next := time.Now().UTC().Add(time.Duration(item.interval) * time.Minute).Format("2006-01-02 15:04:05")
		result, updateErr := s.db.ExecContext(ctx, `UPDATE sources SET next_scan_at=? WHERE id=? AND schedule_enabled=1 AND (next_scan_at IS NULL OR next_scan_at<=datetime('now'))`, next, item.id)
		if updateErr != nil {
			continue
		}
		changed, _ := result.RowsAffected()
		if changed == 0 {
			continue
		}
		if _, queueErr := s.QueueScan(ctx, item.id); queueErr != nil {
			s.logger.Warn("scheduled scan queue failed", "source_id", item.id, "error", queueErr)
		} else {
			s.logger.Info("scheduled scan queued", "source_id", item.id)
		}
	}
}

// scanProgressFunc reports indexed-item progress. A zero total keeps the job
// indeterminate, which is the only honest display for a first scan.
type scanProgressFunc = func(current, total int, message string)

func (s *Service) scan(ctx context.Context, jobID, sourceID int64, mode string, progress scanProgressFunc) error {
	return s.scanWithOptions(ctx, jobID, sourceID, mode, progress, false)
}

// scanWithOptions performs a complete walk before reconciling the index. An
// empty complete walk over a source with history is ambiguous while a mount
// may be detached, so it pauses the source until the operator confirms deletion.
func (s *Service) scanWithOptions(ctx context.Context, jobID, sourceID int64, mode string, progress scanProgressFunc, allowEmpty bool) error {
	lockValue, _ := s.locks.LoadOrStore(sourceID, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, sourceID).Scan(&root); err != nil {
		return err
	}
	scanConfig, err := s.sourceScanConfig(ctx, sourceID)
	if err != nil {
		return err
	}
	// A rescan of an already indexed source can start determinate: the current
	// non-missing count is a known baseline. First scans stay indeterminate. If
	// the walk discovers more items than the baseline, drop back instead of
	// rendering a >100% bar.
	knownCount := 0
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_items WHERE source_id=? AND missing=0`, sourceID).Scan(&knownCount); err != nil {
		return err
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		// Preserve the catalog and gate every write while the source is offline.
		_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE sources SET write_blocked=1 WHERE id=?`, sourceID)
		if statErr != nil {
			return fmt.Errorf("%w: %v", ErrScanSourceUnavailable, statErr)
		}
		return fmt.Errorf("%w: source root is not a directory", ErrScanSourceUnavailable)
	}
	var lastScanAt string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(last_scan_at,'') FROM sources WHERE id=?`, sourceID).Scan(&lastScanAt); err != nil {
		return err
	}
	trackingEnabled := strings.TrimSpace(lastScanAt) != "" && jobID > 0
	if _, err := s.db.ExecContext(ctx, `DELETE FROM scan_work_items WHERE scan_job_id=?`, jobID); err != nil {
		return err
	}
	// Reconcile absence only after a successful complete walk. Marking the whole
	// source missing first can erase the visible catalog on a failed/offline scan.
	seenAt := time.Now().UTC().Format(time.RFC3339Nano)
	count, added, restored := 0, 0, 0
	total := knownCount
	var lastProgress time.Time
	reportProgress := func(message string, force bool) {
		if progress == nil {
			return
		}
		if !force && count%25 != 0 && time.Since(lastProgress) < time.Second {
			return
		}
		progress(count, total, message)
		lastProgress = time.Now()
	}
	// Directory boundaries still show liveness when few files match or a slow
	// mount leaves batches empty for long stretches.
	reportLiveness := func(message string) {
		if progress != nil && time.Since(lastProgress) >= time.Second {
			progress(count, total, message)
			lastProgress = time.Now()
		}
	}
	if total > 0 {
		reportProgress("Indexing media files", true)
	}
	batch := make([]scanCandidate, 0, scanBatchSize)
	var rootTVHint *scanTVEpisode
	flush := func() error {
		if err := (scanRepository{db: s.db}).applyBatchWithSourceType(ctx, sourceID, seenAt, mode, scanConfig.sourceType, batch); err != nil {
			return err
		}
		if err := s.hydrateScanBatch(ctx, batch); err != nil {
			return err
		}
		if err := s.recordScanWorkItems(ctx, jobID, sourceID, batch, trackingEnabled); err != nil {
			return err
		}
		for _, c := range batch {
			if c.added {
				added++
			}
			if c.restored {
				restored++
			}
		}
		clear(batch)
		batch = batch[:0]
		return nil
	}
	err = walkScanDirectories(ctx, root, s.readDirectory, func(path string, parentHasMain bool) (bool, error) {
		reportLiveness("Indexing media files")
		if scanConfig.excludes(root, path, true) {
			s.logger.Debug("source exclusion skipped directory", "source_id", sourceID, "relative_path", relativePath(root, path))
			return true, nil
		}
		name := strings.ToLower(filepath.Base(path))
		if path == root || (name != "extra" && name != "extras") {
			return false, nil
		}
		supplemental := parentHasMain
		if !supplemental {
			var err error
			supplemental, err = s.indexedSupplementalDirectory(ctx, sourceID, root, path)
			if err != nil {
				return false, err
			}
		}
		if supplemental {
			// Retire historical extras only in successful final reconciliation.
			s.logger.Debug("supplemental directory excluded from catalog", "source_id", sourceID, "job_id", jobID)
		}
		return supplemental, nil
	}, func(directory string, snapshot directorySnapshot) error {
		reportLiveness("Indexing media files")
		// Prepare only a bounded chunk from this snapshot. Do not retain
		// snapshots from multiple directories while readers or the writer run.
		entries := make([]fs.DirEntry, 0, scanBatchSize)
		prepare := func() error {
			candidates := make([]scanCandidate, len(entries))
			if err := readScanBatch(ctx, len(entries), s.readerCount(), func(i int) error {
				var err error
				candidates[i], err = prepareScanCandidate(root, filepath.Join(directory, entries[i].Name()), entries[i], snapshot, scanConfig.sourceType)
				return err
			}); err != nil {
				return err
			}
			for _, candidate := range candidates {
				if candidate.tv != nil && candidate.tv.showPath == "." {
					rootTVHint = candidate.tv
				}
				batch = append(batch, candidate)
				if len(batch) == scanBatchSize {
					if err := flush(); err != nil {
						return err
					}
				}
				count++
				if total > 0 && count > total {
					total = 0
					lastProgress = time.Time{}
				}
				reportProgress("Indexing media files", false)
			}
			entries = entries[:0]
			return nil
		}
		for _, entry := range snapshot.entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 || !videoExtensions[strings.ToLower(filepath.Ext(entry.Name()))] || isSampleVideo(entry.Name()) {
				continue
			}
			if scanConfig.excludes(root, filepath.Join(directory, entry.Name()), false) {
				continue
			}
			entries = append(entries, entry)
			if len(entries) == scanBatchSize-len(batch) {
				if err := prepare(); err != nil {
					return err
				}
			}
		}
		if err := prepare(); err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if count == 0 && knownCount > 0 && !allowEmpty {
		if _, blockErr := s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE sources SET write_blocked=1 WHERE id=?`, sourceID); blockErr != nil {
			return blockErr
		}
		return ErrScanNeedsConfirmation
	}
	reportProgress("Reconciling missing files", true)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	removed, err := s.insertMissingScanWorkItems(ctx, tx, jobID, sourceID, seenAt, trackingEnabled)
	if err != nil {
		return err
	}
	if rootTVHint != nil {
		var assignedRootEpisodes int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_assignments WHERE source_id=? AND show_path='.' AND state='confirmed'`, sourceID).Scan(&assignedRootEpisodes); err != nil {
			return err
		}
		if assignedRootEpisodes == 0 {
			if _, err := ensureScanShow(ctx, tx, sourceID, rootTVHint, true); err != nil {
				return err
			}
		}
	}
	// Incremental scans retain fingerprinted classifications, so repair any
	// previously indexed nested Specials shows atomically with this scan.
	if moved, err := s.reconcileTVGrouping(ctx, tx, &sourceID); err != nil {
		return err
	} else if moved > 0 {
		s.logger.Info("legacy TV grouping reconciled", "job_id", jobID, "source_id", sourceID, "episode_count", moved)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sources SET last_scan_at=datetime('now'),write_blocked=0 WHERE id=?`, sourceID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE jobs SET scan_added=?,scan_restored=?,scan_missing=? WHERE id=?`, added, restored, removed, jobID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.logger.Info("library scan indexed files", "job_id", jobID, "source_id", sourceID, "media_item_count", count, "missing_item_count", removed)
	if progress != nil {
		progress(count, count, "Scan complete")
	}
	return nil
}

func (s *Service) recordSidecarAssets(ctx context.Context, itemID int64, assets []Sidecar) error {
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT s.root_path FROM media_items m JOIN sources s ON s.id=m.source_id WHERE m.id=?`, itemID).Scan(&root); err != nil {
		return err
	}
	markInvalidSidecars(root, assets)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM sidecar_assets WHERE media_item_id=?`, itemID); err != nil {
		return err
	}
	for _, asset := range assets {
		valid := 1
		if asset.Valid != nil && !*asset.Valid {
			valid = 0
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO sidecar_assets(media_item_id,relative_path,kind,valid) VALUES(?,?,?,?)`, itemID, asset.RelativePath, asset.Kind, valid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) sourceWritable(ctx context.Context, sourceID int64) bool {
	var root string
	var blocked int
	if s.db.QueryRowContext(ctx, `SELECT root_path,write_blocked FROM sources WHERE id=?`, sourceID).Scan(&root, &blocked) != nil {
		return false
	}
	return blocked == 0 && isWritable(root)
}
func (s *Service) allowed(path string) bool {
	for _, root := range s.roots {
		relative, err := filepath.Rel(root, path)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
func parseHint(filename string) (string, *int) {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	yearMatch := yearPattern.FindStringSubmatch(" " + name)
	var year *int
	if len(yearMatch) > 1 {
		value := 0
		fmt.Sscanf(yearMatch[1], "%d", &value)
		year = &value
		name = strings.Replace(name, yearMatch[0], " ", 1)
	}
	title := strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(name)
	title = strings.Join(strings.Fields(title), " ")
	return title, year
}

func parseEpisodeHint(filename string) (season, firstEpisode, lastEpisode int, ok bool) {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	match := episodePattern.FindStringSubmatch(name)
	if len(match) == 0 {
		match = episodeXPattern.FindStringSubmatch(name)
	}
	if len(match) == 0 {
		return 0, 0, 0, false
	}
	fmt.Sscanf(match[1], "%d", &season)
	fmt.Sscanf(match[2], "%d", &firstEpisode)
	lastEpisode = firstEpisode
	if len(match) > 3 && match[3] != "" {
		fmt.Sscanf(match[3], "%d", &lastEpisode)
	}
	return season, firstEpisode, lastEpisode, season >= 0 && firstEpisode >= 0 && lastEpisode >= firstEpisode
}

func parseNumericEpisodeHint(relative string) (season, firstEpisode, lastEpisode int, ok bool) {
	name := strings.TrimSuffix(filepath.Base(relative), filepath.Ext(relative))
	match := numericEpisodePattern.FindStringSubmatch(name)
	if len(match) == 0 {
		return 0, 0, 0, false
	}
	seasonMatch := seasonDirectoryPattern.FindStringSubmatch(filepath.Base(filepath.Dir(relative)))
	if len(seasonMatch) < 2 {
		return 0, 0, 0, false
	}
	if _, err := fmt.Sscanf(seasonMatch[1], "%d", &season); err != nil {
		return 0, 0, 0, false
	}
	if _, err := fmt.Sscanf(match[1], "%d", &firstEpisode); err != nil {
		return 0, 0, 0, false
	}
	lastEpisode = firstEpisode
	if len(match) > 2 && match[2] != "" {
		if _, err := fmt.Sscanf(match[2], "%d", &lastEpisode); err != nil {
			return 0, 0, 0, false
		}
	}
	return season, firstEpisode, lastEpisode, lastEpisode >= firstEpisode
}

func tvShowHint(relative string) (string, string, *int) {
	directory := filepath.Dir(relative)
	showDirectory := directory
	// Strip any nested season containers, including nested Specials folders
	// (which may themselves contain season folders). A source-relative
	// top-level Specials directory is a show identity, not a container. The
	// directory supplies identity, not season numbers.
	for showDirectory != "." && showDirectory != string(filepath.Separator) {
		base := filepath.Base(showDirectory)
		if !seasonDirectoryPattern.MatchString(base) && !isNestedSpecialsDirectory(showDirectory) {
			break
		}
		showDirectory = filepath.Dir(showDirectory)
	}
	if showDirectory != "." {
		title, year := parseHint(filepath.Base(showDirectory))
		return showDirectory, title, year
	}
	filename := filepath.Base(relative)
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	match := episodePattern.FindStringIndex(name)
	if match == nil {
		match = episodeXPattern.FindStringIndex(name)
	}
	if match == nil {
		return ".", "", nil
	}
	title, year := parseHint(name[:match[0]])
	return ".", title, year
}

func episodeTitleHint(filename string) string {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	if match := episodePattern.FindStringIndex(name); match != nil {
		return strings.Trim(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(name[match[1]:]), " ")
	}
	if match := episodeXPattern.FindStringIndex(name); match != nil {
		return strings.Trim(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(name[match[1]:]), " ")
	}
	return ""
}

func episodeFilenameShowHint(filename string) (string, *int) {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))
	match := episodePattern.FindStringIndex(name)
	if match == nil {
		match = episodeXPattern.FindStringIndex(name)
	}
	if match == nil {
		return "", nil
	}
	return parseHint(name[:match[0]])
}

func ambiguousEpisodeDirectory(relative string, snapshot directorySnapshot) bool {
	titles := make(map[string]struct{})
	for _, entry := range snapshot.entries {
		if entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 || !videoExtensions[strings.ToLower(filepath.Ext(entry.Name()))] || isSampleVideo(entry.Name()) {
			continue
		}
		if title, _ := episodeFilenameShowHint(entry.Name()); title != "" {
			titles[strings.ToLower(title)] = struct{}{}
		}
	}
	return len(titles) > 1
}

func isWritable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir() && unix.Access(path, unix.W_OK) == nil
}

// ScanForAutomation reuses discovery with the persisted automation job identity.
func (s *Service) ScanForAutomation(ctx context.Context, jobID, sourceID int64, progress func(int, string)) error {
	var adapted scanProgressFunc
	if progress != nil {
		adapted = func(current, _ int, message string) { progress(current, message) }
	}
	return s.scan(ctx, jobID, sourceID, "incremental", adapted)
}
