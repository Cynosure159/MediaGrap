package httpapi_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/httpapi"
	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/settings"
)

func TestTVBatchPreviewAndSelectedEnqueue(t *testing.T) {
	tc := setupTestContext(t)
	lib := library.NewService(tc.db, []string{tc.mediaRoot})
	meta := metadata.NewService(tc.db, tvJobHTTPProvider{})
	batch := metadata.NewTVBatchService(tc.db, meta, lib, nil)
	tc.server = httpapi.NewServer(slog.Default(), tc.db, httpapi.BuildInfo{}, tc.authService, lib, meta, settings.NewService(tc.db, settings.Defaults{MediaRoots: []string{tc.mediaRoot}}), httpapi.RuntimePaths{TVBatch: batch})
	if err := os.MkdirAll(filepath.Join(tc.mediaRoot, "Show"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`,
		`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`,
		`INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Synthetic')`,
	} {
		if _, err := tc.db.Exec(query, tc.mediaRoot); err != nil {
			t.Fatal(err)
		}
	}
	tc.createAdminSession(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tv/batch-plans", strings.NewReader(`{"targets":[{"showId":1,"scope":"show","nfo":true}]}`))
	rec := tc.doRequest(req, true, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	var plan metadata.TVBatchPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Executable != 1 || len(plan.Targets) != 1 || filepath.IsAbs(plan.Targets[0].TargetPath) {
		t.Fatalf("plan=%+v", plan)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tv/batch-plans/"+plan.ID+"/enqueue", strings.NewReader(`{"targetIds":[1]}`))
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("enqueue: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTVCandidateComparisonIsReadOnlyAndShowsLocks(t *testing.T) {
	tc := setupTestContext(t)
	lib := library.NewService(tc.db, []string{tc.mediaRoot})
	meta := metadata.NewService(tc.db, tvJobHTTPProvider{})
	batch := metadata.NewTVBatchService(tc.db, meta, lib, nil)
	tc.server = httpapi.NewServer(slog.Default(), tc.db, httpapi.BuildInfo{}, tc.authService, lib, meta, settings.NewService(tc.db, settings.Defaults{MediaRoots: []string{tc.mediaRoot}}), httpapi.RuntimePaths{TVBatch: batch})
	if err := os.MkdirAll(filepath.Join(tc.mediaRoot, "Show", "Season 01"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E01.mkv"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`, tc.mediaRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Show/Season 01/Show.S01E01.mkv','Synthetic',9,'2026')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(1,1,1,1,1,1,'Synthetic')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO tv_metadata(show_id,provider,provider_id,title,locked_fields_json) VALUES(1,'tmdb','41','Local title','["title"]')`); err != nil {
		t.Fatal(err)
	}
	tc.createAdminSession(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows/1/candidate-comparison?q=Synthetic", nil)
	rec := tc.doRequest(req, true, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("comparison: %d %s", rec.Code, rec.Body.String())
	}
	var comparison metadata.TVCandidateComparison
	if err := json.Unmarshal(rec.Body.Bytes(), &comparison); err != nil {
		t.Fatal(err)
	}
	if comparison.Local.Title != "Local title" || len(comparison.LockedFields) != 1 || comparison.LockedFields[0] != "title" || len(comparison.Items) != 1 {
		t.Fatalf("comparison=%+v", comparison)
	}
	var title string
	if err := tc.db.QueryRow(`SELECT title FROM tv_metadata WHERE show_id=1`).Scan(&title); err != nil || title != "Local title" {
		t.Fatalf("comparison mutated metadata: %q %v", title, err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tv/shows/1/metadata", strings.NewReader(`{"title":"Edited title","provider":"tmdb","providerId":"41","lockedFields":["title"]}`))
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("save metadata: %d %s", rec.Code, rec.Body.String())
	}
	var locks string
	if err := tc.db.QueryRow(`SELECT title,locked_fields_json FROM tv_metadata WHERE show_id=1`).Scan(&title, &locks); err != nil || title != "Edited title" || locks != `["title"]` {
		t.Fatalf("saved metadata: %q %q %v", title, locks, err)
	}
}
