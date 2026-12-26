package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/library"
)

func TestRenameScopeAndConfirmation(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	s := library.NewService(tc.db, []string{tc.mediaRoot})
	source, err := s.CreateSource(t.Context(), "Synthetic", tc.mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Show.S00E01.mkv", "Show.S00E01.ass"} {
		if err = os.WriteFile(filepath.Join(tc.mediaRoot, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.ScanForAutomation(t.Context(), 0, source.ID, nil); err != nil {
		t.Fatal(err)
	}
	var show, id int64
	if err = tc.db.QueryRow("SELECT show_id,media_item_id FROM tv_episodes").Scan(&show, &id); err != nil {
		t.Fatal(err)
	}
	post := func(url, body string, csrf bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/"+url, strings.NewReader(body))
		rec := tc.doRequest(req, true, csrf)
		if rec.Code != want {
			t.Fatalf("POST %s: status %d, want %d: %s", url, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	preview := func(pattern string) string {
		t.Helper()
		raw := post(fmt.Sprintf("tv/shows/%d/rename-plans", show), fmt.Sprintf(`{"pattern":"%s","seasonNumber":0,"episodeId":%d}`, pattern, id), true, http.StatusCreated)
		var p library.RenamePlan
		if err = json.Unmarshal([]byte(raw), &p); err != nil || len(p.Items) != 2 || p.TVShowID == nil || *p.TVShowID != show || p.SeasonNumber == nil || *p.SeasonNumber != 0 || p.EpisodeID == nil || *p.EpisodeID != id || strings.Contains(raw, tc.mediaRoot) {
			t.Fatalf("scope or paths: %s, %v", raw, err)
		}
		return "rename-plans/" + p.ID + "/apply"
	}
	blocked := preview("No number")
	if raw := post(blocked, "", true, http.StatusConflict); !strings.Contains(raw, "rename_conflict") {
		t.Fatalf("missing conflict code %q", raw)
	}
	apply := preview("Show.S00E01.New")
	post(apply, "", false, http.StatusForbidden)
	var job library.Job
	if err = json.Unmarshal([]byte(post(apply, "", true, http.StatusAccepted)), &job); err != nil {
		t.Fatal(err)
	}
	post(apply, "", true, http.StatusConflict)
	post(fmt.Sprintf("jobs/%d/cancel", job.ID), "", true, http.StatusOK)
	post(apply, "", true, http.StatusConflict)
	post(fmt.Sprintf("jobs/%d/retry", job.ID), "", true, http.StatusConflict)
	get := httptest.NewRequest(http.MethodGet, "/api/v1/"+strings.TrimSuffix(apply, "/apply"), nil)
	rec := tc.doRequest(get, true, false)
	var result library.RenamePlan
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.State != "cancelled" || len(result.Items) != 2 {
		t.Fatalf("cancelled plan: %d %s", rec.Code, rec.Body)
	}
	for _, item := range result.Items {
		if item.Status != "skipped" {
			t.Fatalf("cancelled row: %+v", item)
		}
		if _, err = os.Stat(filepath.Join(tc.mediaRoot, item.CurrentPath)); err != nil {
			t.Fatal(err)
		}
	}
	var jobs int
	if err = tc.db.QueryRow("SELECT COUNT(*) FROM jobs WHERE kind='rename_execute'").Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("%d jobs: %v", jobs, err)
	}
}

func TestRenameReadOnlyPaths(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses filesystem write permissions")
	}
	for _, dir := range []string{".", "Show/Season 01"} {
		t.Run(dir, func(t *testing.T) {
			tc := setupTVJobsHTTP(t)
			path := filepath.Join(tc.mediaRoot, dir)
			if err := os.Chmod(path, 0555); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(path, 0700)
			rec := tvJobHTTP(t, tc, http.MethodPost, "/api/v1/tv/shows/1/rename-plans", `{"pattern":"New.S01E01E02"}`, true, true, http.StatusCreated)
			var p library.RenamePlan
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || !p.HasConflicts || len(p.Warnings) != 1 || p.Warnings[0] != "read_only" {
				t.Fatalf("expected only read_only: %s %v", rec.Body, err)
			}
			tvJobHTTP(t, tc, http.MethodPost, "/api/v1/rename-plans/"+p.ID+"/apply", "", true, true, http.StatusConflict)
		})
	}
}
