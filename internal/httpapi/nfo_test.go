package httpapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/httpapi"
	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/settings"
)

type nfoFailure struct {
	Error struct{ Code string }
	Write struct {
		MetadataSaved, NFOWritten, AuditFailed bool
		Results                                []metadata.NFOResult
	}
}

func checkNFOFailure(t *testing.T, tc *testContext, path, body string, want int, code string) nfoFailure {
	t.Helper()
	res := tvJobHTTP(t, tc, http.MethodPost, path, body, true, true, want)
	var failure nfoFailure
	if err := json.Unmarshal(res.Body.Bytes(), &failure); err != nil || failure.Error.Code != code || !strings.Contains(res.Body.String(), `"metadataSaved"`) {
		t.Fatalf("expected %s, got %s, %v", code, res.Body, err)
	}
	return failure
}

func TestMovieNFODiskTargetAndFallback(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if _, err := tc.db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies',?);
		INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'North.2019.4K.mkv','North',1,'now')`, tc.mediaRoot); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/media/1"
	const draft = `{"title":"North","overview":"River & sea"}`
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tc.mediaRoot, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("North.2019.4K.mkv", "x")
	tvJobHTTP(t, tc, http.MethodGet, path+"/nfo", "", false, false, 401)
	read := func(name, contents string, exists bool) {
		t.Helper()
		res := tvJobHTTP(t, tc, http.MethodGet, path+"/nfo", "", true, false, 200)
		var raw struct {
			TargetPath, Content string
			Exists              bool
		}
		if err := json.Unmarshal(res.Body.Bytes(), &raw); err != nil || raw.TargetPath != name || raw.Exists != exists || raw.Content != contents {
			t.Fatalf("raw: %s %v", res.Body, err)
		}
	}
	read("North.2019.4K.nfo", "", false)
	write("movie.nfo", "<movie/>")
	read("movie.nfo", "<movie/>", true)
	res := tc.doRequest(httptest.NewRequest(http.MethodPost, path+"/write-plans", strings.NewReader(draft)), true, true)
	var p metadata.WritePlan
	if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil || res.Code != 201 || p.Original != "<movie/>" || !strings.Contains(p.Content, "River &amp; sea") || p.MetadataSaved || p.NFOWritten {
		t.Fatalf("preview: %s %v", res.Body, err)
	}
	write("North.2019.4K.nfo", "")
	read("North.2019.4K.nfo", "", true)
	failure := checkNFOFailure(t, tc, "/api/v1/write-plans/"+p.ID+"/apply", "", 409, "nfo_stale")
	if failure.Write.MetadataSaved || failure.Write.NFOWritten {
		t.Fatalf("stale target: %+v", failure)
	}
	write("North.2019.4K.nfo", strings.Repeat("x", 1<<20+1))
	tvJobHTTP(t, tc, http.MethodGet, path+"/nfo", "", true, false, 400)
	tvJobHTTP(t, tc, http.MethodPost, path+"/write-plans", draft, true, true, 400)
	var n int
	if err := tc.db.QueryRow("SELECT count(*) FROM media_metadata").Scan(&n); err != nil || n != 0 {
		t.Fatalf("unexpected save: %d %v", n, err)
	}
}

func TestTVNFOConfirmsOnlyCurrentScopeAndBytes(t *testing.T) {
	tc := twoSeasonShow(t)
	tvMetadata(t, tc)
	preview := func(edit string) metadata.WritePlan { return tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", edit, 201) }
	apply := func(p metadata.WritePlan) string { return "/api/v1/write-plans/" + p.ID + "/apply" }
	first := preview(episodeEdit)
	second := preview(strings.Replace(episodeEdit, "Three", "Later", 1))
	season := preview(seasonEdit)
	if first.Original != tvFiles(t, tc)["Show.S01E03.nfo@Season 01"] {
		t.Fatal("missing original")
	}
	req := httptest.NewRequest(http.MethodPost, apply(second), nil)
	res := tc.doRequest(req, true, true)
	var got struct {
		metadata.WritePlan
		Results []metadata.NFOResult
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != 200 || len(got.Results) != 1 || got.Results[0].TargetPath != "Show/Season 01/Show.S01E03.nfo" || got.Results[0].PlanID != second.ID {
		t.Fatalf("missing confirmed file result: %s", res.Body)
	}
	if !got.MetadataSaved || !got.NFOWritten || got.Retryable {
		t.Fatalf("unexpected success: %+v", got)
	}
	checkNFOFailure(t, tc, apply(first), "", 409, "nfo_stale")
	tvEditHTTP(t, tc, apply(season), "", 200)
	third := preview(episodeEdit)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", strings.Replace(episodeEdit, "Three", "Only in library", 1), true, true, 200)
	checkNFOFailure(t, tc, apply(third), "", 409, "nfo_stale")
	if tvMetadata(t, tc).Episodes[2].Title != "Only in library" || tvFiles(t, tc)["Show.S01E03.nfo@Season 01"] != second.Content {
		t.Fatal("stale plan overwrote the newer edit")
	}
}

func TestTVNFORejectsReplacedVideoAtSamePath(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	p := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	path := filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E03.mkv")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	files := tvFiles(t, tc)
	got := checkNFOFailure(t, tc, "/api/v1/write-plans/"+p.ID+"/apply", "", 409, "nfo_stale").Write
	if got.MetadataSaved || got.NFOWritten || len(got.Results) != 1 || got.Results[0].Retryable {
		t.Fatalf("unexpected write status: %+v", got)
	}
	if !reflect.DeepEqual(tvMetadata(t, tc), before) || !reflect.DeepEqual(tvFiles(t, tc), files) {
		t.Fatal("replaced video inherited a pending edit")
	}
}

func TestNFOAuditFailureBoundary(t *testing.T) {
	for _, action := range []string{"tv.nfo.preview", "nfo.publish", "nfo.apply"} {
		t.Run(action, func(t *testing.T) {
			tc := twoSeasonShow(t)
			before := tvMetadata(t, tc)
			if _, err := tc.db.Exec(`CREATE TRIGGER stop_audit BEFORE INSERT ON audit_entries WHEN NEW.action='` + action + `' BEGIN SELECT RAISE(ABORT,'synthetic failure'); END;`); err != nil {
				t.Fatal(err)
			}
			if action == "tv.nfo.preview" {
				res := tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/nfo-plans", showEdit, true, true, 500)
				var count int
				if err := tc.db.QueryRow("SELECT COUNT(*) FROM write_plans").Scan(&count); err != nil || count != 0 || !strings.Contains(res.Body.String(), "nfo_audit_failed") {
					t.Fatalf("preview not rolled back: %v %s", err, res.Body)
				}
				return
			}
			p := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", showEdit, 201)
			path := "/api/v1/write-plans/" + p.ID + "/apply"
			code := "nfo_audit_failed"
			published := action == "nfo.apply"
			if published {
				code = "nfo_needs_review"
			}
			got := checkNFOFailure(t, tc, path, "", 500, code).Write
			if !got.AuditFailed || got.MetadataSaved != published || got.NFOWritten != published || len(got.Results) != 1 || got.Results[0].Retryable {
				t.Fatalf("incorrect write status: %+v", got)
			}
			if published {
				if tvFiles(t, tc)["tvshow.nfo@Show"] != p.Content {
					t.Fatal("publication missing")
				}
				checkNFOFailure(t, tc, path, "", 500, code)
			} else if tvMetadata(t, tc).Title != before.Title || tvFiles(t, tc)["tvshow.nfo@Show"] != p.Original {
				t.Fatal("intent failure committed changes")
			}
		})
	}
}

func TestTVCandidateReportsIndividualFileRetries(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	tc := twoSeasonShow(t)
	dir := filepath.Join(tc.mediaRoot, "Show", "Season 01")
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	failure := checkNFOFailure(t, tc, tvShowURL+"/select", `{"candidateId":"99"}`, 409, "nfo_write_failed")
	if !failure.Write.MetadataSaved || failure.Write.NFOWritten || len(failure.Write.Results) != 9 {
		t.Fatalf("partial status: %+v", failure)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`CREATE TRIGGER no_resave BEFORE UPDATE ON tv_episode_metadata BEGIN SELECT RAISE(ABORT,'second save'); END;`); err != nil {
		t.Fatal(err)
	}
	retried := 0
	for _, item := range failure.Write.Results {
		if !strings.HasPrefix(item.TargetPath, "Show/") {
			t.Fatalf("missing source-relative path: %+v", item)
		}
		if item.NFOWritten {
			if item.Retryable {
				t.Fatal("succeeded sibling marked retryable")
			}
			continue
		}
		if !item.Retryable || item.State != "failed" {
			t.Fatalf("failed sibling: %+v", item)
		}
		got := tvEditHTTP(t, tc, "/api/v1/write-plans/"+item.PlanID+"/apply", "", 200)
		if !got.MetadataSaved || !got.NFOWritten || got.Retryable {
			t.Fatalf("retry: %+v", got)
		}
		retried++
	}
	if retried != 4 || !strings.Contains(tvFiles(t, tc)["Show.S01E02.nfo@Season 01"], "Remote S1E2") {
		t.Fatalf("unexpected retries: %d", retried)
	}
}

func TestTVCandidateDistinguishesProviderAndLocalFailures(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	path := tvShowURL + "/select"
	failure := checkNFOFailure(t, tc, path, `{"candidateId":"offline"}`, 502, "provider_unavailable")
	if failure.Write.MetadataSaved || failure.Write.NFOWritten || tvMetadata(t, tc).Title != before.Title {
		t.Fatal("provider failure modified library")
	}
	if _, err := tc.db.Exec(`CREATE TRIGGER no_match BEFORE UPDATE ON tv_metadata BEGIN SELECT RAISE(ABORT,'unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	failure = checkNFOFailure(t, tc, path, `{"candidateId":"99"}`, 400, "metadata_save_failed")
	if failure.Write.MetadataSaved || failure.Write.NFOWritten || tvMetadata(t, tc).Title != before.Title {
		t.Fatal("failed local save reported as successful")
	}
}

