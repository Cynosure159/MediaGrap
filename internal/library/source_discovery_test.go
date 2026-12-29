package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func discoveryFixture(t *testing.T, sourceType string, rules []SourceExclusionRule) (*Service, Source, string) {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{root})
	source, err := service.CreateSourceWithOptions(t.Context(), "家庭库", root, SourceDiscoveryPolicy{SourceType: sourceType, ExclusionRules: rules})
	if err != nil {
		t.Fatal(err)
	}
	return service, source, root
}

func writeDiscoveryFixture(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, relative := range paths {
		path := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("synthetic media"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTVSourceKeepsNumericEpisodesAsExplicitCandidatesAndAssignmentsSurviveRescan(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", nil)
	writeDiscoveryFixture(t, root, "Example Show/Season 01/01.mkv", "Example Show/Season 01/02.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 2 {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	ids := []int64{candidates[0].MediaItemID, candidates[1].MediaItemID}
	for _, candidate := range candidates {
		if candidate.State != "pending" || candidate.ShowTitle != "Example Show" || candidate.SeasonNumber != 1 || candidate.EpisodeStart < 1 {
			t.Fatalf("unexpected candidate %+v", candidate)
		}
	}
	shows, err := service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 0 {
		t.Fatalf("unconfirmed candidates entered TV catalog: %+v %v", shows, err)
	}
	if err := service.ConfirmTVDiscovery(t.Context(), source.ID, ids, TVDiscoveryAssignment{ShowPath: "Example Show", ShowTitle: "Example Show", SeasonNumber: 1}); err != nil {
		t.Fatal(err)
	}
	shows, err = service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 || shows[0].EpisodeCount != 2 {
		t.Fatalf("confirmed season: %+v %v", shows, err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	var persisted []int64
	rows, err := service.db.Query(`SELECT id FROM media_items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		persisted = append(persisted, id)
	}
	_ = rows.Close()
	if len(persisted) != 2 || persisted[0] != ids[0] || persisted[1] != ids[1] {
		t.Fatalf("media identity changed after rescan: got %v want %v", persisted, ids)
	}
	if err := service.ConfirmTVDiscovery(t.Context(), source.ID, ids, TVDiscoveryAssignment{ShowPath: "Renamed Show", ShowTitle: "Renamed Show", SeasonNumber: 1}); err != nil {
		t.Fatal(err)
	}
	shows, err = service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 || shows[0].TitleHint != "Renamed Show" {
		t.Fatalf("reassigned season: %+v %v", shows, err)
	}
	if err := service.RevokeTVDiscovery(t.Context(), source.ID, ids); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	shows, err = service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 0 {
		t.Fatalf("revoked season returned after rescan: %+v %v", shows, err)
	}
	candidates, err = service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 2 || candidates[0].State != "revoked" || candidates[1].State != "revoked" {
		t.Fatalf("revoked candidates changed after rescan: %+v %v", candidates, err)
	}
}

func TestDiscoveryReassignmentUpdatesExistingShowHints(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", nil)
	writeDiscoveryFixture(t, root, "Example Show/Season 01/01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	mediaID := candidates[0].MediaItemID
	if err := service.ConfirmTVDiscovery(t.Context(), source.ID, []int64{mediaID}, TVDiscoveryAssignment{ShowPath: "Example Show", ShowTitle: "Example Show", SeasonNumber: 1}); err != nil {
		t.Fatal(err)
	}
	var showID int64
	if err := service.db.QueryRow(`SELECT id FROM tv_shows WHERE source_id=? AND relative_path=?`, source.ID, "Example Show").Scan(&showID); err != nil {
		t.Fatal(err)
	}
	year := 2025
	if err := service.ConfirmTVDiscovery(t.Context(), source.ID, []int64{mediaID}, TVDiscoveryAssignment{ShowPath: "Example Show", ShowTitle: "Renamed Show", ShowYear: &year, SeasonNumber: 1}); err != nil {
		t.Fatal(err)
	}
	shows, err := service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 || shows[0].ID != showID || shows[0].TitleHint != "Renamed Show" || shows[0].YearHint == nil || *shows[0].YearHint != year {
		t.Fatalf("reassigned show hints: %+v %v", shows, err)
	}
}

func TestRootLevelDiscoveryAssignmentKeepsDotShowPath(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", nil)
	writeDiscoveryFixture(t, root, "Root Show.S01E01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 1 || candidates[0].ShowPath != "." {
		t.Fatalf("root-level candidates=%+v err=%v", candidates, err)
	}
	mediaID := candidates[0].MediaItemID
	if err := service.ConfirmTVDiscovery(t.Context(), source.ID, []int64{mediaID}, TVDiscoveryAssignment{ShowPath: ".", ShowTitle: "Confirmed Root Show", SeasonNumber: 1}); err != nil {
		t.Fatal(err)
	}
	var showID int64
	var showPath, title string
	if err := service.db.QueryRow(`SELECT id,relative_path,title_hint FROM tv_shows WHERE source_id=?`, source.ID).Scan(&showID, &showPath, &title); err != nil {
		t.Fatal(err)
	}
	if showPath != "." || title != "Confirmed Root Show" {
		t.Fatalf("root-level assignment changed show identity: id=%d path=%q title=%q", showID, showPath, title)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	var rescannedID int64
	if err := service.db.QueryRow(`SELECT id FROM media_items WHERE relative_path=?`, "Root Show.S01E01.mkv").Scan(&rescannedID); err != nil {
		t.Fatal(err)
	}
	if rescannedID != mediaID {
		t.Fatalf("root-level media identity changed after rescan: got %d want %d", rescannedID, mediaID)
	}
	if err := service.db.QueryRow(`SELECT id,relative_path,title_hint FROM tv_shows WHERE source_id=?`, source.ID).Scan(&rescannedID, &showPath, &title); err != nil {
		t.Fatal(err)
	}
	if rescannedID != showID || showPath != "." || title != "Confirmed Root Show" {
		t.Fatalf("root-level show changed after rescan: id=%d path=%q title=%q", rescannedID, showPath, title)
	}
}

func TestTVSourceClassifiesExplicitEpisodeHintsWithoutPendingReview(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", nil)
	writeDiscoveryFixture(t, root, "Example Show/Season 01/Example.Show.S01E01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 1 || candidates[0].State != "confirmed" {
		t.Fatalf("explicit episode should be classified immediately: %+v %v", candidates, err)
	}
	shows, err := service.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 || shows[0].EpisodeCount != 1 {
		t.Fatalf("explicit episode missing from TV catalog: %+v %v", shows, err)
	}
}

func TestChangingRecognitionTypeReclassifiesDiscoveryWithoutChangingMediaID(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", nil)
	writeDiscoveryFixture(t, root, "Example Show/Season 01/01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("initial discovery: %+v %v", candidates, err)
	}
	mediaID := candidates[0].MediaItemID
	if _, err := service.UpdateSourceDiscovery(t.Context(), source.ID, SourceDiscoveryPolicy{SourceType: "mixed"}); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	if candidates, err = service.ListTVDiscovery(t.Context(), source.ID); err != nil || len(candidates) != 0 {
		t.Fatalf("mixed source retained numeric discovery: %+v %v", candidates, err)
	}
	if _, err := service.UpdateSourceDiscovery(t.Context(), source.ID, SourceDiscoveryPolicy{SourceType: "tv"}); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	candidates, err = service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 1 || candidates[0].MediaItemID != mediaID || candidates[0].State != "pending" {
		t.Fatalf("TV source did not restore candidate identity: %+v %v", candidates, err)
	}
}

func TestMixedToTVRootEpisodeRescanKeepsShowAndSelectionIdentity(t *testing.T) {
	service, source, root := discoveryFixture(t, "mixed", nil)
	writeDiscoveryFixture(t, root, "Root Show.S01E01.Title.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var mediaID, showID, episodeShowID int64
	var showPath, selectedTitle, candidateState string
	if err := service.db.QueryRow(`SELECT id FROM media_items WHERE relative_path=?`, "Root Show.S01E01.Title.mkv").Scan(&mediaID); err != nil {
		t.Fatal(err)
	}
	if err := service.db.QueryRow(`SELECT id,relative_path FROM tv_shows WHERE source_id=?`, source.ID).Scan(&showID, &showPath); err != nil {
		t.Fatal(err)
	}
	if showPath != "." {
		t.Fatalf("root episode show path=%q, want .", showPath)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_metadata(show_id,provider,title) VALUES(?,?,?)`, showID, "tmdb", "Selected root show"); err != nil {
		t.Fatal(err)
	}
	if err := service.db.QueryRow(`SELECT state FROM tv_discovery_candidates WHERE media_item_id=?`, mediaID).Scan(&candidateState); err != nil {
		t.Fatal(err)
	}
	if candidateState != "confirmed" {
		t.Fatalf("initial candidate state=%q, want confirmed", candidateState)
	}
	if _, err := service.UpdateSourceDiscovery(t.Context(), source.ID, SourceDiscoveryPolicy{SourceType: "tv"}); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	if err := service.db.QueryRow(`SELECT id,relative_path FROM tv_shows WHERE source_id=?`, source.ID).Scan(&episodeShowID, &showPath); err != nil {
		t.Fatal(err)
	}
	if episodeShowID != showID || showPath != "." {
		t.Fatalf("root episode identity changed: id=%d path=%q, want id=%d path=.", episodeShowID, showPath, showID)
	}
	if err := service.db.QueryRow(`SELECT title FROM tv_metadata WHERE show_id=?`, showID).Scan(&selectedTitle); err != nil {
		t.Fatal(err)
	}
	if selectedTitle != "Selected root show" {
		t.Fatalf("selected metadata changed to %q", selectedTitle)
	}
	if err := service.db.QueryRow(`SELECT state FROM tv_discovery_candidates WHERE media_item_id=?`, mediaID).Scan(&candidateState); err != nil {
		t.Fatal(err)
	}
	if candidateState != "confirmed" {
		t.Fatalf("candidate state changed to %q", candidateState)
	}
	if err := service.db.QueryRow(`SELECT show_id FROM tv_episodes WHERE media_item_id=?`, mediaID).Scan(&episodeShowID); err != nil {
		t.Fatal(err)
	}
	if episodeShowID != showID {
		t.Fatalf("episode show identity changed to %d, want %d", episodeShowID, showID)
	}
}

func TestMixedSourceDoesNotClassifyNumericEpisodeNamesAsTV(t *testing.T) {
	service, source, root := discoveryFixture(t, "mixed", nil)
	writeDiscoveryFixture(t, root, "Numeric Collection/Season 01/01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var episodes int
	if err := service.db.QueryRow(`SELECT count(*) FROM tv_episodes`).Scan(&episodes); err != nil || episodes != 0 {
		t.Fatalf("numeric mixed title classified as TV: %d %v", episodes, err)
	}
	page, err := service.ListMedia(t.Context(), "", 1, 50)
	if err != nil || page.Total != 1 {
		t.Fatalf("numeric mixed title missing from movies: %+v %v", page, err)
	}
}

func TestSourceExclusionsAndSameDirectoryMultipleShowsRemainReviewable(t *testing.T) {
	service, source, root := discoveryFixture(t, "tv", []SourceExclusionRule{{MatchKind: "path", Pattern: "Ignore/**"}})
	writeDiscoveryFixture(t, root, "Ignore/Season 01/01.mkv", "Flat/A.S01E01.mkv", "Flat/B.S01E01.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var ignored int
	if err := service.db.QueryRow(`SELECT count(*) FROM media_items WHERE relative_path LIKE 'Ignore/%'`).Scan(&ignored); err != nil || ignored != 0 {
		t.Fatalf("excluded media indexed: %d %v", ignored, err)
	}
	candidates, err := service.ListTVDiscovery(t.Context(), source.ID)
	if err != nil || len(candidates) != 2 {
		t.Fatalf("same-directory candidates=%+v err=%v", candidates, err)
	}
	seenTitles := map[string]bool{}
	for _, candidate := range candidates {
		seenTitles[candidate.ShowTitle] = true
		if !candidate.Ambiguous {
			t.Fatalf("same-directory candidate was not marked ambiguous: %+v", candidate)
		}
	}
	if !seenTitles["A"] || !seenTitles["B"] {
		t.Fatalf("filename show identities collapsed: %+v", seenTitles)
	}
}

func TestPathExclusionGlobUsesDirectoryBoundaries(t *testing.T) {
	service, source, root := discoveryFixture(t, "movie", []SourceExclusionRule{{MatchKind: "path", Pattern: "Foo/*"}})
	writeDiscoveryFixture(t, root, "Foo/inside.mkv", "Foo2/kept.mkv")
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var foo, foo2 int
	if err := service.db.QueryRow(`SELECT count(*) FROM media_items WHERE relative_path LIKE 'Foo/%'`).Scan(&foo); err != nil {
		t.Fatal(err)
	}
	if err := service.db.QueryRow(`SELECT count(*) FROM media_items WHERE relative_path LIKE 'Foo2/%'`).Scan(&foo2); err != nil {
		t.Fatal(err)
	}
	if foo != 0 || foo2 != 1 {
		t.Fatalf("path glob crossed directory boundary: Foo=%d Foo2=%d", foo, foo2)
	}
}
