package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/metadata"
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
	got := tvEditHTTP(t, tc, apply(second), "", 200)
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
