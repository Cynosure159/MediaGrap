package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

// Both seasons use the show directory. Its only season.nfo belongs to S01.
func flatTVShow(t *testing.T) *testContext {
	t.Helper()
	tc := twoSeasonShow(t)
	show := filepath.Join(tc.mediaRoot, "Show")
	for season := 1; season <= 2; season++ {
		dir := fmt.Sprintf("Season %02d", season)
		for episode := 1; episode <= 3; episode++ {
			for _, ext := range []string{"mkv", "nfo"} {
				file := fmt.Sprintf("Show.S%02dE%02d.%s", season, episode, ext)
				if err := os.Rename(filepath.Join(show, dir, file), filepath.Join(show, file)); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := tc.db.Exec(`UPDATE media_items SET relative_path=replace(relative_path, ?, '')`, dir+"/"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(show, "Season 01", "season.nfo"), filepath.Join(show, "season.nfo")); err != nil {
		t.Fatal(err)
	}
	return tc
}

func TestSharedSeasonNFOAllowsIndependentLibraryEdits(t *testing.T) {
	tc := flatTVShow(t)
	before := tvFiles(t, tc)
	want := tvMetadata(t, tc)
	if len(want.Seasons) != 1 || want.Seasons[0].Title != "Volume 1" {
		t.Fatalf("incorrect season import: %+v", want.Seasons)
	}
	const edit = `{"kind":"season","seasonNumber":2,"title":"Second winter","overview":"Snow"}`
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", edit, true, true, 200)
	want.Seasons = append(want.Seasons, metadata.TVSeasonDetails{SeasonNumber: 2, Title: "Second winter", Overview: "Snow"})
	res := tvJobHTTP(t, tc, http.MethodGet, tvShowURL, "", true, false, 200)
	var detail struct {
		Metadata            metadata.TVRecord
		SharedSeasonNumbers []int
	}
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(detail.Metadata, want) || !reflect.DeepEqual(detail.SharedSeasonNumbers, []int{1, 2}) {
		t.Fatalf("reopened shared seasons: %+v", detail)
	}
	for _, body := range []string{seasonEdit, edit} {
		tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/nfo-plans", body, true, true, 409)
	}
	if !reflect.DeepEqual(before, tvFiles(t, tc)) {
		t.Fatal("library edit changed a shared sidecar")
	}
}

func TestTVSeasonConfirmationRejectsNewSharedPath(t *testing.T) {
	tc := flatTVShow(t)
	want, files := tvMetadata(t, tc), tvFiles(t, tc)
	setSecondMissing := func(missing bool) {
		t.Helper()
		if _, err := tc.db.Exec(`UPDATE media_items SET missing=? WHERE id IN (SELECT media_item_id FROM tv_episodes WHERE season_number=2)`, missing); err != nil {
			t.Fatal(err)
		}
	}
	setSecondMissing(true)
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", seasonEdit, 201)
	setSecondMissing(false)
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409)
	if !reflect.DeepEqual(tvMetadata(t, tc), want) || !reflect.DeepEqual(tvFiles(t, tc), files) {
		t.Fatal("confirmation changed a newly shared target")
	}
}

func TestTVScrapeRejectsSharedSeasonBeforeReplacingMetadata(t *testing.T) {
	tc := flatTVShow(t)
	tvMetadata(t, tc)
	if _, err := tc.db.Exec(`UPDATE tv_metadata SET provider='tmdb'; UPDATE tv_seasons SET title='Second' WHERE season_number=2`); err != nil {
		t.Fatal(err)
	}
	read := func() metadata.TVRecord {
		t.Helper()
		record, err := metadata.NewService(tc.db, nil).TVRecord(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	want, files := read(), tvFiles(t, tc)
	for _, request := range []struct{ path, body string }{
		{"/select", `{"candidateId":"99"}`},
		{"/seasons/1/scrape", ""}, {"/seasons/2/scrape", ""},
		{"/seasons/1/scrape-jobs", `{"operation":"scrape_and_write_nfo"}`},
	} {
		t.Run(strings.TrimPrefix(request.path, "/"), func(t *testing.T) {
			res := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+request.path, request.body, true, true, 409)
			if !strings.Contains(res.Body.String(), "season.nfo") || !strings.Contains(res.Body.String(), "share") {
				t.Fatalf("missing shared file explanation: %s", res.Body)
			}
			if got := read(); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(tvFiles(t, tc), files) {
				t.Fatalf("conflict changed metadata or files: %+v", got)
			}
			var n int
			if err := tc.db.QueryRow(`SELECT (SELECT COUNT(*) FROM write_plans) + (SELECT COUNT(*) FROM tv_season_jobs) + (SELECT COUNT(*) FROM audit_entries WHERE action LIKE 'tv.nfo.%')`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("conflict created plans, jobs or audit entries: %d, %v", n, err)
			}
		})
	}
}

func TestTVScrapeRejectsNonRegularTargetBeforeSaving(t *testing.T) {
	tc := twoSeasonShow(t)
	want := tvMetadata(t, tc)
	target := filepath.Join(tc.mediaRoot, "Show", "Season 02", "Show.S02E03.nfo")
	if err := os.Rename(target, target+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	files := tvFiles(t, tc)
	for _, path := range []string{"/select", "/seasons/2/scrape"} {
		res := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+path, `{"candidateId":"99"}`, true, true, 409)
		if !strings.Contains(res.Body.String(), "regular file") || !reflect.DeepEqual(tvMetadata(t, tc), want) || !reflect.DeepEqual(tvFiles(t, tc), files) {
			t.Fatalf("leaf conflict was not rejected before replacement: %s", res.Body)
		}
	}
}

func TestTVScrapeOnlyChecksOwnershipOfSelectedSeason(t *testing.T) {
	tc := flatTVShow(t)
	tvMetadata(t, tc)
	if err := os.MkdirAll(filepath.Join(tc.mediaRoot, "Show", "Season 03"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Show", "Season 03", "Show.S03E01.mkv"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`UPDATE tv_metadata SET provider='tmdb';
		INSERT INTO tv_seasons(id,show_id,season_number) VALUES(3,1,3);
		INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(7,1,'Show/Season 03/Show.S03E01.mkv','Episode',9,'2026');
		INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(7,1,3,3,1,1,'Episode')`); err != nil {
		t.Fatal(err)
	}
	before := tvFiles(t, tc)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/seasons/3/scrape", "", true, true, 200)
	after := tvFiles(t, tc)
	if !strings.Contains(after["Show.S03E01.nfo@Season 03"], "Remote S3E1") || after["season.nfo@Season 03"] == "" {
		t.Fatalf("missing selected season output: %+v", after)
	}
	delete(after, "Show.S03E01.nfo@Season 03")
	delete(after, "season.nfo@Season 03")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("unselected season files changed")
	}
}

func TestTVShowCandidateWritesSeparateSeasonsImmediately(t *testing.T) {
	tc := twoSeasonShow(t)
	response := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/select", `{"candidateId":"99","expectedNfoCount":9}`, true, true, 200)
	var result metadata.TVSelection
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Results) != 9 || result.Title != "Remote show" {
		t.Fatalf("unexpected selection response: %s, %v", response.Body, err)
	}
	written := make(map[string]bool)
	for _, file := range result.Results {
		if file.PlanID == "" || file.State != "applied" || file.Retryable || !file.NFOWritten || !filepath.IsLocal(file.TargetPath) || written[file.TargetPath] {
			t.Fatalf("invalid per-file result: %+v", file)
		}
		written[file.TargetPath] = true
	}
	if !written["Show/Season 01/season.nfo"] || !written["Show/Season 02/season.nfo"] || !written["Show/tvshow.nfo"] {
		t.Fatalf("indistinguishable files: %v", written)
	}
	files := tvFiles(t, tc)
	if got := tvMetadata(t, tc); got.Title != "Remote show" || got.ProviderID != "99" || !strings.Contains(files["tvshow.nfo@Show"], got.Title) || !strings.Contains(files["Show.S02E03.nfo@Season 02"], "Remote S2E3") {
		t.Fatalf("candidate was not saved and written: %+v", got)
	}
	var n int
	if err := tc.db.QueryRow(`SELECT COUNT(*) FROM write_plans WHERE state='applied'`).Scan(&n); err != nil || n != 9 {
		t.Fatalf("applied plans: %d, %v", n, err)
	}
}

func TestTVSelectionRequiresDisplayedFileCount(t *testing.T) {
	tc := twoSeasonShow(t)
	before, files := tvMetadata(t, tc), tvFiles(t, tc)
	for _, request := range []struct{ path, body string }{
		{"/select", `{"candidateId":"99","expectedNfoCount":8}`},
		{"/seasons/1/scrape", `{"expectedNfoCount":3}`},
	} {
		response := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+request.path, request.body, true, true, http.StatusConflict)
		if !strings.Contains(response.Body.String(), "nfo_scope_changed") || !reflect.DeepEqual(tvMetadata(t, tc), before) || !reflect.DeepEqual(tvFiles(t, tc), files) {
			t.Fatalf("stale count allowed a change: %s", response.Body)
		}
	}
	var count int
	if err := tc.db.QueryRow(`SELECT COUNT(*) FROM write_plans`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected no plans, got %d: %v", count, err)
	}
	response := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/seasons/1/scrape", `{"expectedNfoCount":4}`, true, true, 200)
	var selection metadata.TVSelection
	if err := json.Unmarshal(response.Body.Bytes(), &selection); err != nil || len(selection.Results) != 4 {
		t.Fatalf("expected four season results: %s, %v", response.Body, err)
	}
}
