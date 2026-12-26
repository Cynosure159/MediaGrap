package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

const tvShowURL = "/api/v1/tv/shows/1"
const showEdit = `{"kind":"show","title":"雾中小镇","overview":"New & saved"}`
const seasonEdit = `{"kind":"season","seasonNumber":1,"title":"First winter","overview":"Cold"}`
const episodeEdit = `{"kind":"episode","seasonNumber":1,"episodeId":3,"title":"Three","overview":"Rock & roll"}`

func twoSeasonShow(t *testing.T) *testContext {
	t.Helper()
	tc := setupTVJobsHTTP(t)
	if _, err := tc.db.Exec(`
		DELETE FROM tv_metadata;
		UPDATE tv_episodes SET episode_end=1;
		INSERT INTO tv_seasons(id,show_id,season_number) VALUES(2,1,2);
	`); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(tc.mediaRoot, "Show", name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0640); err != nil {
			t.Fatal(err)
		}
	}
	write("tvshow.nfo", `<tvshow><title>雾中</title><originaltitle>Fog</originaltitle><year>2024</year><plot>Old</plot><genre>Drama</genre><uniqueid type="tmdb">42</uniqueid></tvshow>`)
	for season := 1; season <= 2; season++ {
		write(fmt.Sprintf("Season %02d/season.nfo", season), fmt.Sprintf(`<season><season>%d</season><title>Volume %d</title><plot>Season plot</plot></season>`, season, season))
		for episode := 1; episode <= 3; episode++ {
			id := (season-1)*3 + episode
			base := fmt.Sprintf("Season %02d/Show.S%02dE%02d", season, season, episode)
			if id != 1 {
				write(base+".mkv", "synthetic")
				if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,1,?,'Episode',9,'2026')`, id, "Show/"+base+".mkv"); err != nil {
					t.Fatal(err)
				}
				if _, err := tc.db.Exec(`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,1,?,?,?,?,'Episode')`, id, season, season, episode, episode); err != nil {
					t.Fatal(err)
				}
			}
			write(base+".nfo", fmt.Sprintf(`<episodedetails><season>%d</season><episode>%d</episode><title>Episode %d</title><plot>Before</plot><aired>2024-01-01</aired><runtime>45</runtime></episodedetails>`, season, episode, id))
		}
	}
	return tc
}

func tvFiles(t *testing.T, tc *testContext) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(tc.mediaRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[filepath.Base(path)+"@"+filepath.Base(filepath.Dir(path))] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func tvMetadata(t *testing.T, tc *testContext) metadata.TVRecord {
	t.Helper()
	res := tvJobHTTP(t, tc, http.MethodGet, tvShowURL, "", true, false, 200)
	var detail struct{ Metadata metadata.TVRecord }
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	return detail.Metadata
}

func TestTVSaveOnlyReopensOneScopeAndKeepsFiles(t *testing.T) {
	tc := twoSeasonShow(t)
	files := tvFiles(t, tc)
	want := tvMetadata(t, tc)
	if want.Title != "雾中" || len(want.Episodes) != 6 || len(want.Seasons) != 2 || want.Seasons[1].Title != "Volume 2" {
		t.Fatalf("incomplete local metadata: %+v", want)
	}
	for _, edit := range []string{showEdit, seasonEdit, episodeEdit} {
		tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", edit, true, true, 200)
		switch edit {
		case showEdit:
			want.Title, want.Overview = "雾中小镇", "New & saved"
		case seasonEdit:
			want.Seasons[0].Title, want.Seasons[0].Overview = "First winter", "Cold"
		case episodeEdit:
			want.Episodes[2].Title, want.Episodes[2].Overview = "Three", "Rock & roll"
		}
		got := tvMetadata(t, tc)
		want.UpdatedAt = got.UpdatedAt
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("after %s reopened %+v, want %+v", edit, got, want)
		}
		if !reflect.DeepEqual(tvFiles(t, tc), files) {
			t.Fatalf("save changed media files for %s", edit)
		}
	}
	var count int
	if err := tc.db.QueryRow("SELECT COUNT(*) FROM write_plans").Scan(&count); err != nil || count != 0 {
		t.Fatalf("save created %d plans: %v", count, err)
	}
}

func TestTVSaveEditHonorsPersistedEpisodesLock(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", `{"title":"雾中","overview":"Old","provider":"tmdb","providerId":"42","lockedFields":["episodes"]}`, true, true, 200)
	for _, edit := range []string{seasonEdit, episodeEdit} {
		tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", edit, true, true, 200)
	}
	after := tvMetadata(t, tc)
	if !reflect.DeepEqual(after.Seasons, before.Seasons) || !reflect.DeepEqual(after.Episodes, before.Episodes) {
		t.Fatalf("persisted episodes lock bypassed by scoped edit: before=%+v after=%+v", before, after)
	}
}

func tvEditHTTP(t *testing.T, tc *testContext, path, body string, want int) metadata.WritePlan {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	res := tc.doRequest(req, true, true)
	if res.Code != want {
		t.Fatalf("%s status %d, want %d: %s", path, res.Code, want, res.Body)
	}
	if want >= 400 {
		return metadata.WritePlan{}
	}
	var result struct {
		metadata.WritePlan
		Items []metadata.WritePlan
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if want == 201 {
		if len(result.Items) != 1 {
			t.Fatalf("expected one plan, got %s", res.Body)
		}
		return result.Items[0]
	}
	return result.WritePlan
}

func TestTVPreviewIsReadOnlyAndConfirmationAppliesOnlyThatScope(t *testing.T) {
	for _, test := range []struct{ edit, name, plot string }{
		{showEdit, "tvshow.nfo@Show", "New &amp; saved"},
		{seasonEdit, "season.nfo@Season 01", "Cold"},
		{episodeEdit, "Show.S01E03.nfo@Season 01", "Rock &amp; roll"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tc := twoSeasonShow(t)
			before := tvMetadata(t, tc)
			files := tvFiles(t, tc)
			plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", test.edit, 201)
			if !plan.WillReplace || plan.TVEdit == nil || plan.State != "previewed" || !strings.Contains(plan.Content, "<plot>"+test.plot+"</plot>") {
				t.Fatalf("preview: %+v", plan)
			}
			if !reflect.DeepEqual(tvMetadata(t, tc), before) || !reflect.DeepEqual(tvFiles(t, tc), files) {
				t.Fatal("preview changed metadata or media")
			}
			apply := "/api/v1/write-plans/" + plan.ID + "/apply"
			got := tvEditHTTP(t, tc, apply, "", 200)
			if got.State != "applied" || got.Content != plan.Content {
				t.Fatalf("applied: %+v", got)
			}
			files[test.name] = plan.Content
			if !reflect.DeepEqual(tvFiles(t, tc), files) {
				t.Fatal("file changes do not match the reviewed plan")
			}
			switch test.edit {
			case showEdit:
				before.Title, before.Overview = "雾中小镇", "New & saved"
			case seasonEdit:
				before.Seasons[0].Title, before.Seasons[0].Overview = "First winter", "Cold"
			case episodeEdit:
				before.Episodes[2].Title, before.Episodes[2].Overview = "Three", "Rock & roll"
				if !strings.Contains(plan.Content, "<runtime>45</runtime>") {
					t.Fatal("episode runtime lost")
				}
			}
			after := tvMetadata(t, tc)
			before.UpdatedAt = after.UpdatedAt
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("unexpected saved scope: %+v", after)
			}
			tvEditHTTP(t, tc, apply, "", 409)
		})
	}
}

func TestTVEditRejectsWrongScopesAndUnavailableTargets(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	for _, path := range []string{tvShowURL + "/metadata", tvShowURL + "/nfo-plans"} {
		tvJobHTTP(t, tc, http.MethodPost, path, showEdit, false, false, 401)
		tvJobHTTP(t, tc, http.MethodPost, path, showEdit, true, false, 403)
		for _, invalid := range []string{"{}", `{"kind":"season","title":"bad","overview":""}`, `{"kind":"show","seasonNumber":1,"title":"bad","overview":""}`, `{"kind":"episode","seasonNumber":1,"title":"bad","overview":""}`, `{"kind":"show","title":"  ","overview":""}`} {
			tvJobHTTP(t, tc, http.MethodPost, path, invalid, true, true, 400)
		}
		tvJobHTTP(t, tc, http.MethodPost, path, strings.Replace(episodeEdit, "Number\":1", "Number\":2", 1), true, true, 409)
	}
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	if _, err := tc.db.Exec("UPDATE media_items SET missing=1 WHERE id=3"); err != nil {
		t.Fatal(err)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", episodeEdit, true, true, 409)
	if !reflect.DeepEqual(tvMetadata(t, tc), before) {
		t.Fatal("invalid target changed metadata")
	}
}

func TestTVEditOnReadOnlySourceAllowsOnlyLibrarySave(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses source mode checks")
	}
	tc := twoSeasonShow(t)
	files := tvFiles(t, tc)
	tvMetadata(t, tc)
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	if err := os.Chmod(tc.mediaRoot, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(tc.mediaRoot, 0700)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", seasonEdit, true, true, 200)
	tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 409)
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/seasons/1/scrape", "", true, true, 400)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/seasons/1/episodes/1/scrape", "", true, true, 400)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/select", `{"candidateId":"42"}`, true, true, 400)
	got := tvMetadata(t, tc)
	if got.Seasons[0].Title != "First winter" || len(got.Episodes) != 6 || got.Episodes[2].Title != "Episode 3" || !reflect.DeepEqual(tvFiles(t, tc), files) {
		t.Fatalf("read-only changes: %+v", got)
	}
}

func TestTVBrokenSeasonSidecarDoesNotHideSavedShow(t *testing.T) {
	tc := twoSeasonShow(t)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", showEdit, true, true, 200)
	path := filepath.Join(tc.mediaRoot, "Show", "Season 02", "season.nfo")
	if err := os.WriteFile(path, []byte(`<season><title>unfinished`), 0600); err != nil {
		t.Fatal(err)
	}
	files := tvFiles(t, tc)
	res := tvJobHTTP(t, tc, http.MethodGet, tvShowURL, "", true, false, 200)
	var detail struct {
		Metadata    metadata.TVRecord
		NFOWarnings []struct {
			Kind         string
			SeasonNumber int
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if got := detail.Metadata; got.Title != "雾中小镇" || got.OriginalTitle != "Fog" || len(got.Seasons) != 1 || got.Seasons[0].SeasonNumber != 1 || len(got.Episodes) != 6 {
		t.Fatalf("unrelated metadata unavailable: %+v", got)
	}
	if warnings := detail.NFOWarnings; len(warnings) != 1 || warnings[0].Kind != "season" || warnings[0].SeasonNumber != 2 {
		t.Fatalf("wrong NFO warnings: %+v", warnings)
	}
	tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", strings.Replace(seasonEdit, `"seasonNumber":1`, `"seasonNumber":2`, 1), 400)
	tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	if !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatal("broken sidecar or unrelated files changed")
	}
}

func TestTVEditedEpisodePreservesKodiIDAfterReopen(t *testing.T) {
	tc := twoSeasonShow(t)
	path := filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E03.nfo")
	data := `<episodedetails><season>1</season><episode>3</episode><title>Third</title><uniqueid type="tmdb" default="true">56789</uniqueid></episodedetails>`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	tvMetadata(t, tc)
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", episodeEdit, true, true, 200)
	if got := tvMetadata(t, tc).Episodes[2]; got.Title != "Three" {
		t.Fatalf("edited episode: %+v", got)
	}
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	if !strings.Contains(plan.Content, `<uniqueid type="tmdb" default="true">56789</uniqueid>`) {
		t.Fatalf("episode TMDb ID missing: %s", plan.Content)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
	if content, err := os.ReadFile(path); err != nil || string(content) != plan.Content {
		t.Fatalf("episode file differs from preview: %q, %v", content, err)
	}
}

func TestTVEditRejectsSharedEpisodeMetadataAtEveryStep(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	second := "Show/Season 01/Show.S01E03.4K.mkv"
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, second), []byte("second version"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(7,1,?,'4K',14,'2026')`, second); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(7,1,1,1,3,3,'4K')`); err != nil {
		t.Fatal(err)
	}
	files := tvFiles(t, tc)
	for _, path := range []string{tvShowURL + "/metadata", tvShowURL + "/nfo-plans", "/api/v1/write-plans/" + plan.ID + "/apply", tvShowURL + "/seasons/1/scrape", tvShowURL + "/seasons/1/episodes/3/scrape"} {
		res := tvJobHTTP(t, tc, http.MethodPost, path, episodeEdit, true, true, 409)
		if !strings.Contains(res.Body.String(), "multiple media files") {
			t.Fatalf("wrong conflict: %s", res.Body)
		}
	}
	if !reflect.DeepEqual(tvMetadata(t, tc), before) || !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatal("ambiguous episode changed a library row or file")
	}
}

func TestTVEditPreservesOtherKodiFieldsAndEpisodeBlocks(t *testing.T) {
	const extra = `<!--keep--><director>Lin</director><actor><title>Other</title><plot>Nested</plot></actor><uniqueid type="imdb">tt345</uniqueid>`
	const next = "\n" + `<episodedetails><season>1</season><episode>4</episode><title>Other</title><plot>Old</plot></episodedetails>`
	for _, tc := range []struct{ edit, name, entry, title, plot string }{
		{showEdit, "tvshow.nfo", `<tvshow><title>Old</title>` + extra + `<plot>Old</plot></tvshow>`, "雾中小镇", "New &amp; saved"},
		{seasonEdit, "Season 01/season.nfo", `<season><season>1</season><title>Old</title>` + extra + `<plot>Old</plot></season>`, "First winter", "Cold"},
		{episodeEdit, "Season 01/Show.S01E03.nfo", `<episodedetails><season>1</season><episode>3</episode><title>Old</title>` + extra + `<plot>Old</plot></episodedetails>` + next, "Three", "Rock &amp; roll"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := twoSeasonShow(t)
			if _, err := app.db.Exec("UPDATE tv_episodes SET episode_end=4 WHERE media_item_id=3"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(app.mediaRoot, "Show", tc.name)
			if err := os.WriteFile(path, []byte(tc.entry), 0600); err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(tc.entry, "<title>Old</title>", "<title>"+tc.title+"</title>", 1)
			want = strings.Replace(want, "<plot>Old</plot>", "<plot>"+tc.plot+"</plot>", 1)
			plan := tvEditHTTP(t, app, tvShowURL+"/nfo-plans", tc.edit, 201)
			if plan.Content != want {
				t.Fatalf("unexpected changes in preview:\n%s\nwant:\n%s", plan.Content, want)
			}
			tvEditHTTP(t, app, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("applied %s: %v", got, err)
			}
		})
	}
}

func TestTVEditBeforeShowImportAndNewNFO(t *testing.T) {
	tc := twoSeasonShow(t)
	dir := filepath.Join(tc.mediaRoot, "Show")
	for _, name := range []string{"tvshow.nfo", "Season 01/Show.S01E03.nfo"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	files := tvFiles(t, tc)
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	var count int
	if err := tc.db.QueryRow(`SELECT (SELECT COUNT(*) FROM tv_metadata) + (SELECT COUNT(*) FROM tv_episode_metadata) + (SELECT COUNT(*) FROM tv_seasons WHERE title<>'')`).Scan(&count); err != nil || count != 0 || !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatalf("preview imported library data or changed files: count=%d err=%v", count, err)
	}
	if plan.WillReplace || !strings.Contains(plan.Content, "<episode>3</episode>") || !strings.Contains(plan.Content, "<plot>Rock &amp; roll</plot>") {
		t.Fatalf("invalid new episode NFO: %+v", plan)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
	files["Show.S01E03.nfo@Season 01"] = plan.Content
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", seasonEdit, true, true, 200)
	got := tvMetadata(t, tc)
	if got.Title != "" || got.Seasons[0].Title != "First winter" || got.Episodes[0].Title != "Three" || !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatalf("season or episode lost before show save: %+v", got)
	}
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", showEdit, true, true, 200)
	if got := tvMetadata(t, tc); got.Title != "雾中小镇" || got.Seasons[0].Title != "First winter" || got.Episodes[0].Title != "Three" || !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatalf("saved fields lost: %+v", got)
	}
}

func TestTVEditRechecksLeafConflictBeforeSaving(t *testing.T) {
	tc := twoSeasonShow(t)
	before := tvMetadata(t, tc)
	plan := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 201)
	other := filepath.Join(tc.mediaRoot, "Show", "Season 02", "Show.S02E01.nfo")
	if err := os.Remove(plan.TargetPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, plan.TargetPath); err != nil {
		t.Fatal(err)
	}
	files := tvFiles(t, tc)
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 409)
	tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, 400)
	if !reflect.DeepEqual(tvMetadata(t, tc), before) || !reflect.DeepEqual(files, tvFiles(t, tc)) {
		t.Fatal("conflicting target changed library metadata or files")
	}
}
