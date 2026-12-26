package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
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

type tvJobHTTPProvider struct{}

func (tvJobHTTPProvider) SearchMovies(context.Context, string, *int) ([]metadata.Candidate, error) {
	return nil, nil
}
func (tvJobHTTPProvider) Movie(context.Context, string) (metadata.Details, error) {
	return metadata.Details{}, nil
}
func (tvJobHTTPProvider) SearchTV(context.Context, string, *int) ([]metadata.Candidate, error) {
	return []metadata.Candidate{{ID: "42", Title: "Synthetic provider"}}, nil
}
func (tvJobHTTPProvider) TV(_ context.Context, id string) (metadata.TVDetails, error) {
	if id == "offline" {
		return metadata.TVDetails{}, fmt.Errorf("synthetic provider unavailable")
	}
	return metadata.TVDetails{Candidate: metadata.Candidate{ID: id, Title: "Remote show"}}, nil
}
func (tvJobHTTPProvider) TVSeason(_ context.Context, _ string, season int) ([]metadata.TVEpisodeDetails, error) {
	var episodes []metadata.TVEpisodeDetails
	for i := 1; i <= 3; i++ {
		episodes = append(episodes, metadata.TVEpisodeDetails{SeasonNumber: season, EpisodeNumber: i, Title: fmt.Sprintf("Remote S%dE%d", season, i)})
	}
	return episodes, nil
}