func TestTVSelectionRejectsIncompletePlansBeforeReplacement(t *testing.T) {
	for _, scope := range []struct{ name, path, body string }{
		{"show", "/select", `{"candidateId":"99"}`},
		{"season", "/seasons/1/scrape", ""},
		{"episode", "/seasons/1/episodes/3/scrape", ""},
	} {
		for _, cause := range []string{"missing_episode", "audit"} {
			t.Run(scope.name+"/"+cause, func(t *testing.T) {
				tc := twoSeasonShow(t)
				tvMetadata(t, tc)
				if _, err := tc.db.Exec(`UPDATE tv_episode_metadata SET title='Manual title' WHERE show_id=1 AND season_number=1 AND episode_number=3`); err != nil {
					t.Fatal(err)
				}
				wantStatus, wantCode := 500, "nfo_audit_failed"
				if cause == "missing_episode" {
					if _, err := tc.db.Exec(`UPDATE tv_episodes SET episode_start=4,episode_end=4 WHERE media_item_id=3;
						UPDATE tv_episode_metadata SET episode_number=4 WHERE show_id=1 AND season_number=1 AND episode_number=3`); err != nil {
						t.Fatal(err)
					}
					wantStatus, wantCode = 409, "tv_nfo_conflict"
					if scope.name == "episode" {
						wantStatus, wantCode = 502, "provider_unavailable"
					}
				} else if _, err := tc.db.Exec(`CREATE TRIGGER fail_preview BEFORE INSERT ON audit_entries
					WHEN NEW.action='tv.nfo.preview' AND NEW.media_item_id=3 BEGIN SELECT RAISE(ABORT,'no preview audit'); END`); err != nil {
					t.Fatal(err)
				}
				service := metadata.NewService(tc.db, nil)
				before, err := service.TVRecord(t.Context(), 1)
				if err != nil || len(before.Episodes) != 6 || before.Episodes[2].Title != "Manual title" {
					t.Fatalf("saved manual metadata: %+v %v", before, err)
				}
				files := tvFiles(t, tc)
				failure := checkNFOFailure(t, tc, tvShowURL+scope.path, scope.body, wantStatus, wantCode).Write
				if failure.MetadataSaved || failure.NFOWritten || len(failure.Results) != 0 || failure.AuditFailed != (cause == "audit") {
					t.Fatalf("unexpected write status: %+v", failure)
				}
				after, err := service.TVRecord(t.Context(), 1)
				if err != nil || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(files, tvFiles(t, tc)) {
					t.Fatalf("selection changed the library: %+v %v", after, err)
				}
				var count int
				if err := tc.db.QueryRow(`SELECT (SELECT count(*) FROM write_plans)+(SELECT count(*) FROM audit_entries WHERE action='tv.nfo.preview')`).Scan(&count); err != nil || count != 0 {
					t.Fatalf("partial plans or audits: %d %v", count, err)
				}
			})
		}
	}
}

