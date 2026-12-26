package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	ScanWorkStatusPending     = "pending"
	ScanWorkStatusCompleted   = "completed"
	ScanWorkStatusSnoozed     = "snoozed"
	ScanWorkStatusIgnored     = "ignored"
	ScanWorkStatusFailed      = "failed"
	ScanWorkStatusNeedsReview = "needs_review"
)

var ErrScanWorkItemNotFound = errors.New("scan work item not found")
var ErrInvalidScanWorkFilter = errors.New("invalid scan work filter")

const (
	ScanWorkReasonUnmatched   = "unmatched"
	ScanWorkReasonNFOMissing  = "nfo_missing"
	ScanWorkReasonNFOInvalid  = "nfo_invalid"
	ScanWorkReasonWriteReview = "write_needs_review"
	ScanWorkReasonMissing     = "missing"
)

type ScanWorkItem struct {
	ID            int64    `json:"id"`
	ScanID        int64    `json:"scanId"`
	SourceID      int64    `json:"sourceId"`
	MediaItemID   *int64   `json:"mediaItemId,omitempty"`
	ShowID        *int64   `json:"showId,omitempty"`
	EpisodeID     *int64   `json:"episodeId,omitempty"`
	SeasonNumber  *int     `json:"seasonNumber,omitempty"`
	ChangeType    string   `json:"changeType"`
	Reasons       []string `json:"reasons"`
	AffectedFiles []string `json:"affectedFiles"`
	NextAction    string   `json:"nextAction"`
	Status        string   `json:"status"`
	Attempt       int      `json:"attempt"`
	Title         string   `json:"title"`
	RelativePath  string   `json:"relativePath"`
	Missing       bool     `json:"missing"`
	MediaKind     string   `json:"mediaKind"`
	Scope         string   `json:"scope"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	CompletedAt   string   `json:"completedAt,omitempty"`
}

type ScanWorkFilters struct {
	ScanID     *int64
	SourceID   *int64
	ChangeType string
	Reason     string
	Status     string
	After      int64
	Limit      int
	Sort       string
}

type ScanWorkPage struct {
	Items      []ScanWorkItem  `json:"items"`
	Total      int             `json:"total"`
	NextCursor int64           `json:"nextCursor"`
	Summary    ScanWorkSummary `json:"summary"`
}

type ScanWorkSummary struct {
	Actionable   int            `json:"actionable"`
	ByReason     map[string]int `json:"byReason"`
	ByChangeType map[string]int `json:"byChangeType"`
}

type scanWorkTarget struct {
	mediaID      int64
	showID       *int64
	episodeID    *int64
	seasonNumber *int
	mediaKind    string
	scope        string
}

func (s *Service) recordScanWorkItems(ctx context.Context, scanID, sourceID int64, candidates []scanCandidate, enabled bool) error {
	if !enabled {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, candidate := range candidates {
		changeType := ""
		switch {
		case candidate.added:
			changeType = "added"
		case candidate.restored:
			changeType = "restored"
		case candidate.changedOnDisk:
			changeType = "updated"
		}
		if changeType == "" {
			continue
		}
		nfoPresent := candidate.nfoPresent
		if candidate.tv != nil {
			nfoPresent = candidate.episodeNFOPresent
		}
		if err := s.insertScanWorkItem(ctx, tx, scanID, sourceID, candidate.id, changeType, nfoPresent, candidate.nfoState, candidate.relative, candidate.assets, candidate.nfoFiles); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) insertScanWorkItem(ctx context.Context, tx *sql.Tx, scanID, sourceID, mediaID int64, changeType string, nfoPresent bool, nfoState, relative string, assets []Sidecar, nfoFiles []string) error {
	reasons, nextAction, err := scanWorkReasons(ctx, tx, mediaID, nfoPresent, nfoState)
	if err != nil {
		return err
	}
	target, err := scanWorkTargetForMedia(ctx, tx, mediaID)
	if err != nil {
		return err
	}
	files := affectedScanFiles(relative, assets, nfoFiles...)
	reasonsJSON, err := json.Marshal(reasons)
	if err != nil {
		return err
	}
	filesJSON, err := json.Marshal(files)
	if err != nil {
		return err
	}
	status := ScanWorkStatusPending
	if len(reasons) == 0 {
		status = ScanWorkStatusCompleted
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO scan_work_items(scan_job_id,source_id,media_item_id,show_id,episode_id,season_number,media_kind,scope,change_type,reasons_json,affected_files_json,next_action,status)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(scan_job_id,media_item_id,change_type) DO UPDATE SET
		reasons_json=excluded.reasons_json,affected_files_json=excluded.affected_files_json,next_action=excluded.next_action,
		media_kind=excluded.media_kind,scope=excluded.scope,status=excluded.status,updated_at=datetime('now'),completed_at=CASE WHEN excluded.status='completed' THEN datetime('now') ELSE NULL END`,
		scanID, sourceID, mediaID, target.showID, target.episodeID, target.seasonNumber, target.mediaKind, target.scope, changeType, string(reasonsJSON), string(filesJSON), nextAction, status)
	return err
}

