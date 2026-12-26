// Package events records immutable external events inside the business transaction.
package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const summaryEventType = "library.summary"

// SummaryError reports a failure to build the optional library summary while
// leaving the authoritative terminal job event available to the caller.
type SummaryError struct {
	Err error
}

func (e *SummaryError) Error() string { return "build library summary: " + e.Err.Error() }
func (e *SummaryError) Unwrap() error { return e.Err }

type addedItem struct {
	ID       int64  `json:"id"`
	SourceID int64  `json:"sourceId"`
	Title    string `json:"title"`
	Year     *int   `json:"year,omitempty"`
	Path     string `json:"path"`
	Link     string `json:"link"`
}

type missingEpisode struct {
	ShowID        int64  `json:"showId"`
	ShowTitle     string `json:"showTitle"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
	Title         string `json:"title"`
	AirDate       string `json:"airDate"`
	Link          string `json:"link"`
}

type missingItem struct {
	ID       int64  `json:"id"`
	SourceID int64  `json:"sourceId"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Link     string `json:"link"`
}

type reviewItem struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	Link   string `json:"link"`
}

type summaryData struct {
	JobID           int64            `json:"jobId"`
	SourceID        int64            `json:"sourceId"`
	AddedCount      int              `json:"addedCount"`
	RestoredCount   int              `json:"restoredCount"`
	MissingCount    int              `json:"missingCount"`
	Added           []addedItem      `json:"added,omitempty"`
	Restored        []addedItem      `json:"restored,omitempty"`
	Missing         []missingItem    `json:"missing,omitempty"`
	MissingEpisodes []missingEpisode `json:"missingEpisodes,omitempty"`
	NeedsReview     []reviewItem     `json:"needsReview,omitempty"`
	SummaryLink     string           `json:"summaryLink"`
}

// JobCompleted must share the transaction that commits the job terminal state.
// The optional public URL is used only to turn relative return links into
// absolute links. Relative links remain valid when it is empty.
func JobCompleted(ctx context.Context, tx *sql.Tx, id int64, publicURL ...string) error {
	var kind, state, payload string
	var source sql.NullInt64
	var version int64
	var scanAdded, scanRestored, scanMissing sql.NullInt64
	var addedJSON, restoredJSON, missingJSON string
	if err := tx.QueryRowContext(ctx, `UPDATE jobs SET event_version=event_version+1 WHERE id=? RETURNING kind,state,source_id,event_version,payload,scan_added,scan_restored,scan_missing,scan_added_ids,scan_restored_ids,scan_missing_ids`, id).Scan(&kind, &state, &source, &version, &payload, &scanAdded, &scanRestored, &scanMissing, &addedJSON, &restoredJSON, &missingJSON); err != nil {
		return err
	}
	eventID := "evt_" + uuid.NewString()
	now := time.Now().UTC()
	body, err := json.Marshal(struct {
		ID            string `json:"id"`
		SchemaVersion int    `json:"schemaVersion"`
		Type          string `json:"type"`
		OccurredAt    string `json:"occurredAt"`
		Aggregate     any    `json:"aggregate"`
		Data          any    `json:"data"`
	}{eventID, 1, "job." + state, now.Format(time.RFC3339Nano), struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Version int64  `json:"version"`
	}{"job", strconv.FormatInt(id, 10), version}, struct {
		JobID    int64  `json:"jobId"`
		Kind     string `json:"kind"`
		SourceID *int64 `json:"sourceId"`
		State    string `json:"state"`
	}{id, kind, nullableInt64(source), state}})
	if err != nil {
		return err
	}
	if len(body) > 64<<10 {
		return errors.New("event exceeds payload limit")
	}
	if err := insertEvent(ctx, tx, eventID, "job."+state, strconv.FormatInt(id, 10), version, source, body, now); err != nil {
		return err
	}
	if source.Valid {
		base := ""
		if len(publicURL) > 0 {
			base = strings.TrimRight(strings.TrimSpace(publicURL[0]), "/")
		}
		if summary, ok, err := buildSummary(ctx, tx, id, kind, state, source.Int64, payload, scanAdded, scanRestored, scanMissing, addedJSON, restoredJSON, missingJSON, base); err != nil {
			return &SummaryError{Err: err}
		} else if ok {
			if err := insertSummary(ctx, tx, id, version, source.Int64, summary, now); err != nil {
				return &SummaryError{Err: err}
			}
		}
	}
	return nil
}

