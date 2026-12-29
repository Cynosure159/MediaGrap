package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

const TVBatchJobKind = "tv_batch_fill"
const tvBatchPlanTTL = 15 * time.Minute
const tvBatchTargetLimit = 2000

var (
	ErrTVBatchNotFound     = errors.New("TV batch plan or job not found")
	ErrTVBatchConflict     = errors.New("TV batch target conflicts with the current catalog or filesystem")
	ErrTVBatchExpired      = errors.New("TV batch preview has expired")
	ErrTVBatchNoExecutable = errors.New("TV batch has no executable targets")
)

// TVBatchRunner is deliberately small so the batch service can use the same
// durable worker as scans and season jobs without depending on library internals.
type TVBatchRunner interface {
	RegisterJobHandler(string, func(context.Context, jobs.Job, func(int, string)) error)
	Job(context.Context, int64) (jobs.Job, error)
	OpenTVJobRoot(string) (*os.Root, error)
}

type tvBatchQueue interface {
	QueuePayload(context.Context, string, *int64, []byte) (jobs.Job, error)
}

type TVBatchTargetRequest struct {
	ShowID       int64    `json:"showId"`
	Scope        string   `json:"scope"`
	SeasonNumber *int     `json:"seasonNumber,omitempty"`
	EpisodeID    int64    `json:"episodeId,omitempty"`
	NFO          bool     `json:"nfo"`
	ArtworkKinds []string `json:"artworkKinds,omitempty"`
}

type TVBatchPlanTarget struct {
	ID            int    `json:"id"`
	ShowID        int64  `json:"showId"`
	MediaItemID   int64  `json:"mediaItemId,omitempty"`
	TargetKind    string `json:"targetKind"`
	AssetKind     string `json:"assetKind,omitempty"`
	Scope         string `json:"scope"`
	SeasonNumber  *int   `json:"seasonNumber,omitempty"`
	EpisodeNumber *int   `json:"episodeNumber,omitempty"`
	TargetPath    string `json:"targetPath"`
	SourceURL     string `json:"sourceUrl,omitempty"`
	Provider      string `json:"provider,omitempty"`
	ProviderAsset string `json:"providerAssetId,omitempty"`
	MimeType      string `json:"mimeType,omitempty"`
	Status        string `json:"status"`
	ConflictCode  string `json:"conflictCode,omitempty"`
	WillCreate    bool   `json:"willCreate"`
	ReviewURL     string `json:"reviewUrl,omitempty"`
	ErrorCode     string `json:"errorCode,omitempty"`
	MetadataSaved bool   `json:"metadataSaved,omitempty"`
	NFOWritten    bool   `json:"nfoWritten,omitempty"`
	ImageWritten  bool   `json:"imageWritten,omitempty"`
	Attempt       int    `json:"attempt,omitempty"`
}

type TVBatchPlan struct {
	ID         string              `json:"id"`
	State      string              `json:"state"`
	SourceID   int64               `json:"sourceId"`
	CreatedAt  string              `json:"createdAt"`
	ExpiresAt  string              `json:"expiresAt"`
	Executable int                 `json:"executable"`
	Conflicts  int                 `json:"conflicts"`
	Targets    []TVBatchPlanTarget `json:"targets"`
}

type TVBatchJobSummary struct {
	Job           jobs.Job       `json:"job"`
	PlanID        string         `json:"planId"`
	SourceID      int64          `json:"sourceId"`
	Counts        map[string]int `json:"counts"`
	NeedsReview   bool           `json:"needsReview"`
	RetryEligible bool           `json:"retryEligible"`
}

type TVBatchJobResult struct {
	TVBatchJobSummary
	Targets []TVBatchPlanTarget `json:"targets"`
}

type tvBatchSnapshot struct {
	SourceID        int64  `json:"sourceId"`
	SourceCreated   string `json:"sourceCreated"`
	RootPath        string `json:"rootPath"`
	RootIdentity    string `json:"rootIdentity"`
	ShowID          int64  `json:"showId"`
	ShowCreated     string `json:"showCreated"`
	ShowPath        string `json:"showPath"`
	ShowIdentity    string `json:"showIdentity"`
	Provider        string `json:"provider"`
	ProviderID      string `json:"providerId"`
	MetadataUpdated string `json:"metadataUpdated"`
}

type tvBatchTargetSnapshot struct {
	ShowID        int64             `json:"showId"`
	MediaItemID   int64             `json:"mediaItemId"`
	TargetKind    string            `json:"targetKind"`
	AssetKind     string            `json:"assetKind"`
	Scope         string            `json:"scope"`
	SeasonNumber  int               `json:"seasonNumber"`
	EpisodeNumber int               `json:"episodeNumber"`
	TargetPath    string            `json:"targetPath"`
	Before        tvFingerprint     `json:"before"`
	Directories   map[string]string `json:"directories"`
	// MetadataBaseline freezes the saved TV scope used to render an NFO. It is
	// checked again immediately before publication so an external season or
	// episode edit cannot be overwritten by a stale batch plan.
	MetadataBaseline string `json:"metadataBaseline,omitempty"`
}

type tvBatchShow struct {
	ID              int64
	SourceID        int64
	SourceCreated   string
	RootPath        string
	RelativePath    string
	CreatedAt       string
	Provider        string
	ProviderID      string
	MetadataUpdated string
	Title           string
	WriteBlocked    bool
}

type TVBatchService struct {
	db           *sql.DB
	metadata     *Service
	runner       TVBatchRunner
	logger       *slog.Logger
	backlogLimit int
}

func NewTVBatchService(db *sql.DB, metadata *Service, runner TVBatchRunner, logger *slog.Logger) *TVBatchService {
	if logger == nil {
		logger = slog.Default()
	}
	s := &TVBatchService{db: db, metadata: metadata, runner: runner, logger: logger, backlogLimit: 100000}
	runner.RegisterJobHandler(TVBatchJobKind, s.run)
	return s
}

func (s *TVBatchService) SetBacklogLimit(limit int) {
	if limit > 0 {
		s.backlogLimit = limit
	}
}