func setupTVJobsHTTP(t *testing.T) *testContext {
	t.Helper()
	tc := setupTestContext(t)
	lib := library.NewService(tc.db, []string{tc.mediaRoot})
	meta := metadata.NewService(tc.db, tvJobHTTPProvider{})
	tvJobs := metadata.NewTVJobService(tc.db, meta, lib, slog.Default())
	tc.server = httpapi.NewServer(slog.Default(), tc.db, httpapi.BuildInfo{}, tc.authService, lib, meta, settings.NewService(tc.db, settings.Defaults{MediaRoots: []string{tc.mediaRoot}}), httpapi.RuntimePaths{TVJobs: tvJobs})
	if err := os.MkdirAll(filepath.Join(tc.mediaRoot, "Show", "Season 01"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E01.mkv"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`,
		`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`,
		`INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`,
		`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Show/Season 01/Show.S01E01.mkv','Synthetic',9,'2026')`,
		`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(1,1,1,1,1,2,'Synthetic')`,
		`INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Synthetic')`,
	} {
		var args []any
		if strings.Contains(q, "?") {
			args = []any{tc.mediaRoot}
		}
		if _, err := tc.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	tc.createAdminSession(t)
	return tc
}
func tvJobHTTP(t *testing.T, tc *testContext, method, path, body string, auth, csrf bool, want int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := tc.doRequest(req, auth, csrf)
	if rec.Code != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), tc.mediaRoot) {
		t.Fatalf("absolute root leaked: %s", rec.Body.String())
	}
	return rec
}
func TestTVSeasonJobHTTPAuthCSRFAndContract(t *testing.T) {
	tc := setupTVJobsHTTP(t)
	enqueue := "/api/v1/tv/shows/1/seasons/1/scrape-jobs"
	body := `{"operation":"scrape_and_write_nfo"}`
	for _, path := range []string{enqueue, "/api/v1/tv/scrape-jobs/1/retry-failed"} {
		tvJobHTTP(t, tc, http.MethodPost, path, body, false, false, http.StatusUnauthorized)
		tvJobHTTP(t, tc, http.MethodPost, path, body, true, false, http.StatusForbidden)
	}
	for _, path := range []string{enqueue, "/api/v1/tv/scrape-jobs/1"} {
		tvJobHTTP(t, tc, http.MethodGet, path, "", false, false, http.StatusUnauthorized)
	}
	tvJobHTTP(t, tc, http.MethodPost, enqueue, `{}`, true, true, http.StatusBadRequest)
	tvJobHTTP(t, tc, http.MethodPost, enqueue, `{"operation":"preview"}`, true, true, http.StatusBadRequest)
	tvJobHTTP(t, tc, http.MethodPost, "/api/v1/tv/shows/1/seasons/-1/scrape-jobs", body, true, true, http.StatusBadRequest)
	tvJobHTTP(t, tc, http.MethodPost, "/api/v1/tv/shows/999/seasons/1/scrape-jobs", body, true, true, http.StatusConflict)
	rec := tvJobHTTP(t, tc, http.MethodPost, enqueue, body, true, true, http.StatusAccepted)
	var result metadata.TVJobResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Job.Kind != metadata.TVSeasonJobKind || result.Job.State != "queued" || len(result.Targets) != 2 || result.Targets[1].EpisodeNumber != 1 {
		t.Fatalf("contract: %+v", result)
	}
	for _, target := range result.Targets {
		if !filepath.IsLocal(target.TargetPath) {
			t.Fatalf("path: %s", target.TargetPath)
		}
	}
	exact := fmt.Sprintf("/api/v1/tv/scrape-jobs/%d", result.Job.ID)
	tvJobHTTP(t, tc, http.MethodGet, exact, "", true, false, http.StatusOK)
	tvJobHTTP(t, tc, http.MethodPost, enqueue, body, true, true, http.StatusConflict)
	tvJobHTTP(t, tc, http.MethodPost, exact+"/retry-failed", "", true, true, http.StatusConflict)
	tvJobHTTP(t, tc, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/cancel", result.Job.ID), "", true, true, http.StatusOK)
	tvJobHTTP(t, tc, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/retry", result.Job.ID), "", true, true, http.StatusConflict)
	// TV target identifiers never confer authority to apply a generic browser plan.
	tvJobHTTP(t, tc, http.MethodPost, fmt.Sprintf("/api/v1/write-plans/%d/apply", result.Targets[0].ID), "", true, true, http.StatusConflict)
	var count int
	if err := tc.db.QueryRow(`SELECT COUNT(*) FROM write_plans`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("generic plans: %d %v", count, err)
	}
	if _, err := tc.db.Exec(`UPDATE tv_season_job_targets SET status='failed' WHERE job_id=? AND target_id=2`, result.Job.ID); err != nil {
		t.Fatal(err)
	}
	rec = tvJobHTTP(t, tc, http.MethodPost, exact+"/retry-failed", "", true, true, http.StatusAccepted)
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Job.RetryCount != 1 || result.Targets[0].Status != "pending" {
		t.Fatalf("retry: %+v", result)
	}
	tvJobHTTP(t, tc, http.MethodPost, exact+"/retry-failed", "", true, true, http.StatusConflict)
	tvJobHTTP(t, tc, http.MethodGet, "/api/v1/tv/scrape-jobs/999", "", true, false, http.StatusNotFound)
}
func TestTVSeasonJobHTTPReloadListScopingAndLimit(t *testing.T) {
	tc := setupTVJobsHTTP(t)
	path := "/api/v1/tv/shows/1/seasons/1/scrape-jobs"
	var last int64
	for i := 0; i < 22; i++ {
		rec := tvJobHTTP(t, tc, http.MethodPost, path, `{"operation":"scrape_and_write_nfo"}`, true, true, http.StatusAccepted)
		var result metadata.TVJobResult
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		last = result.Job.ID
		tvJobHTTP(t, tc, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/cancel", last), "", true, true, http.StatusOK)
	}
	rec := tvJobHTTP(t, tc, http.MethodGet, path, "", true, false, http.StatusOK)
	var list struct {
		Items []metadata.TVJobSummary `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 20 || list.Items[0].Job.ID != last || list.Items[19].Job.ID != last-19 {
		t.Fatalf("list: %+v", list)
	}
	if strings.Contains(rec.Body.String(), `"targets"`) {
		t.Fatal("summary included full targets")
	}
	for _, scope := range []string{"/api/v1/tv/shows/1/seasons/2/scrape-jobs", "/api/v1/tv/shows/2/seasons/1/scrape-jobs"} {
		rec = tvJobHTTP(t, tc, http.MethodGet, scope, "", true, false, http.StatusOK)
		if !strings.Contains(rec.Body.String(), `"items":[]`) {
			t.Fatalf("wrong scope: %s", rec.Body.String())
		}
	}
}