func nullableInt64(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return &value.Int64
}

func insertEvent(ctx context.Context, tx *sql.Tx, id, eventType, aggregateID string, version int64, source sql.NullInt64, body []byte, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO system_events(id,event_type,aggregate_id,aggregate_version,source_id,payload_bytes,occurred_at) VALUES(?,?,?,?,?,?,?)`, id, eventType, aggregateID, version, nullableInt64(source), body, now.UnixMilli())
	return err
}

func link(base, relative string) string {
	if base == "" {
		return relative
	}
	return base + relative
}

func mediaLink(base string, id, showID, season, episode int64) string {
	if showID > 0 {
		return link(base, fmt.Sprintf("/shows?show=%d&season=%d&episode=%d", showID, season, episode))
	}
	return link(base, fmt.Sprintf("/movies?movie=%d", id))
}

func scanIDs(raw string) []int64 {
	var values []int64
	if json.Unmarshal([]byte(raw), &values) != nil {
		return nil
	}
	return values
}

func queryAdded(ctx context.Context, tx *sql.Tx, base string, ids []int64) ([]addedItem, error) {
	if len(ids) == 0 {
		return []addedItem{}, nil
	}
	encoded, _ := json.Marshal(ids)
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.source_id,COALESCE(NULLIF(meta.title,''),m.title_hint),COALESCE(meta.year,m.year_hint),m.relative_path,COALESCE(e.show_id,0),COALESCE(e.season_number,0),COALESCE(e.episode_start,0) FROM media_items m LEFT JOIN media_metadata meta ON meta.media_item_id=m.id LEFT JOIN tv_episodes e ON e.media_item_id=m.id WHERE m.id IN (SELECT value FROM json_each(?)) ORDER BY m.id`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []addedItem{}
	for rows.Next() {
		var item addedItem
		var showID, season, episode int64
		if err := rows.Scan(&item.ID, &item.SourceID, &item.Title, &item.Year, &item.Path, &showID, &season, &episode); err != nil {
			return nil, err
		}
		item.Path = filepath.ToSlash(item.Path)
		item.Link = mediaLink(base, item.ID, showID, season, episode)
		items = append(items, item)
	}
	return items, rows.Err()
}