func (s *Service) insertMissingScanWorkItems(ctx context.Context, tx *sql.Tx, scanID, sourceID int64, seenAt string, enabled bool) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.relative_path FROM media_items m WHERE m.source_id=? AND m.missing=0 AND m.last_seen_at<>? ORDER BY m.id`, sourceID, seenAt)
	if err != nil {
		return 0, err
	}
	var missing []struct {
		id       int64
		relative string
		assets   []Sidecar
	}
	for rows.Next() {
		var item struct {
			id       int64
			relative string
		}
		if err := rows.Scan(&item.id, &item.relative); err != nil {
			rows.Close()
			return 0, err
		}
		missing = append(missing, struct {
			id       int64
			relative string
			assets   []Sidecar
		}{id: item.id, relative: item.relative})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for i := range missing {
		item := &missing[i]
		assetRows, assetErr := tx.QueryContext(ctx, `SELECT relative_path,kind FROM sidecar_assets WHERE media_item_id=? ORDER BY relative_path`, item.id)
		if assetErr != nil {
			return 0, assetErr
		}
		for assetRows.Next() {
			var asset Sidecar
			if scanErr := assetRows.Scan(&asset.RelativePath, &asset.Kind); scanErr != nil {
				assetRows.Close()
				return 0, scanErr
			}
			item.assets = append(item.assets, asset)
		}
		if err := assetRows.Err(); err != nil {
			assetRows.Close()
			return 0, err
		}
		assetRows.Close()
	}
	result, err := tx.ExecContext(ctx, `UPDATE media_items SET missing=1 WHERE source_id=? AND missing=0 AND last_seen_at<>?`, sourceID, seenAt)
	if err != nil {
		return 0, err
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if !enabled {
		return int(removed), nil
	}
	for _, item := range missing {
		if err := s.insertScanWorkItem(ctx, tx, scanID, sourceID, item.id, "missing", true, "unknown", item.relative, item.assets, nil); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE scan_work_items SET reasons_json='["missing"]',next_action='verify_source',status='pending',updated_at=datetime('now'),completed_at=NULL WHERE scan_job_id=? AND media_item_id=? AND change_type='missing'`, scanID, item.id); err != nil {
			return 0, err
		}
	}
	return int(removed), nil
}