func movieNFOFixture(t *testing.T, root string) *testContext {
	t.Helper()
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if root != "" {
		tc.mediaRoot = root
		svc := library.NewService(tc.db, []string{root})
		tc.server = httpapi.NewServer(slog.Default(), tc.db, httpapi.BuildInfo{}, tc.authService, svc, metadata.NewService(tc.db, nil), settings.NewService(tc.db, settings.Defaults{MediaRoots: []string{root}}))
	}
	if _, err := tc.db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Films',?);
        INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'North.mkv','North',1,'now')`, tc.mediaRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "North.mkv"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	return tc
}

const moviePreviewURL = "/api/v1/media/1/write-plans"
const movieDraft = `{"title":"Updated"}`

func previewMovieNFO(t *testing.T, tc *testContext) metadata.WritePlan {
	t.Helper()
	res := tc.doRequest(httptest.NewRequest(http.MethodPost, moviePreviewURL, strings.NewReader(movieDraft)), true, true)
	var plan metadata.WritePlan
	if err := json.Unmarshal(res.Body.Bytes(), &plan); err != nil || res.Code != 201 || plan.ID == "" || filepath.Dir(plan.TargetPath) != tc.mediaRoot {
		t.Fatalf("preview: %v %s", err, res.Body)
	}
	return plan
}

func TestMovieNFOSharedOwners(t *testing.T) {
	for _, c := range []struct{ target, other string }{
		{"movie.nfo", "South.mp4"},
		{"North.nfo", "North.mp4"},
	} {
		t.Run(c.target, func(t *testing.T) {
			tc := movieNFOFixture(t, "")
			path := filepath.Join(tc.mediaRoot, c.target)
			const original = "<movie><title>Original</title></movie>"
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			plan := previewMovieNFO(t, tc)
			if err := os.WriteFile(filepath.Join(tc.mediaRoot, c.other), []byte("y"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(2,1,?,'Other',1,'now')`, c.other); err != nil {
				t.Fatal(err)
			}
			raw := tvJobHTTP(t, tc, http.MethodGet, "/api/v1/media/1/nfo", "", true, false, 200)
			if !strings.Contains(raw.Body.String(), "Original") {
				t.Fatal(raw.Body)
			}
			tvJobHTTP(t, tc, http.MethodPost, moviePreviewURL, movieDraft, true, true, 409)
			checkNFOFailure(t, tc, "/api/v1/media/1/select", `{"candidateId":"42"}`, 409, "nfo_conflict")
			checkNFOFailure(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409, "nfo_stale")
			var count int
			if err := tc.db.QueryRow("SELECT count(*) FROM media_metadata").Scan(&count); err != nil || count != 0 {
				t.Fatalf("unexpected save: %d %v", count, err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != original {
				t.Fatalf("shared target changed: %s %v", data, err)
			}
			if c.target == "movie.nfo" {
				if err := os.WriteFile(filepath.Join(tc.mediaRoot, "South.nfo"), []byte("<movie/>"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if _, err := tc.db.Exec("UPDATE media_items SET missing=1 WHERE id=2"); err != nil {
				t.Fatal(err)
			}
			allowed := previewMovieNFO(t, tc)
			tvEditHTTP(t, tc, "/api/v1/write-plans/"+allowed.ID+"/apply", "", 200)
			if data, err := os.ReadFile(path); err != nil || string(data) != allowed.Content {
				t.Fatalf("unshared target: %s %v", data, err)
			}
		})
	}
}

func TestNFOStartupAliasCannotSwitchLibraries(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	alias := filepath.Join(t.TempDir(), "media")
	if err := os.Symlink(first, alias); err != nil {
		t.Fatal(err)
	}
	tc := movieNFOFixture(t, alias)
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, "North.nfo"), []byte("<movie/>"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(first, "North.mkv"), filepath.Join(second, "North.mkv")); err != nil {
		t.Fatal(err)
	}
	plan := previewMovieNFO(t, tc)
	if err := os.Symlink(second, alias+".new"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(alias+".new", alias); err != nil {
		t.Fatal(err)
	}
	tvJobHTTP(t, tc, http.MethodGet, "/api/v1/media/1/nfo", "", true, false, 400)
	tvJobHTTP(t, tc, http.MethodPost, moviePreviewURL, movieDraft, true, true, 400)
	checkNFOFailure(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409, "nfo_stale")
	for _, root := range []string{first, second} {
		if data, err := os.ReadFile(filepath.Join(root, "North.nfo")); err != nil || string(data) != "<movie/>" {
			t.Fatalf("unexpected change: %s %v", data, err)
		}
	}
}

func TestMovieNFOCaseAliasesFollowVolume(t *testing.T) {
	for _, mode := range []string{"existing", "new"} {
		t.Run(mode, func(t *testing.T) {
			tc := movieNFOFixture(t, "")
			target := filepath.Join(tc.mediaRoot, "North.nfo")
			if mode == "existing" {
				if err := os.WriteFile(target, []byte("<movie/>"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			plan := previewMovieNFO(t, tc)
			if err := os.WriteFile(filepath.Join(tc.mediaRoot, "north.mp4"), []byte("second"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(2,1,'north.mp4','Other',6,'now')`); err != nil {
				t.Fatal(err)
			}
			apply := "/api/v1/write-plans/" + plan.ID + "/apply"
			_, err := os.Stat(filepath.Join(tc.mediaRoot, "north.mkv"))
			if os.IsNotExist(err) {
				previewMovieNFO(t, tc)
				tvEditHTTP(t, tc, apply, "", 200)
				if _, err := os.Stat(filepath.Join(tc.mediaRoot, "north.nfo")); !os.IsNotExist(err) {
					t.Fatalf("wrote other sidecar: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tvJobHTTP(t, tc, http.MethodPost, moviePreviewURL, movieDraft, true, true, 409)
			checkNFOFailure(t, tc, apply, "", 409, "nfo_stale")
			data, err := os.ReadFile(target)
			if mode == "new" && !os.IsNotExist(err) || mode == "existing" && (err != nil || string(data) != "<movie/>") {
				t.Fatalf("target changed: %s %v", data, err)
			}
		})
	}
}

func TestNFOSelectionRetryAfterPublishAuditRollback(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvFiles(t, tc)
	if _, err := tc.db.Exec(`CREATE TRIGGER forbid_intent BEFORE INSERT ON audit_entries WHEN NEW.action='nfo.publish' BEGIN SELECT RAISE(ABORT,'no space'); END`); err != nil {
		t.Fatal(err)
	}
	result := checkNFOFailure(t, tc, tvShowURL+"/select", `{"candidateId":"99"}`, 500, "nfo_audit_failed").Write
	if !result.MetadataSaved || !result.AuditFailed || result.NFOWritten || len(result.Results) != 9 || !reflect.DeepEqual(before, tvFiles(t, tc)) {
		t.Fatalf("unexpected results: %+v", result)
	}
	if _, err := tc.db.Exec(`DROP TRIGGER forbid_intent;
        CREATE TRIGGER no_resave BEFORE UPDATE ON tv_metadata BEGIN SELECT RAISE(ABORT,'unexpected save'); END`); err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Results {
		if !item.Retryable || item.State != "previewed" || item.NFOWritten {
			t.Fatalf("not retryable: %+v", item)
		}
		got := tvEditHTTP(t, tc, "/api/v1/write-plans/"+item.PlanID+"/apply", "", 200)
		if !got.NFOWritten || got.Retryable || !got.MetadataSaved {
			t.Fatalf("file retry: %+v", got)
		}
	}
}

type restoringProvider struct {
	tvJobHTTPProvider
	restore func() error
}

func (p restoringProvider) TVSeason(ctx context.Context, id string, season int) ([]metadata.TVEpisodeDetails, error) {
	if err := p.restore(); err != nil {
		return nil, err
	}
	return p.tvJobHTTPProvider.TVSeason(ctx, id, season)
}

func TestTVSelectionRejectsFilesRestoredDuringFetch(t *testing.T) {
	for _, scope := range []struct{ name, path, body string }{
		{"show", "/select", `{"candidateId":"99","expectedNfoCount":3}`},
		{"season", "/seasons/1/scrape", `{"expectedNfoCount":2}`},
	} {
		t.Run(scope.name, func(t *testing.T) {
			tc := setupTVJobsHTTP(t)
			if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(2,1,'Show/Season 01/Show.S01E04.mkv','Four',1,'2026',1);
                INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(2,1,1,1,4,4,'Four');
                INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title) VALUES(1,1,4,'Manual four');`); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Show/Season 01/Show.S01E04.mkv"), []byte("X"), 0600); err != nil {
				t.Fatal(err)
			}
			meta := metadata.NewService(tc.db, restoringProvider{restore: func() error {
				_, err := tc.db.Exec("UPDATE media_items SET missing=0 WHERE id=2")
				return err
			}})
			roots := []string{tc.mediaRoot}
			tc.server = httpapi.NewServer(slog.Default(), tc.db, httpapi.BuildInfo{}, tc.authService, library.NewService(tc.db, roots), meta, settings.NewService(tc.db, settings.Defaults{MediaRoots: roots}), httpapi.RuntimePaths{})
			files := tvFiles(t, tc)
			got := checkNFOFailure(t, tc, tvShowURL+scope.path, scope.body, 409, "nfo_scope_changed").Write
			var title string
			err := tc.db.QueryRow(`SELECT title FROM tv_episode_metadata WHERE show_id=1 AND season_number=1 AND episode_number=4 AND NOT EXISTS(SELECT 1 FROM write_plans)`).Scan(&title)
			if err != nil || title != "Manual four" || got.MetadataSaved || len(got.Results) != 0 || !reflect.DeepEqual(tvFiles(t, tc), files) {
				t.Fatalf("replacement after restore: title=%q write=%+v err=%v", title, got, err)
			}
		})
	}
}

func TestNFOConflictKeepsRelativePathsAfterRelocation(t *testing.T) {
	tc := twoSeasonShow(t)
	if _, err := tc.db.Exec(`CREATE TRIGGER stop_write BEFORE INSERT ON audit_entries WHEN NEW.action='nfo.publish' AND NEW.target_path LIKE '%season.nfo' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	failure := checkNFOFailure(t, tc, tvShowURL+"/select", `{"candidateId":"99","expectedNfoCount":9}`, 500, "nfo_audit_failed")
	if _, err := tc.db.Exec("UPDATE sources SET root_path=?; UPDATE write_plans SET state='conflicted' WHERE state IN ('previewed','failed')", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, file := range failure.Write.Results {
		if !file.Retryable {
			continue
		}
		got := checkNFOFailure(t, tc, "/api/v1/write-plans/"+file.PlanID+"/apply", "", 409, "nfo_stale").Write
		if len(got.Results) != 1 || got.Results[0].TargetPath != file.TargetPath || got.Results[0].Retryable {
			t.Fatalf("retry lost the original target: %+v, %+v", file, got)
		}
		paths[got.Results[0].TargetPath] = true
	}
	if !paths["Show/Season 01/season.nfo"] || !paths["Show/Season 02/season.nfo"] {
		t.Fatal(paths)
	}
}

func TestTVSeasonScrapeAcceptsEmptyChunkedBody(t *testing.T) {
	tc := setupTVJobsHTTP(t)
	path := tvShowURL + "/seasons/1/scrape"
	req, err := http.ReadRequest(bufio.NewReader(strings.NewReader("POST " + path + " HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n")))
	if err != nil || req.ContentLength != -1 {
		t.Fatal(err)
	}
	if res := tc.doRequest(req, true, true); res.Code != 200 {
		t.Fatalf("empty body: %d %s", res.Code, res.Body)
	}
	tvJobHTTP(t, tc, http.MethodPost, path, "{", true, true, 400)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/select", "", true, true, 400)
}