func queryMissing(ctx context.Context, tx *sql.Tx, base string, ids []int64) ([]missingItem, error) {
	if len(ids) == 0 {
		return []missingItem{}, nil
	}
	encoded, _ := json.Marshal(ids)
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.source_id,COALESCE(NULLIF(meta.title,''),m.title_hint),m.relative_path,COALESCE(e.show_id,0),COALESCE(e.season_number,0),COALESCE(e.episode_start,0) FROM media_items m LEFT JOIN media_metadata meta ON meta.media_item_id=m.id LEFT JOIN tv_episodes e ON e.media_item_id=m.id WHERE m.id IN (SELECT value FROM json_each(?)) ORDER BY m.id`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []missingItem{}
	for rows.Next() {
		var item missingItem
		var showID, season, episode int64
		if err := rows.Scan(&item.ID, &item.SourceID, &item.Title, &item.Path, &showID, &season, &episode); err != nil {
			return nil, err
		}
		item.Path = filepath.ToSlash(item.Path)
		item.Link = mediaLink(base, item.ID, showID, season, episode)
		items = append(items, item)
	}
	return items, rows.Err()
}

func queryMissingEpisodes(ctx context.Context, tx *sql.Tx, sourceID int64, base string) ([]missingEpisode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sh.id,COALESCE(NULLIF(tm.title,''),sh.title_hint),ep.season_number,ep.episode_number,ep.title,ep.air_date FROM tv_shows sh LEFT JOIN tv_metadata tm ON tm.show_id=sh.id JOIN tv_episode_metadata ep ON ep.show_id=sh.id WHERE sh.source_id=? AND ep.episode_number>0 AND ep.air_date!='' AND date(ep.air_date)<=date('now') AND NOT EXISTS (SELECT 1 FROM tv_episodes local JOIN media_items m ON m.id=local.media_item_id WHERE local.show_id=sh.id AND local.season_number=ep.season_number AND m.missing=0 AND ep.episode_number BETWEEN local.episode_start AND local.episode_end) ORDER BY sh.id,ep.season_number,ep.episode_number LIMIT 200`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []missingEpisode{}
	for rows.Next() {
		var item missingEpisode
		if err := rows.Scan(&item.ShowID, &item.ShowTitle, &item.SeasonNumber, &item.EpisodeNumber, &item.Title, &item.AirDate); err != nil {
			return nil, err
		}
		item.Link = link(base, fmt.Sprintf("/shows?show=%d&season=%d", item.ShowID, item.SeasonNumber))
		items = append(items, item)
	}
	return items, rows.Err()
}