func scanWorkReasons(ctx context.Context, tx *sql.Tx, mediaID int64, nfoPresent bool, nfoState string) ([]string, string, error) {
	var matched bool
	if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN
		EXISTS(SELECT 1 FROM media_metadata WHERE media_item_id=? AND (TRIM(COALESCE(provider,''))<>'' OR TRIM(COALESCE(title,''))<>''))
		OR EXISTS(
			SELECT 1
			FROM tv_episodes e
			LEFT JOIN tv_metadata tm ON tm.show_id=e.show_id
			LEFT JOIN tv_episode_metadata em ON em.show_id=e.show_id
				AND em.season_number=e.season_number
				AND em.episode_number BETWEEN e.episode_start AND e.episode_end
			WHERE e.media_item_id=? AND (
				TRIM(COALESCE(tm.provider,''))<>'' OR TRIM(COALESCE(tm.title,''))<>'' OR TRIM(COALESCE(em.title,''))<>''
			)
		) THEN 1 ELSE 0 END`, mediaID, mediaID).Scan(&matched); err != nil {
		return nil, "", err
	}
	reasons := make([]string, 0, 3)
	if !matched {
		reasons = append(reasons, ScanWorkReasonUnmatched)
	}
	if !nfoPresent {
		reasons = append(reasons, ScanWorkReasonNFOMissing)
	} else if nfoState == "invalid" {
		reasons = append(reasons, ScanWorkReasonNFOInvalid)
	}
	var writeReview bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM write_plans WHERE media_item_id=? AND state='needs_review')`, mediaID).Scan(&writeReview); err != nil {
		return nil, "", err
	}
	if writeReview {
		reasons = append(reasons, ScanWorkReasonWriteReview)
	}
	nextAction := ""
	for _, reason := range []string{ScanWorkReasonNFOInvalid, ScanWorkReasonWriteReview, ScanWorkReasonUnmatched, ScanWorkReasonNFOMissing} {
		for _, present := range reasons {
			if present != reason {
				continue
			}
			nextAction = map[string]string{
				ScanWorkReasonNFOInvalid:  "inspect_nfo",
				ScanWorkReasonWriteReview: "review_write",
				ScanWorkReasonUnmatched:   "match",
				ScanWorkReasonNFOMissing:  "write_nfo",
			}[reason]
			return reasons, nextAction, nil
		}
	}
	return reasons, nextAction, nil
}

func scanWorkTargetForMedia(ctx context.Context, tx *sql.Tx, mediaID int64) (scanWorkTarget, error) {
	target := scanWorkTarget{mediaID: mediaID, mediaKind: "movie", scope: "movie"}
	var showID, season int64
	if err := tx.QueryRowContext(ctx, `SELECT show_id,season_number FROM tv_episodes WHERE media_item_id=?`, mediaID).Scan(&showID, &season); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return target, nil
		}
		return target, err
	}
	target.showID = &showID
	target.episodeID = &mediaID
	target.mediaKind = "tv"
	target.scope = "episode"
	value := int(season)
	target.seasonNumber = &value
	return target, nil
}

func affectedScanFiles(relative string, assets []Sidecar, extra ...string) []string {
	files := make([]string, 0, len(assets)+len(extra)+1)
	seen := map[string]struct{}{}
	appendFile := func(path string) {
		if path == "" {
			return
		}
		path = filepath.Clean(path)
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = struct{}{}
		files = append(files, path)
	}
	appendFile(relative)
	for _, asset := range assets {
		appendFile(asset.RelativePath)
	}
	for _, path := range extra {
		appendFile(path)
	}
	return files
}

var validScanWorkStatuses = map[string]struct{}{
	ScanWorkStatusPending: {}, ScanWorkStatusCompleted: {}, ScanWorkStatusSnoozed: {},
	ScanWorkStatusIgnored: {}, ScanWorkStatusFailed: {}, ScanWorkStatusNeedsReview: {},
}