func (s *TVBatchService) Preview(ctx context.Context, requests []TVBatchTargetRequest) (TVBatchPlan, error) {
	if len(requests) == 0 || len(requests) > tvBatchTargetLimit {
		return TVBatchPlan{}, fmt.Errorf("TV batch supports 1 to %d target requests", tvBatchTargetLimit)
	}
	showCache := make(map[int64]tvBatchShow)
	var sourceID int64
	var snapshot *tvBatchSnapshot
	planTargets := make([]TVBatchPlanTarget, 0)
	rows := make([]struct {
		api         TVBatchPlanTarget
		snapshot    tvBatchTargetSnapshot
		content     string
		contentHash string
	}, 0)
	seen := make(map[string]bool)
	nextTargetID := func(target *TVBatchPlanTarget) {
		target.ID = len(planTargets) + 1
	}

	for _, request := range requests {
		if request.ShowID < 1 {
			return TVBatchPlan{}, errors.New("TV show id is required")
		}
		show, ok := showCache[request.ShowID]
		if !ok {
			loaded, err := s.loadBatchShow(ctx, request.ShowID)
			if err != nil {
				return TVBatchPlan{}, err
			}
			show = loaded
			showCache[request.ShowID] = show
		}
		if show.WriteBlocked {
			return TVBatchPlan{}, ErrTVBatchConflict
		}
		if sourceID == 0 {
			sourceID = show.SourceID
		} else if sourceID != show.SourceID {
			return TVBatchPlan{}, errors.New("TV batch targets must use one source")
		}
		if snapshot != nil && snapshot.ShowID != show.ID {
			return TVBatchPlan{}, errors.New("TV batch targets must use one TV show")
		}
		if snapshot == nil {
			root, err := s.runner.OpenTVJobRoot(show.RootPath)
			if err != nil {
				return TVBatchPlan{}, ErrTVBatchConflict
			}
			rootInfo, err := root.Stat(".")
			if err != nil {
				root.Close()
				return TVBatchPlan{}, ErrTVBatchConflict
			}
			rootID, err := tvIdentity(rootInfo)
			if err != nil {
				root.Close()
				return TVBatchPlan{}, err
			}
			showID, err := tvDirectory(root, show.RelativePath)
			root.Close()
			if err != nil {
				return TVBatchPlan{}, err
			}
			snapshot = &tvBatchSnapshot{SourceID: show.SourceID, SourceCreated: show.SourceCreated, RootPath: show.RootPath, RootIdentity: rootID, ShowID: show.ID, ShowCreated: show.CreatedAt, ShowPath: show.RelativePath, ShowIdentity: showID, Provider: show.Provider, ProviderID: show.ProviderID, MetadataUpdated: show.MetadataUpdated}
		}
		if show.Provider != "tmdb" || strings.TrimSpace(show.ProviderID) == "" || strings.TrimSpace(show.Title) == "" {
			// Keep the target visible in preview so the user can understand why it
			// is outside the executable range.
			for _, target := range s.unmatchedTargets(request, show) {
				if !seen[target.TargetPath] {
					seen[target.TargetPath] = true
					target.Status = "conflict"
					target.ConflictCode = "unmatched"
					nextTargetID(&target)
					rows = append(rows, struct {
						api                  TVBatchPlanTarget
						snapshot             tvBatchTargetSnapshot
						content, contentHash string
					}{api: target})
					planTargets = append(planTargets, target)
				}
			}
			continue
		}
		resolved, err := s.expandBatchRequest(ctx, request, show)
		if err != nil {
			return TVBatchPlan{}, err
		}
		for _, item := range resolved {
			if seen[item.api.TargetPath] {
				item.api.Status, item.api.ConflictCode = "conflict", "duplicate_target"
				nextTargetID(&item.api)
				rows = append(rows, struct {
					api                  TVBatchPlanTarget
					snapshot             tvBatchTargetSnapshot
					content, contentHash string
				}{api: item.api, snapshot: item.snapshot})
				continue
			}
			root, rootErr := s.runner.OpenTVJobRoot(show.RootPath)
			if rootErr != nil {
				return TVBatchPlan{}, ErrTVBatchConflict
			}
			status, code, willCreate, inspectErr := inspectBatchMissing(root, item.api.TargetPath)
			if inspectErr == nil {
				item.snapshot.Directories, inspectErr = batchDirectoryIdentities(root, item.api.TargetPath)
			}
			root.Close()
			item.api.Status, item.api.ConflictCode, item.api.WillCreate = status, code, willCreate
			if inspectErr != nil {
				return TVBatchPlan{}, inspectErr
			}
			// Existing regular files are deliberately outside this first
			// missing-only batch. They do not become executable or conflict rows.
			if item.api.Status == "skipped" {
				continue
			}
			seen[item.api.TargetPath] = true
			if item.api.Status == "executable" {
				if item.api.TargetKind == "artwork" {
					if err := validateArtworkSource(item.api.Provider, item.api.SourceURL); err != nil {
						item.api.Status, item.api.ConflictCode = "conflict", "invalid_artwork_source"
					}
				} else if item.content == "" {
					item.api.Status, item.api.ConflictCode = "conflict", "content_unavailable"
				}
			}
			nextTargetID(&item.api)
			rows = append(rows, struct {
				api                  TVBatchPlanTarget
				snapshot             tvBatchTargetSnapshot
				content, contentHash string
			}{api: item.api, snapshot: item.snapshot, content: item.content, contentHash: item.contentHash})
			planTargets = append(planTargets, item.api)
		}
	}
	if snapshot == nil {
		return TVBatchPlan{}, ErrTVBatchConflict
	}
	planID := uuid.NewString()
	created := time.Now().UTC()
	plan := TVBatchPlan{ID: planID, State: "previewed", SourceID: sourceID, CreatedAt: created.Format(time.RFC3339), ExpiresAt: created.Add(tvBatchPlanTTL).Format(time.RFC3339), Targets: planTargets}
	for _, target := range planTargets {
		if target.Status == "executable" {
			plan.Executable++
		} else if target.Status == "conflict" {
			plan.Conflicts++
		}
	}
	snapshotJSON, snapshotHash := tvJSON(snapshot)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TVBatchPlan{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO tv_batch_plans(id,state,source_id,snapshot_json,snapshot_hash,expires_at) VALUES(?,?,?,?,?,?)`, planID, plan.State, sourceID, snapshotJSON, snapshotHash, plan.ExpiresAt); err != nil {
		return TVBatchPlan{}, err
	}
	for index, row := range rows {
		data, digest := tvJSON(row.snapshot)
		if _, err = tx.ExecContext(ctx, `INSERT INTO tv_batch_plan_targets(plan_id,target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,source_url,provider,provider_asset_id,mime_type,snapshot_json,snapshot_hash,status,conflict_code,content,content_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, planID, index+1, row.api.ShowID, row.api.MediaItemID, row.api.TargetKind, row.api.AssetKind, row.api.Scope, intValue(row.api.SeasonNumber, -1), intValue(row.api.EpisodeNumber, -1), row.api.TargetPath, row.api.SourceURL, row.api.Provider, row.api.ProviderAsset, row.api.MimeType, data, digest, row.api.Status, row.api.ConflictCode, row.content, row.contentHash); err != nil {
			return TVBatchPlan{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,target_path,detail) VALUES('tv.batch.preview',?,?,?)`, snapshot.ShowID, snapshot.ShowPath, fmt.Sprintf("TV batch preview %s executable=%d conflicts=%d", planID, plan.Executable, plan.Conflicts)); err != nil {
		return TVBatchPlan{}, err
	}
	if err = tx.Commit(); err != nil {
		return TVBatchPlan{}, err
	}
	s.logger.Info("TV batch preview created", "plan_id", planID, "source_id", sourceID, "executable", plan.Executable, "conflicts", plan.Conflicts)
	return plan, nil
}

type tvBatchResolvedTarget struct {
	api                  TVBatchPlanTarget
	snapshot             tvBatchTargetSnapshot
	content, contentHash string
}

func (s *TVBatchService) unmatchedTargets(request TVBatchTargetRequest, show tvBatchShow) []TVBatchPlanTarget {
	kind := "nfo"
	if len(request.ArtworkKinds) > 0 {
		kind = "artwork"
	}
	return []TVBatchPlanTarget{{ShowID: show.ID, TargetKind: kind, Scope: request.Scope, TargetPath: filepath.Join(show.RelativePath, "tvshow.nfo")}}
}

func (s *TVBatchService) expandBatchRequest(ctx context.Context, request TVBatchTargetRequest, show tvBatchShow) ([]tvBatchResolvedTarget, error) {
	scope := request.Scope
	if scope == "" {
		scope = "show"
	}
	if scope != "show" && scope != "season" && scope != "episode" {
		return nil, errors.New("TV batch scope must be show, season, or episode")
	}
	wantNFO := request.NFO
	if !wantNFO && len(request.ArtworkKinds) == 0 {
		wantNFO = true
	}
	items := make([]tvBatchResolvedTarget, 0)
	root, err := s.runner.OpenTVJobRoot(show.RootPath)
	if err != nil {
		return nil, ErrTVBatchConflict
	}
	defer root.Close()
	record, err := s.metadata.TVRecord(ctx, show.ID)
	if err != nil {
		return nil, err
	}
	addNFO := func(mediaID int64, kind string, season, episode int, target string) error {
		content, err := tvNFOContent(record, TVNFOInput{MediaItemID: mediaID, Kind: kind, SeasonNumber: season, EpisodeNumber: episode})
		if err != nil {
			return err
		}
		baseline, err := tvBatchMetadataBaseline(record, kind, season, episode)
		if err != nil {
			return err
		}
		sn, en := season, episode
		returnItems := tvBatchResolvedTarget{api: TVBatchPlanTarget{ShowID: show.ID, MediaItemID: mediaID, TargetKind: "nfo", Scope: scope, SeasonNumber: optionalInt(season, kind == "show"), EpisodeNumber: optionalInt(episode, kind == "show" || kind == "season"), TargetPath: target}, snapshot: tvBatchTargetSnapshot{ShowID: show.ID, MediaItemID: mediaID, TargetKind: "nfo", Scope: scope, SeasonNumber: sn, EpisodeNumber: en, TargetPath: target, MetadataBaseline: baseline}, content: string(content), contentHash: tvHash(content)}
		items = append(items, returnItems)
		return nil
	}
	if wantNFO {
		switch scope {
		case "show":
			if err := addNFO(0, "show", -1, -1, filepath.Join(show.RelativePath, "tvshow.nfo")); err != nil {
				return nil, err
			}
		case "season":
			seasons, err := s.batchSeasons(ctx, show.ID, request.SeasonNumber)
			if err != nil {
				return nil, err
			}
			for _, season := range seasons {
				mediaID, directory, err := s.batchSeasonDirectory(ctx, show.ID, season, show.RootPath)
				if err != nil {
					return nil, err
				}
				if err := addNFO(mediaID, "season", season, -1, filepath.Join(directory, "season.nfo")); err != nil {
					return nil, err
				}
			}
		case "episode":
			mediaID, season, episode, relative, err := s.batchEpisode(ctx, show.ID, request.EpisodeID)
			if err != nil {
				return nil, err
			}
			target := strings.TrimSuffix(relative, filepath.Ext(relative)) + ".nfo"
			if err := addNFO(mediaID, "episode", season, episode, target); err != nil {
				return nil, err
			}
		}
	}
	if len(request.ArtworkKinds) > 0 {
		if scope != "show" {
			return nil, errors.New("TV batch artwork currently supports show scope only")
		}
		for _, kind := range request.ArtworkKinds {
			kind = strings.ToLower(strings.TrimSpace(kind))
			if kind != "poster" && kind != "fanart" {
				return nil, fmt.Errorf("unsupported TV batch artwork kind %q", kind)
			}
			url := record.PosterURL
			if kind == "fanart" {
				url = record.BackdropURL
			}
			if strings.TrimSpace(url) == "" {
				items = append(items, tvBatchResolvedTarget{api: TVBatchPlanTarget{ShowID: show.ID, TargetKind: "artwork", AssetKind: kind, Scope: scope, TargetPath: filepath.Join(show.RelativePath, kind+".jpg")}, snapshot: tvBatchTargetSnapshot{ShowID: show.ID, TargetKind: "artwork", AssetKind: kind, Scope: scope, TargetPath: filepath.Join(show.RelativePath, kind+".jpg")}})
				continue
			}
			items = append(items, tvBatchResolvedTarget{api: TVBatchPlanTarget{ShowID: show.ID, TargetKind: "artwork", AssetKind: kind, Scope: scope, TargetPath: filepath.Join(show.RelativePath, kind+".jpg"), SourceURL: url, Provider: record.Provider, ProviderAsset: url, MimeType: imageMIME(url)}, snapshot: tvBatchTargetSnapshot{ShowID: show.ID, TargetKind: "artwork", AssetKind: kind, Scope: scope, TargetPath: filepath.Join(show.RelativePath, kind+".jpg")}})
		}
	}
	return items, nil
}

func optionalInt(value int, omit bool) *int {
	if omit {
		return nil
	}
	v := value
	return &v
}

func tvBatchMetadataBaseline(record TVRecord, kind string, season, episode int) (string, error) {
	edit := TVEdit{ShowID: record.ShowID, Kind: kind, SeasonNumber: season, EpisodeNumber: episode}
	return tvBaseline(record, edit)
}

func intValue(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}

func (s *TVBatchService) loadBatchShow(ctx context.Context, showID int64) (tvBatchShow, error) {
	var show tvBatchShow
	var provider, providerID, title, metadataUpdated sql.NullString
	var writeBlocked int
	err := s.db.QueryRowContext(ctx, `SELECT sh.id,sh.source_id,s.created_at,s.root_path,sh.relative_path,sh.created_at,tm.provider,tm.provider_id,tm.title,tm.updated_at,s.write_blocked FROM tv_shows sh JOIN sources s ON s.id=sh.source_id LEFT JOIN tv_metadata tm ON tm.show_id=sh.id WHERE sh.id=? AND s.enabled=1`, showID).Scan(&show.ID, &show.SourceID, &show.SourceCreated, &show.RootPath, &show.RelativePath, &show.CreatedAt, &provider, &providerID, &title, &metadataUpdated, &writeBlocked)
	if errors.Is(err, sql.ErrNoRows) {
		return tvBatchShow{}, ErrTVBatchConflict
	}
	if err != nil {
		return tvBatchShow{}, err
	}
	show.Provider, show.ProviderID, show.Title, show.MetadataUpdated = provider.String, providerID.String, title.String, metadataUpdated.String
	show.WriteBlocked = writeBlocked != 0
	return show, nil
}

func (s *TVBatchService) batchSeasons(ctx context.Context, showID int64, wanted *int) ([]int, error) {
	query := `SELECT DISTINCT season_number FROM tv_episodes WHERE show_id=? ORDER BY season_number`
	args := []any{showID}
	if wanted != nil {
		query = `SELECT DISTINCT season_number FROM tv_episodes WHERE show_id=? AND season_number=? ORDER BY season_number`
		args = append(args, *wanted)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []int{}
	for rows.Next() {
		var value int
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (s *TVBatchService) batchSeasonDirectory(ctx context.Context, showID int64, season int, root string) (int64, string, error) {
	var id int64
	var relative string
	err := s.db.QueryRowContext(ctx, `SELECT m.id,m.relative_path FROM media_items m JOIN tv_episodes e ON e.media_item_id=m.id WHERE e.show_id=? AND e.season_number=? AND m.missing=0 ORDER BY e.episode_start,m.id LIMIT 1`, showID, season).Scan(&id, &relative)
	if err != nil {
		return 0, "", err
	}
	absolute := filepath.Join(root, relative)
	dir, err := filepath.Rel(root, filepath.Dir(absolute))
	if err != nil || !filepath.IsLocal(dir) {
		return 0, "", ErrTVBatchConflict
	}
	return id, dir, nil
}
func (s *TVBatchService) batchEpisode(ctx context.Context, showID, episodeID int64) (int64, int, int, string, error) {
	var id int64
	var season, episode int
	var relative string
	err := s.db.QueryRowContext(ctx, `SELECT m.id,e.season_number,e.episode_start,m.relative_path FROM media_items m JOIN tv_episodes e ON e.media_item_id=m.id WHERE e.show_id=? AND m.id=? AND m.missing=0`, showID, episodeID).Scan(&id, &season, &episode, &relative)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, 0, "", ErrTVBatchConflict
	}
	return id, season, episode, relative, err
}

func inspectBatchMissing(root *os.Root, path string) (string, string, bool, error) {
	if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path {
		return "conflict", "invalid_target", false, nil
	}
	directory := filepath.Dir(path)
	if _, err := tvDirectory(root, directory); err != nil {
		return "conflict", "directory_unavailable", false, nil
	}
	dirInfo, err := root.Stat(directory)
	if err != nil || dirInfo.Mode().Perm()&0200 == 0 {
		return "conflict", "source_read_only", false, nil
	}
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "executable", "", true, nil
	}
	if err != nil {
		return "conflict", "target_unavailable", false, nil
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "conflict", "target_conflict", false, nil
	}
	return "skipped", "already_exists", false, nil
}

func batchDirectoryIdentities(root *os.Root, target string) (map[string]string, error) {
	directories := map[string]string{}
	for path := filepath.Dir(target); ; path = filepath.Dir(path) {
		id, err := tvDirectory(root, path)
		if err != nil {
			return nil, err
		}
		directories[path] = id
		if path == "." {
			break
		}
	}
	return directories, nil
}

func batchDirectoriesMatch(root *os.Root, directories map[string]string) bool {
	for path, expected := range directories {
		id, err := tvDirectory(root, path)
		if err != nil || id != expected {
			return false
		}
	}
	return true
}

func (s *TVBatchService) loadPlan(ctx context.Context, id string) (TVBatchPlan, tvBatchSnapshot, error) {
	var plan TVBatchPlan
	var data, digest string
	err := s.db.QueryRowContext(ctx, `SELECT state,source_id,created_at,expires_at,snapshot_json,snapshot_hash FROM tv_batch_plans WHERE id=?`, id).Scan(&plan.State, &plan.SourceID, &plan.CreatedAt, &plan.ExpiresAt, &data, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return TVBatchPlan{}, tvBatchSnapshot{}, ErrTVBatchNotFound
	}
	if err != nil {
		return TVBatchPlan{}, tvBatchSnapshot{}, err
	}
	plan.ID = id
	var snapshot tvBatchSnapshot
	if tvHash([]byte(data)) != digest || json.Unmarshal([]byte(data), &snapshot) != nil {
		return TVBatchPlan{}, tvBatchSnapshot{}, ErrTVBatchConflict
	}
	if err := s.loadPlanTargets(ctx, &plan); err != nil {
		return TVBatchPlan{}, tvBatchSnapshot{}, err
	}
	return plan, snapshot, nil
}

func (s *TVBatchService) loadPlanTargets(ctx context.Context, plan *TVBatchPlan) error {
	rows, err := s.db.QueryContext(ctx, `SELECT target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,source_url,provider,provider_asset_id,mime_type,status,conflict_code FROM tv_batch_plan_targets WHERE plan_id=? ORDER BY target_id`, plan.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	plan.Targets = []TVBatchPlanTarget{}
	for rows.Next() {
		var t TVBatchPlanTarget
		var season, episode int
		if err := rows.Scan(&t.ID, &t.ShowID, &t.MediaItemID, &t.TargetKind, &t.AssetKind, &t.Scope, &season, &episode, &t.TargetPath, &t.SourceURL, &t.Provider, &t.ProviderAsset, &t.MimeType, &t.Status, &t.ConflictCode); err != nil {
			return err
		}
		if season >= 0 {
			t.SeasonNumber = &season
		}
		if episode >= 0 {
			t.EpisodeNumber = &episode
		}
		t.WillCreate = t.Status == "executable"
		plan.Targets = append(plan.Targets, t)
		if t.Status == "executable" {
			plan.Executable++
		} else if t.Status == "conflict" {
			plan.Conflicts++
		}
	}
	return rows.Err()
}

func (s *TVBatchService) Plan(ctx context.Context, id string) (TVBatchPlan, error) {
	plan, _, err := s.loadPlan(ctx, id)
	return plan, err
}

func (s *TVBatchService) Confirm(ctx context.Context, id string) (TVBatchJobResult, error) {
	return s.ConfirmSelected(ctx, id, nil)
}

func (s *TVBatchService) ConfirmSelected(ctx context.Context, id string, selected []int) (TVBatchJobResult, error) {
	plan, snapshot, err := s.loadPlan(ctx, id)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	if plan.State != "previewed" {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	if expired, _ := time.Parse(time.RFC3339, plan.ExpiresAt); expired.Before(time.Now().UTC()) {
		_, _ = s.db.ExecContext(ctx, `UPDATE tv_batch_plans SET state='expired' WHERE id=? AND state='previewed'`, id)
		return TVBatchJobResult{}, ErrTVBatchExpired
	}
	var writeBlocked int
	if err := s.db.QueryRowContext(ctx, `SELECT write_blocked FROM sources WHERE id=?`, snapshot.SourceID).Scan(&writeBlocked); err != nil || writeBlocked != 0 {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	root, err := s.runner.OpenTVJobRoot(snapshot.RootPath)
	if err != nil {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	defer root.Close()
	rootInfo, err := root.Stat(".")
	if err != nil {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	rootID, err := tvIdentity(rootInfo)
	if err != nil || rootID != snapshot.RootIdentity {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	showID, err := tvDirectory(root, snapshot.ShowPath)
	if err != nil || showID != snapshot.ShowIdentity {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	selectedSet := make(map[int]bool, len(selected))
	for _, targetID := range selected {
		selectedSet[targetID] = true
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	defer tx.Rollback()
	if len(selectedSet) > 0 {
		for _, target := range plan.Targets {
			if target.Status == "executable" && !selectedSet[target.ID] {
				if _, err := tx.ExecContext(ctx, `UPDATE tv_batch_plan_targets SET status='conflict',conflict_code='not_selected' WHERE plan_id=? AND target_id=? AND status='executable'`, id, target.ID); err != nil {
					return TVBatchJobResult{}, err
				}
			}
		}
	}
	metadataChanged := false
	for _, target := range plan.Targets {
		if target.Status != "executable" || (len(selectedSet) > 0 && !selectedSet[target.ID]) {
			continue
		}
		var targetSnapshotJSON, targetSnapshotHash string
		if err := tx.QueryRowContext(ctx, `SELECT snapshot_json,snapshot_hash FROM tv_batch_plan_targets WHERE plan_id=? AND target_id=?`, id, target.ID).Scan(&targetSnapshotJSON, &targetSnapshotHash); err != nil {
			return TVBatchJobResult{}, err
		}
		var targetSnapshot tvBatchTargetSnapshot
		if tvHash([]byte(targetSnapshotJSON)) != targetSnapshotHash || json.Unmarshal([]byte(targetSnapshotJSON), &targetSnapshot) != nil || !batchDirectoriesMatch(root, targetSnapshot.Directories) {
			if _, err := tx.ExecContext(ctx, `UPDATE tv_batch_plan_targets SET status='conflict',conflict_code='target_changed' WHERE plan_id=? AND target_id=?`, id, target.ID); err != nil {
				return TVBatchJobResult{}, err
			}
			continue
		}
		if target.TargetKind == "nfo" && targetSnapshot.MetadataBaseline != "" {
			kind := target.Scope
			if kind != "show" && kind != "season" && kind != "episode" {
				kind = "show"
			}
			season, episode := intValue(target.SeasonNumber, -1), intValue(target.EpisodeNumber, -1)
			record, recordErr := getTVRecord(ctx, tx, snapshot.ShowID, &TVEdit{ShowID: snapshot.ShowID, Kind: kind, SeasonNumber: season, EpisodeNumber: episode, EpisodeID: target.MediaItemID})
			baseline, baselineErr := tvBatchMetadataBaseline(record, kind, season, episode)
			if recordErr != nil || baselineErr != nil || baseline != targetSnapshot.MetadataBaseline {
				if _, err := tx.ExecContext(ctx, `UPDATE tv_batch_plan_targets SET status='conflict',conflict_code='target_changed' WHERE plan_id=? AND target_id=? AND status='executable'`, id, target.ID); err != nil {
					return TVBatchJobResult{}, err
				}
				metadataChanged = true
				continue
			}
		}
		status, code, _, inspectErr := inspectBatchMissing(root, target.TargetPath)
		if inspectErr != nil {
			return TVBatchJobResult{}, inspectErr
		}
		if status != "executable" {
			if _, err := tx.ExecContext(ctx, `UPDATE tv_batch_plan_targets SET status='conflict',conflict_code=? WHERE plan_id=? AND target_id=?`, code, id, target.ID); err != nil {
				return TVBatchJobResult{}, err
			}
		}
	}
	if metadataChanged {
		if err := tx.Commit(); err != nil {
			return TVBatchJobResult{}, err
		}
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	var executable int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_batch_plan_targets WHERE plan_id=? AND status='executable'`, id).Scan(&executable); err != nil {
		return TVBatchJobResult{}, err
	}
	if executable == 0 {
		_ = tx.Commit()
		return TVBatchJobResult{}, ErrTVBatchNoExecutable
	}
	if err = tx.Commit(); err != nil {
		return TVBatchJobResult{}, err
	}
	payload, _ := json.Marshal(map[string]string{"planId": id})
	queue, ok := s.runner.(tvBatchQueue)
	if !ok {
		return TVBatchJobResult{}, errors.New("TV batch job queue is unavailable")
	}
	// QueuePayload is intentionally called before copying targets so the generic
	// worker has a durable job id for the target rows and cancellation endpoint.
	job, err := queue.QueuePayload(ctx, TVBatchJobKind, &snapshot.SourceID, payload)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	defer tx.Rollback()
	data, digest := tvJSON(snapshot)
	if _, err = tx.ExecContext(ctx, `INSERT INTO tv_batch_jobs(job_id,snapshot_json,snapshot_hash) VALUES(?,?,?)`, job.ID, data, digest); err != nil {
		return TVBatchJobResult{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,source_url,provider,provider_asset_id,mime_type,snapshot_json,snapshot_hash,content,content_hash FROM tv_batch_plan_targets WHERE plan_id=? AND status='executable' ORDER BY target_id`, id)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	for rows.Next() {
		var targetID int
		var showID, mediaID int64
		var kind, asset, scope, path, url, provider, providerID, mime, snapshotJSON, snapshotHash, content, contentHash string
		var season, episode int
		if err = rows.Scan(&targetID, &showID, &mediaID, &kind, &asset, &scope, &season, &episode, &path, &url, &provider, &providerID, &mime, &snapshotJSON, &snapshotHash, &content, &contentHash); err != nil {
			rows.Close()
			return TVBatchJobResult{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO tv_batch_job_targets(job_id,target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,source_url,provider,provider_asset_id,mime_type,snapshot_json,snapshot_hash,content,content_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, job.ID, targetID, showID, mediaID, kind, asset, scope, season, episode, path, url, provider, providerID, mime, snapshotJSON, snapshotHash, content, contentHash); err != nil {
			rows.Close()
			return TVBatchJobResult{}, err
		}
	}
	rows.Close()
	if _, err = tx.ExecContext(ctx, `UPDATE jobs SET progress_total=? WHERE id=?`, executable, job.ID); err != nil {
		return TVBatchJobResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tv_batch_plans SET state='queued' WHERE id=?`, id); err != nil {
		return TVBatchJobResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,target_path,detail) VALUES('tv.batch.enqueue',?,?,?)`, snapshot.ShowID, snapshot.ShowPath, fmt.Sprintf("TV batch job %d queued", job.ID)); err != nil {
		return TVBatchJobResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return TVBatchJobResult{}, err
	}
	return s.Result(ctx, job.ID)
}

func (s *TVBatchService) Result(ctx context.Context, id int64) (TVBatchJobResult, error) {
	var payload, planID string
	var data, digest string
	var invalidated, active int
	err := s.db.QueryRowContext(ctx, `SELECT j.payload,b.snapshot_json,b.snapshot_hash,b.identity_invalidated,b.execution_active FROM jobs j JOIN tv_batch_jobs b ON b.job_id=j.id WHERE j.id=?`, id).Scan(&payload, &data, &digest, &invalidated, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return TVBatchJobResult{}, ErrTVBatchNotFound
	}
	if err != nil {
		return TVBatchJobResult{}, err
	}
	var p struct {
		PlanID string `json:"planId"`
	}
	_ = json.Unmarshal([]byte(payload), &p)
	planID = p.PlanID
	var snapshot tvBatchSnapshot
	if tvHash([]byte(data)) != digest || json.Unmarshal([]byte(data), &snapshot) != nil {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	job, err := s.runner.Job(ctx, id)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	result := TVBatchJobResult{TVBatchJobSummary: TVBatchJobSummary{Job: job, PlanID: planID, SourceID: snapshot.SourceID, Counts: map[string]int{"pending": 0, "running": 0, "succeeded": 0, "failed": 0, "needs_review": 0}}, Targets: []TVBatchPlanTarget{}}
	rows, err := s.db.QueryContext(ctx, `SELECT target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,status,attempt,metadata_saved,nfo_written,image_written,error_code FROM tv_batch_job_targets WHERE job_id=? ORDER BY target_id`, id)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	defer rows.Close()
	retryableFailures := 0
	for rows.Next() {
		var t TVBatchPlanTarget
		var season, episode int
		if err = rows.Scan(&t.ID, &t.ShowID, &t.MediaItemID, &t.TargetKind, &t.AssetKind, &t.Scope, &season, &episode, &t.TargetPath, &t.Status, &t.Attempt, &t.MetadataSaved, &t.NFOWritten, &t.ImageWritten, &t.ErrorCode); err != nil {
			return TVBatchJobResult{}, err
		}
		if season >= 0 {
			t.SeasonNumber = &season
		}
		if episode >= 0 {
			t.EpisodeNumber = &episode
		}
		if t.Status == "failed" {
			if t.ErrorCode != "target_changed" {
				retryableFailures++
			}
		}
		if t.Status == "needs_review" {
			t.ReviewURL = fmt.Sprintf("/api/v1/tv/batch-jobs/%d/targets/%d/review", id, t.ID)
		}
		result.Counts[t.Status]++
		result.Targets = append(result.Targets, t)
	}
	if err = rows.Err(); err != nil {
		return TVBatchJobResult{}, err
	}
	result.NeedsReview = result.Counts["needs_review"] > 0
	result.RetryEligible = invalidated == 0 && active == 0 && retryableFailures > 0 && (job.State == jobs.StateFailed || job.State == jobs.StateCancelled || job.State == jobs.StateInterrupted) && job.RetryCount < job.MaxRetries
	return result, nil
}

func (s *TVBatchService) RetryFailed(ctx context.Context, id int64) (TVBatchJobResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	defer tx.Rollback()
	var retry, max int
	var state string
	if err = tx.QueryRowContext(ctx, `SELECT state,retry_count,max_retries FROM jobs WHERE id=? AND kind=?`, id, TVBatchJobKind).Scan(&state, &retry, &max); errors.Is(err, sql.ErrNoRows) {
		return TVBatchJobResult{}, ErrTVBatchNotFound
	} else if err != nil {
		return TVBatchJobResult{}, err
	}
	if state != jobs.StateFailed && state != jobs.StateCancelled && state != jobs.StateInterrupted || retry >= max {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	var eligible int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tv_batch_job_targets WHERE job_id=? AND status='failed' AND error_code<>'target_changed'`, id).Scan(&eligible); err != nil {
		return TVBatchJobResult{}, err
	}
	if eligible == 0 {
		if err = tx.Commit(); err != nil {
			return TVBatchJobResult{}, err
		}
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET state='queued',progress_current=(SELECT COUNT(*) FROM tv_batch_job_targets WHERE job_id=? AND status='succeeded'),retry_count=retry_count+1,started_at=NULL,completed_at=NULL,error_message='',message='TV failed targets retry queued',updated_at=datetime('now') WHERE id=? AND state IN ('failed','cancelled','interrupted')`, id, id)
	if err != nil {
		return TVBatchJobResult{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return TVBatchJobResult{}, ErrTVBatchConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tv_batch_job_targets SET status='pending',attempt=?,error_code='' WHERE job_id=? AND status='failed' AND error_code<>'target_changed'`, retry+1, id); err != nil {
		return TVBatchJobResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return TVBatchJobResult{}, err
	}
	return s.Result(ctx, id)
}

func (s *TVBatchService) Recover(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE tv_batch_job_targets SET status='needs_review',error_code='interrupted_intent' WHERE status='running'`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tv_batch_jobs SET execution_active=0`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *TVBatchService) run(ctx context.Context, job jobs.Job, progress func(int, string)) error {
	result, err := s.db.ExecContext(ctx, `UPDATE tv_batch_jobs SET execution_active=1 WHERE job_id=? AND execution_active=0 AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND state='running')`, job.ID, job.ID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return context.Canceled
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = s.db.ExecContext(cleanup, `UPDATE tv_batch_job_targets SET status='needs_review',error_code='unresolved_intent' WHERE job_id=? AND status='running'`, job.ID)
		_, _ = s.db.ExecContext(cleanup, `UPDATE tv_batch_jobs SET execution_active=0 WHERE job_id=?`, job.ID)
	}()
	var data, digest string
	var snapshot tvBatchSnapshot
	if err = s.db.QueryRowContext(ctx, `SELECT snapshot_json,snapshot_hash FROM tv_batch_jobs WHERE job_id=?`, job.ID).Scan(&data, &digest); err != nil || tvHash([]byte(data)) != digest || json.Unmarshal([]byte(data), &snapshot) != nil {
		return errors.New("TV batch snapshot unavailable")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT target_id,show_id,media_item_id,target_kind,asset_kind,scope,season_number,episode_number,target_path,source_url,provider,provider_asset_id,mime_type,snapshot_json,snapshot_hash,content,content_hash,status,attempt FROM tv_batch_job_targets WHERE job_id=? ORDER BY target_id`, job.ID)
	if err != nil {
		return err
	}
	targets := []tvBatchStoredTarget{}
	for rows.Next() {
		var t tvBatchStoredTarget
		var season, episode int
		var targetSnapshotJSON, targetSnapshotHash string
		if err = rows.Scan(&t.ID, &t.ShowID, &t.MediaItemID, &t.TargetKind, &t.AssetKind, &t.Scope, &season, &episode, &t.TargetPath, &t.SourceURL, &t.Provider, &t.ProviderAssetID, &t.MimeType, &targetSnapshotJSON, &targetSnapshotHash, &t.Content, &t.ContentHash, &t.Status, &t.Attempt); err != nil {
			rows.Close()
			return err
		}
		t.SeasonNumber, t.EpisodeNumber = season, episode
		var targetSnapshot tvBatchTargetSnapshot
		if tvHash([]byte(targetSnapshotJSON)) != targetSnapshotHash || json.Unmarshal([]byte(targetSnapshotJSON), &targetSnapshot) != nil {
			rows.Close()
			return errors.New("TV batch target snapshot unavailable")
		}
		t.Directories = targetSnapshot.Directories
		t.MetadataBaseline = targetSnapshot.MetadataBaseline
		targets = append(targets, t)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	completed := 0
	for _, target := range targets {
		if target.Status == "succeeded" {
			completed++
		}
	}
	for _, target := range targets {
		if target.Status != "pending" || target.Attempt != job.RetryCount {
			continue
		}
		if err = s.executeBatchTarget(ctx, job, snapshot, target); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
		}
		completed++
		progress(completed, "TV batch target processed")
	}
	jobResult, err := s.Result(ctx, job.ID)
	if err != nil {
		return err
	}
	if jobResult.Counts["succeeded"] != len(jobResult.Targets) {
		return errors.New("TV batch operation has incomplete targets; inspect results")
	}
	return nil
}

type tvBatchStoredTarget struct {
	ID                                                                                                                     int
	ShowID, MediaItemID                                                                                                    int64
	TargetKind, AssetKind, Scope, TargetPath, SourceURL, Provider, ProviderAssetID, MimeType, Content, ContentHash, Status string
	SeasonNumber, EpisodeNumber, Attempt                                                                                   int
	Directories                                                                                                            map[string]string
	MetadataBaseline                                                                                                       string
}

func (t tvBatchStoredTarget) ScopeKind() string {
	if t.Scope == "show" || t.Scope == "season" || t.Scope == "episode" {
		return t.Scope
	}
	return "show"
}

func (s *TVBatchService) executeBatchTarget(ctx context.Context, job jobs.Job, snapshot tvBatchSnapshot, target tvBatchStoredTarget) error {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err = s.batchCanRun(ctx, job.ID); err != nil {
		return err
	}
	root, err := s.runner.OpenTVJobRoot(snapshot.RootPath)
	if err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "failed", "root_changed")
	}
	defer root.Close()
	if err = s.validateBatchTarget(ctx, snapshot, target, root); err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "failed", "target_changed")
	}
	content := []byte(target.Content)
	if target.TargetKind == "artwork" {
		content, err = s.metadata.AutomationArtwork(ctx, target.Provider, target.SourceURL, target.MimeType)
		if err != nil {
			return s.batchTargetStatus(job.ID, target.ID, "failed", "provider_failed")
		}
		if len(content) == 0 {
			return s.batchTargetStatus(job.ID, target.ID, "failed", "empty_artwork")
		}
	} else if tvHash(content) != target.ContentHash {
		return s.batchTargetStatus(job.ID, target.ID, "needs_review", "content_snapshot_invalid")
	}
	if err = s.persistBatchIntent(ctx, job, target, content); err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "needs_review", "intent_commit_failed")
	}
	if err = s.batchCanRun(ctx, job.ID); err != nil {
		_ = s.batchTargetStatus(job.ID, target.ID, "needs_review", "cancelled_after_intent")
		return err
	}
	if err = publishBatchRoot(root, target.TargetPath, content); err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "needs_review", "publication_uncertain")
	}
	if err = verifyBatchRoot(root, target.TargetPath, content); err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "needs_review", "publication_verification_failed")
	}
	if err = s.commitBatchTarget(job.ID, target, content); err != nil {
		return s.batchTargetStatus(job.ID, target.ID, "needs_review", "result_commit_failed")
	}
	return nil
}

func (s *TVBatchService) batchCanRun(ctx context.Context, id int64) error {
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
func (s *TVBatchService) validateBatchTarget(ctx context.Context, snapshot tvBatchSnapshot, target tvBatchStoredTarget, root *os.Root) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources s JOIN tv_shows sh ON sh.source_id=s.id JOIN tv_metadata tm ON tm.show_id=sh.id WHERE s.id=? AND s.created_at=? AND s.root_path=? AND s.enabled=1 AND s.write_blocked=0 AND sh.id=? AND sh.created_at=? AND sh.relative_path=? AND tm.provider=? AND tm.provider_id=? AND tm.updated_at=? AND tm.title!=''`, snapshot.SourceID, snapshot.SourceCreated, snapshot.RootPath, snapshot.ShowID, snapshot.ShowCreated, snapshot.ShowPath, snapshot.Provider, snapshot.ProviderID, snapshot.MetadataUpdated).Scan(&count); err != nil || count != 1 {
		return ErrTVBatchConflict
	}
	if !batchDirectoriesMatch(root, target.Directories) {
		return ErrTVBatchConflict
	}
	if target.TargetKind == "nfo" && target.MetadataBaseline != "" {
		record, err := s.metadata.TVRecord(ctx, snapshot.ShowID)
		if err != nil {
			return err
		}
		baseline, err := tvBatchMetadataBaseline(record, target.ScopeKind(), target.SeasonNumber, target.EpisodeNumber)
		if err != nil || baseline != target.MetadataBaseline {
			return ErrTVBatchConflict
		}
	}
	status, _, _, err := inspectBatchMissing(root, target.TargetPath)
	if err != nil || status != "executable" {
		return ErrTVBatchConflict
	}
	return nil
}
func (s *TVBatchService) batchTargetStatus(jobID int64, targetID int, status, code string) error {
	result, err := s.db.ExecContext(context.Background(), `UPDATE tv_batch_job_targets SET status=?,error_code=? WHERE job_id=? AND target_id=? AND status IN ('pending','running')`, status, code, jobID, targetID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrTVBatchConflict
	}
	return fmt.Errorf("TV batch target %s: %s", status, code)
}
func (s *TVBatchService) persistBatchIntent(ctx context.Context, job jobs.Job, target tvBatchStoredTarget, content []byte) error {
	result, err := s.db.ExecContext(ctx, `UPDATE tv_batch_job_targets SET status='running',content=?,content_hash=?,error_code='' WHERE job_id=? AND target_id=? AND status='pending' AND attempt=? AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND state='running')`, string(content), tvHash(content), job.ID, target.ID, job.RetryCount, job.ID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrTVBatchConflict
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,detail) VALUES('tv.batch.plan',?,?,?,?)`, target.ShowID, target.MediaItemID, target.TargetPath, fmt.Sprintf("job=%d target=%d", job.ID, target.ID))
	return err
}
func (s *TVBatchService) commitBatchTarget(jobID int64, target tvBatchStoredTarget, content []byte) error {
	stateCol := "image_written"
	if target.TargetKind == "nfo" {
		stateCol = "nfo_written"
	}
	query := fmt.Sprintf(`UPDATE tv_batch_job_targets SET status='succeeded',%s=1,error_code='' WHERE job_id=? AND target_id=? AND status='running' AND content_hash=?`, stateCol)
	result, err := s.db.ExecContext(context.Background(), query, jobID, target.ID, tvHash(content))
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrTVBatchConflict
	}
	_, err = s.db.ExecContext(context.Background(), `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,detail,outcome,recoverability) VALUES('tv.batch.apply',?,?,?,?,'applied','atomic_replace_only')`, target.ShowID, target.MediaItemID, target.TargetPath, fmt.Sprintf("job=%d target=%d", jobID, target.ID))
	return err
}
func publishBatchRoot(root *os.Root, path string, content []byte) error {
	parent, err := root.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer parent.Close()
	temp := ".mediagrap-" + uuid.NewString() + ".tmp"
	f, err := parent.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = files.StageFile(f, content, filepath.Base(path), parent.Lstat); err != nil {
		_ = parent.Remove(temp)
		return err
	}
	if err = parent.Link(temp, filepath.Base(path)); err != nil {
		_ = parent.Remove(temp)
		return err
	}
	_ = parent.Remove(temp)
	dir, err := parent.Open(".")
	if err == nil {
		err = dir.Sync()
		dir.Close()
	}
	if err != nil {
		return err
	}
	return nil
}
func verifyBatchRoot(root *os.Root, path string, content []byte) error {
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(len(content)+1)))
	if err != nil || len(data) != len(content) {
		return ErrTVBatchConflict
	}
	if tvHash(data) != tvHash(content) {
		return ErrTVBatchConflict
	}
	return nil
}