func queryReview(ctx context.Context, tx *sql.Tx, jobID int64, kind, state, payload, base string) ([]reviewItem, error) {
	items := []reviewItem{}
	var planID string
	if kind == "rename_execute" || kind == "artwork_download" || kind == "tv_artwork_download" {
		var value struct {
			PlanID string `json:"planId"`
		}
		_ = json.Unmarshal([]byte(payload), &value)
		planID = value.PlanID
	}
	switch kind {
	case "rename_execute":
		var showID, mediaID int64
		var title string
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(tv_show_id,0),COALESCE(media_item_id,0),COALESCE((SELECT title FROM media_metadata WHERE media_item_id=rename_plans.media_item_id), '') FROM rename_plans WHERE id=? AND state='needs_review'`, planID).Scan(&showID, &mediaID, &title); err == nil {
			items = append(items, reviewItem{Kind: "rename", ID: planID, Title: title, Reason: "needs_review", Link: link(base, fmt.Sprintf("/jobs?plan=%s", url.QueryEscape(planID)))})
		}
	case "tv_season_scrape":
		rows, err := tx.QueryContext(ctx, `SELECT t.target_id,t.error_code,COALESCE(tm.title,sh.title_hint),sh.id,t.snapshot_json FROM tv_season_job_targets t JOIN tv_season_jobs j ON j.job_id=t.job_id JOIN tv_shows sh ON sh.id=j.show_id LEFT JOIN tv_metadata tm ON tm.show_id=sh.id WHERE t.job_id=? AND t.status='needs_review' ORDER BY t.target_id LIMIT 200`, jobID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int
			var reason, title, snapshot string
			var showID int64
			if err := rows.Scan(&id, &reason, &title, &showID, &snapshot); err != nil {
				rows.Close()
				return nil, err
			}
			var target struct {
				Episode int `json:"Episode"`
			}
			_ = json.Unmarshal([]byte(snapshot), &target)
			items = append(items, reviewItem{Kind: "tv_write", ID: fmt.Sprintf("%d:%d", jobID, id), Title: title, Reason: reason, Link: link(base, fmt.Sprintf("/shows?show=%d", showID))})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	case "automation_apply":
		rows, err := tx.QueryContext(ctx, `SELECT id,state FROM automation_plans WHERE job_id=?`, jobID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var planState string
			if err := rows.Scan(&id, &planState); err != nil {
				rows.Close()
				return nil, err
			}
			var done int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM automation_operations WHERE plan_id=? AND state='done'`, id).Scan(&done); err != nil {
				rows.Close()
				return nil, err
			}
			if planState == "applied" || planState == "previewed" || planState == "approved" || planState == "queued" || (planState != "needs_review" && done == 0) {
				continue
			}
			items = append(items, reviewItem{Kind: "automation", ID: id, Reason: "needs_review", Link: link(base, "/settings?section=automation")})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	case "automation_task":
		// Keep the legacy task projection for databases created before the
		// persisted apply job kind was introduced.
		var id string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM automation_plans WHERE job_id=? AND state='needs_review'`, jobID).Scan(&id); err == nil {
			items = append(items, reviewItem{Kind: "automation", ID: id, Reason: "needs_review", Link: link(base, "/settings?section=automation")})
		}
	case "scan":
		// A scan does not itself create a needs-review result. C3 write jobs
		// publish their scoped result through their own terminal event.
		return items, nil
	default:
		_ = state
	}
	return items, nil
}

func buildSummary(ctx context.Context, tx *sql.Tx, jobID int64, kind, state string, sourceID int64, payload string, added, restored, missing sql.NullInt64, addedJSON, restoredJSON, missingJSON, base string) (summaryData, bool, error) {
	summary := summaryData{JobID: jobID, SourceID: sourceID, SummaryLink: link(base, fmt.Sprintf("/jobs?job=%d", jobID))}
	summary.AddedCount = intValue(added)
	summary.RestoredCount = intValue(restored)
	summary.MissingCount = intValue(missing)
	if kind == "scan" {
		if state != "succeeded" && state != "failed" || summary.AddedCount == 0 && summary.RestoredCount == 0 && summary.MissingCount == 0 {
			return summary, false, nil
		}
		var err error
		if summary.Added, err = queryAdded(ctx, tx, base, scanIDs(addedJSON)); err != nil {
			return summary, false, err
		}
		if summary.Restored, err = queryAdded(ctx, tx, base, scanIDs(restoredJSON)); err != nil {
			return summary, false, err
		}
		if summary.Missing, err = queryMissing(ctx, tx, base, scanIDs(missingJSON)); err != nil {
			return summary, false, err
		}
		if summary.MissingEpisodes, err = queryMissingEpisodes(ctx, tx, sourceID, base); err != nil {
			return summary, false, err
		}
		return summary, true, nil
	}
	review, err := queryReview(ctx, tx, jobID, kind, state, payload, base)
	if err != nil {
		return summary, false, err
	}
	if len(review) == 0 {
		return summary, false, nil
	}
	summary.NeedsReview = review
	return summary, true, nil
}

func intValue(value sql.NullInt64) int {
	if !value.Valid {
		return 0
	}
	return int(value.Int64)
}

func insertSummary(ctx context.Context, tx *sql.Tx, jobID, version, sourceID int64, summary summaryData, now time.Time) error {
	eventID := "evt_" + uuid.NewString()
	body, err := json.Marshal(struct {
		ID            string      `json:"id"`
		SchemaVersion int         `json:"schemaVersion"`
		Type          string      `json:"type"`
		OccurredAt    string      `json:"occurredAt"`
		Aggregate     any         `json:"aggregate"`
		Data          summaryData `json:"data"`
	}{eventID, 1, summaryEventType, now.Format(time.RFC3339Nano), struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Version int64  `json:"version"`
	}{"library", strconv.FormatInt(jobID, 10), version}, summary})
	if err != nil {
		return err
	}
	if len(body) > 64<<10 {
		return errors.New("summary event exceeds payload limit")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO system_events(id,event_type,aggregate_id,aggregate_version,source_id,payload_bytes,occurred_at) VALUES(?,?,?,?,?,?,?)`, eventID, summaryEventType, strconv.FormatInt(jobID, 10), version, sourceID, body, now.UnixMilli())
	return err
}