func (s *Service) ListScanWorkItems(ctx context.Context, filters ScanWorkFilters) (ScanWorkPage, error) {
	where, args, err := scanWorkWhere(filters)
	if err != nil {
		return ScanWorkPage{}, err
	}
	countFilters := filters
	countFilters.After = 0
	countWhere, countArgs, err := scanWorkWhere(countFilters)
	if err != nil {
		return ScanWorkPage{}, err
	}
	limit := filters.Limit
	if limit < 1 || limit > 100 {
		limit = 50
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scan_work_items w `+countWhere, countArgs...).Scan(&total); err != nil {
		return ScanWorkPage{}, fmt.Errorf("count scan work items: %w", err)
	}
	order := "w.id ASC"
	if filters.Sort == "id_desc" {
		order = "w.id DESC"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT w.id,w.scan_job_id,w.source_id,w.media_item_id,w.show_id,w.episode_id,w.season_number,
		COALESCE(NULLIF(w.media_kind,''),CASE WHEN w.episode_id IS NOT NULL OR w.show_id IS NOT NULL THEN 'tv' ELSE 'movie' END),
		COALESCE(NULLIF(w.scope,''),CASE WHEN w.episode_id IS NOT NULL THEN 'episode' WHEN w.show_id IS NOT NULL THEN 'show' ELSE 'movie' END),
		w.change_type,w.reasons_json,w.affected_files_json,w.next_action,w.status,w.attempt,w.created_at,w.updated_at,
		COALESCE(w.completed_at,''),COALESCE(NULLIF(meta.title,''),m.title_hint,''),COALESCE(m.relative_path,''),
		CASE WHEN m.id IS NULL OR COALESCE(m.missing,0)<>0 OR w.change_type='missing' THEN 1 ELSE 0 END
		FROM scan_work_items w
		LEFT JOIN media_items m ON m.id=w.media_item_id
		LEFT JOIN media_metadata meta ON meta.media_item_id=m.id
		`+where+` ORDER BY `+order+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		return ScanWorkPage{}, fmt.Errorf("list scan work items: %w", err)
	}
	defer rows.Close()
	items := make([]ScanWorkItem, 0)
	for rows.Next() {
		item, err := scanScanWorkItem(rows)
		if err != nil {
			return ScanWorkPage{}, fmt.Errorf("scan work item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return ScanWorkPage{}, err
	}
	page := ScanWorkPage{Items: items, Total: total, Summary: ScanWorkSummary{ByReason: map[string]int{}, ByChangeType: map[string]int{}}}
	if len(items) == limit {
		page.NextCursor = items[len(items)-1].ID
	}
	page.Summary, err = s.scanWorkSummary(ctx, countWhere, countArgs)
	if err != nil {
		return ScanWorkPage{}, err
	}
	return page, nil
}

func (s *Service) GetScanWorkItem(ctx context.Context, id int64) (ScanWorkItem, error) {
	if id < 1 {
		return ScanWorkItem{}, ErrScanWorkItemNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT w.id,w.scan_job_id,w.source_id,w.media_item_id,w.show_id,w.episode_id,w.season_number,
		COALESCE(NULLIF(w.media_kind,''),CASE WHEN w.episode_id IS NOT NULL OR w.show_id IS NOT NULL THEN 'tv' ELSE 'movie' END),
		COALESCE(NULLIF(w.scope,''),CASE WHEN w.episode_id IS NOT NULL THEN 'episode' WHEN w.show_id IS NOT NULL THEN 'show' ELSE 'movie' END),
		w.change_type,w.reasons_json,w.affected_files_json,w.next_action,w.status,w.attempt,w.created_at,w.updated_at,
		COALESCE(w.completed_at,''),COALESCE(NULLIF(meta.title,''),m.title_hint,''),COALESCE(m.relative_path,''),
		CASE WHEN m.id IS NULL OR COALESCE(m.missing,0)<>0 OR w.change_type='missing' THEN 1 ELSE 0 END
		FROM scan_work_items w
		LEFT JOIN media_items m ON m.id=w.media_item_id
		LEFT JOIN media_metadata meta ON meta.media_item_id=m.id
		WHERE w.id=?`, id)
	item, err := scanScanWorkItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanWorkItem{}, ErrScanWorkItemNotFound
	}
	if err != nil {
		return ScanWorkItem{}, fmt.Errorf("scan work item: %w", err)
	}
	return item, nil
}

func (s *Service) ScanWorkSummary(ctx context.Context, filters ScanWorkFilters) (ScanWorkSummary, error) {
	where, args, err := scanWorkWhere(filters)
	if err != nil {
		return ScanWorkSummary{}, err
	}
	return s.scanWorkSummary(ctx, where, args)
}

func (s *Service) scanWorkSummary(ctx context.Context, where string, args []any) (ScanWorkSummary, error) {
	summary := ScanWorkSummary{ByReason: map[string]int{}, ByChangeType: map[string]int{}}
	rows, err := s.db.QueryContext(ctx, `SELECT w.change_type,w.reasons_json,w.status FROM scan_work_items w `+where+` ORDER BY w.id`, args...)
	if err != nil {
		return ScanWorkSummary{}, fmt.Errorf("summarize scan work items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var changeType, reasonsJSON, status string
		if err := rows.Scan(&changeType, &reasonsJSON, &status); err != nil {
			return ScanWorkSummary{}, err
		}
		summary.ByChangeType[changeType]++
		var reasons []string
		if json.Unmarshal([]byte(reasonsJSON), &reasons) == nil {
			for _, reason := range reasons {
				summary.ByReason[reason]++
			}
		}
		if status == ScanWorkStatusPending || status == ScanWorkStatusFailed || status == ScanWorkStatusNeedsReview {
			summary.Actionable++
		}
	}
	return summary, rows.Err()
}

func (s *Service) UpdateScanWorkItem(ctx context.Context, id int64, status string) (ScanWorkItem, error) {
	if _, ok := validScanWorkStatuses[status]; !ok {
		return ScanWorkItem{}, errors.New("invalid scan work item status")
	}
	item, err := scanScanWorkItem(s.db.QueryRowContext(ctx, `UPDATE scan_work_items
		SET status=?,attempt=attempt+1,updated_at=datetime('now'),completed_at=CASE WHEN ?='completed' THEN datetime('now') ELSE NULL END
		WHERE id=? RETURNING id,scan_job_id,source_id,media_item_id,show_id,episode_id,season_number,
		COALESCE(NULLIF(media_kind,''),CASE WHEN episode_id IS NOT NULL OR show_id IS NOT NULL THEN 'tv' ELSE 'movie' END),
		COALESCE(NULLIF(scope,''),CASE WHEN episode_id IS NOT NULL THEN 'episode' WHEN show_id IS NOT NULL THEN 'show' ELSE 'movie' END),change_type,
		reasons_json,affected_files_json,next_action,status,attempt,created_at,updated_at,COALESCE(completed_at,''),
		COALESCE((SELECT NULLIF(meta.title,'') FROM media_metadata meta WHERE meta.media_item_id=scan_work_items.media_item_id),
			(SELECT title_hint FROM media_items WHERE id=scan_work_items.media_item_id),''),
		COALESCE((SELECT relative_path FROM media_items WHERE id=scan_work_items.media_item_id),''),
		CASE WHEN (SELECT id FROM media_items WHERE id=scan_work_items.media_item_id) IS NULL OR COALESCE((SELECT missing FROM media_items WHERE id=scan_work_items.media_item_id),0)<>0 OR change_type='missing' THEN 1 ELSE 0 END`, status, status, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ScanWorkItem{}, ErrScanWorkItemNotFound
	}
	if err != nil {
		return ScanWorkItem{}, err
	}
	return item, nil
}

func scanWorkWhere(filters ScanWorkFilters) (string, []any, error) {
	clauses := []string{"1=1"}
	args := make([]any, 0, 6)
	if filters.ScanID != nil {
		if *filters.ScanID < 1 {
			return "", nil, invalidScanWorkFilter("scan id must be positive")
		}
		clauses = append(clauses, "w.scan_job_id=?")
		args = append(args, *filters.ScanID)
	}
	if filters.SourceID != nil {
		if *filters.SourceID < 1 {
			return "", nil, invalidScanWorkFilter("source id must be positive")
		}
		clauses = append(clauses, "w.source_id=?")
		args = append(args, *filters.SourceID)
	}
	if filters.ChangeType != "" {
		switch filters.ChangeType {
		case "added", "restored", "missing", "updated":
			clauses = append(clauses, "w.change_type=?")
			args = append(args, filters.ChangeType)
		default:
			return "", nil, invalidScanWorkFilter("invalid scan work item change type")
		}
	}
	if filters.Reason != "" {
		switch filters.Reason {
		case ScanWorkReasonUnmatched, ScanWorkReasonNFOMissing, ScanWorkReasonNFOInvalid, ScanWorkReasonWriteReview, ScanWorkReasonMissing:
			clauses = append(clauses, "EXISTS(SELECT 1 FROM json_each(w.reasons_json) WHERE value=?)")
			args = append(args, filters.Reason)
		default:
			return "", nil, invalidScanWorkFilter("invalid scan work item reason")
		}
	}
	switch filters.Status {
	case "":
		clauses = append(clauses, "w.status IN ('pending','failed','needs_review')")
	case "all":
	case ScanWorkStatusPending, ScanWorkStatusCompleted, ScanWorkStatusSnoozed, ScanWorkStatusIgnored, ScanWorkStatusFailed, ScanWorkStatusNeedsReview:
		clauses = append(clauses, "w.status=?")
		args = append(args, filters.Status)
	default:
		return "", nil, invalidScanWorkFilter("invalid scan work item status")
	}
	switch filters.Sort {
	case "", "id", "id_asc", "id_desc":
	default:
		return "", nil, invalidScanWorkFilter("invalid scan work item sort")
	}
	if filters.After < 0 {
		return "", nil, invalidScanWorkFilter("scan work item cursor must be non-negative")
	}
	if filters.After > 0 {
		if filters.Sort == "id_desc" {
			clauses = append(clauses, "w.id<?")
		} else {
			clauses = append(clauses, "w.id>? ")
		}
		args = append(args, filters.After)
	}
	return "WHERE " + strings.Join(clauses, " AND "), args, nil
}

func invalidScanWorkFilter(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidScanWorkFilter, message)
}

func scanScanWorkItem(row interface{ Scan(...any) error }) (ScanWorkItem, error) {
	var item ScanWorkItem
	var mediaID, showID, episodeID, season sql.NullInt64
	var reasonsJSON, filesJSON, completedAt string
	var mediaKind, scope string
	var missing int
	if err := row.Scan(&item.ID, &item.ScanID, &item.SourceID, &mediaID, &showID, &episodeID, &season,
		&mediaKind, &scope, &item.ChangeType, &reasonsJSON, &filesJSON, &item.NextAction, &item.Status, &item.Attempt,
		&item.CreatedAt, &item.UpdatedAt, &completedAt, &item.Title, &item.RelativePath, &missing); err != nil {
		return ScanWorkItem{}, err
	}
	item.MediaKind = mediaKind
	item.Scope = scope
	if mediaID.Valid {
		item.MediaItemID = &mediaID.Int64
	}
	if showID.Valid {
		item.ShowID = &showID.Int64
	}
	if episodeID.Valid {
		item.EpisodeID = &episodeID.Int64
	}
	if season.Valid {
		value := int(season.Int64)
		item.SeasonNumber = &value
	}
	if err := json.Unmarshal([]byte(reasonsJSON), &item.Reasons); err != nil || item.Reasons == nil {
		item.Reasons = []string{}
	}
	if err := json.Unmarshal([]byte(filesJSON), &item.AffectedFiles); err != nil || item.AffectedFiles == nil {
		item.AffectedFiles = []string{}
	}
	item.CompletedAt = completedAt
	item.Missing = missing != 0
	if item.RelativePath == "" && len(item.AffectedFiles) > 0 {
		item.RelativePath = item.AffectedFiles[0]
	}
	return item, nil
}
