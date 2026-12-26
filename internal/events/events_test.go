package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func eventFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func commitJobEvent(t *testing.T, db *sql.DB, jobID int64, publicURL string) {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE jobs SET state='succeeded',completed_at=datetime('now') WHERE id=?`, jobID); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := JobCompleted(context.Background(), tx, jobID, publicURL); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestScanSummaryEventContainsReturnLinksAndMissingEpisodes(t *testing.T) {
	db := eventFixture(t)
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(10,1,'Movie/Movie.mkv','Movie',1,'2026')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(11,1,'Missing/Missing.mkv','Missing title',1,'2026',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs(id,source_id,kind,state,scan_added,scan_restored,scan_missing,scan_added_ids,scan_restored_ids,scan_missing_ids) VALUES(7,1,'scan','running',1,0,1,'[10]','[]','[11]')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(20,1,'Show','Show')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,air_date) VALUES(20,1,3,'Third episode','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	commitJobEvent(t, db, 7, "https://mediagrap.example")
	rows, err := db.Query(`SELECT event_type,payload_bytes FROM system_events ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var types []string
	var summary []byte
	for rows.Next() {
		var kind string
		var payload []byte
		if err := rows.Scan(&kind, &payload); err != nil {
			t.Fatal(err)
		}
		types = append(types, kind)
		if kind == summaryEventType {
			summary = payload
		}
	}
	if len(types) != 2 || summary == nil {
		t.Fatalf("event types: %v", types)
	}
	var body struct {
		Type string `json:"type"`
		Data struct {
			SummaryLink string `json:"summaryLink"`
			Added       []struct {
				Link string `json:"link"`
			} `json:"added"`
			MissingFiles []struct {
				ID       int64  `json:"id"`
				SourceID int64  `json:"sourceId"`
				Title    string `json:"title"`
				Path     string `json:"path"`
				Link     string `json:"link"`
			} `json:"missing"`
			Missing []struct {
				Link string `json:"link"`
			} `json:"missingEpisodes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(summary, &body); err != nil {
		t.Fatal(err)
	}
	if body.Type != summaryEventType || body.Data.SummaryLink != "https://mediagrap.example/jobs?job=7" || len(body.Data.Added) != 1 || body.Data.Added[0].Link != "https://mediagrap.example/movies?movie=10" {
		t.Fatalf("summary body: %s", summary)
	}
	if len(body.Data.MissingFiles) != 1 || body.Data.MissingFiles[0].ID != 11 || body.Data.MissingFiles[0].SourceID != 1 || body.Data.MissingFiles[0].Title != "Missing title" || body.Data.MissingFiles[0].Path != "Missing/Missing.mkv" || body.Data.MissingFiles[0].Link != "https://mediagrap.example/movies?movie=11" {
		t.Fatalf("missing file details: %s", summary)
	}
	if len(body.Data.Missing) != 1 || !strings.Contains(body.Data.Missing[0].Link, "/shows?show=20&season=1") {
		t.Fatalf("missing links: %s", summary)
	}
}

func TestScanWithoutChangesDoesNotPublishSummary(t *testing.T) {
	db := eventFixture(t)
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies','/media'),(2,'Other','/other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs(id,source_id,kind,state,scan_added,scan_restored,scan_missing) VALUES(7,1,'scan','running',0,0,0)`); err != nil {
		t.Fatal(err)
	}
	commitJobEvent(t, db, 7, "")
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM system_events WHERE event_type=?`, summaryEventType).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("summary count %d", count)
	}
}

func TestAutomationApplySummaryUsesReviewStateAndReachableLink(t *testing.T) {
	db := eventFixture(t)
	if _, err := db.Exec(`INSERT INTO users(id,username,password_hash) VALUES(1,'admin','hash')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(10,1,'Movie/Movie.mkv','Movie',1,'2026')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO api_tokens(id,name,owner_user_id,token_prefix,token_hash,scopes_json,source_ids_json,expires_at,created_at) VALUES('token','fixture',1,'test',X'42','[]','[1]',0,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs(id,source_id,kind,state,payload) VALUES(7,1,'automation_apply','running','{"planId":"plan/a"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO automation_plans(id,token_id,source_id,media_id,kind,digest,operations_json,state,created_at,expires_at,job_id,root_identity,metadata_digest) VALUES('plan/a','token',1,10,'write','','[]','needs_review',0,0,7,'','')`); err != nil {
		t.Fatal(err)
	}
	commitJobEvent(t, db, 7, "https://mediagrap.example")
	var payload []byte
	if err := db.QueryRow(`SELECT payload_bytes FROM system_events WHERE event_type=?`, summaryEventType).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Data struct {
			NeedsReview []struct {
				ID   string `json:"id"`
				Link string `json:"link"`
			} `json:"needsReview"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.NeedsReview) != 1 || body.Data.NeedsReview[0].ID != "plan/a" || body.Data.NeedsReview[0].Link != "https://mediagrap.example/settings?section=automation" {
		t.Fatalf("automation summary: %s", payload)
	}
}

func TestRenameReviewLinkUsesJobsRouteAndEscapesPlan(t *testing.T) {
	db := eventFixture(t)
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs(id,source_id,kind,state,payload) VALUES(8,1,'rename_execute','running','{"planId":"plan/a"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO rename_plans(id,pattern,state,items_json) VALUES('plan/a','Title','needs_review','[]')`); err != nil {
		t.Fatal(err)
	}
	commitJobEvent(t, db, 8, "")
	var payload []byte
	if err := db.QueryRow(`SELECT payload_bytes FROM system_events WHERE event_type=?`, summaryEventType).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Data struct {
			NeedsReview []struct {
				Link string `json:"link"`
			} `json:"needsReview"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.NeedsReview) != 1 || body.Data.NeedsReview[0].Link != "/jobs?plan=plan%2Fa" {
		t.Fatalf("rename review link: %s", payload)
	}
}
