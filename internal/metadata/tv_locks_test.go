package metadata

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestTVLocksPreserveProviderFieldsAndRejectReadOnlyDirectWrite(t *testing.T) {
	batch, _, db, root := newTVBatchFixture(t, 1)
	service := batch.metadata
	year := 2024
	providerYear := 2025
	service.provider = staticTVProvider{details: TVDetails{
		Candidate: Candidate{ID: "42", Title: "Provider title", OriginalTitle: "Provider original", Year: &providerYear, Overview: "Provider plot"},
		Network:   "Provider network",
		Genres:    []string{"Provider genre"},
	}}
	locked := TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "old", Title: "Saved title", OriginalTitle: "Saved original", Year: &year, Overview: "Saved plot", Genres: []string{"Saved genre"}, Network: "Saved network", LockedFields: []string{"title", "overview"}}
	if _, err := service.SaveTV(t.Context(), locked); err != nil {
		t.Fatal(err)
	}
	selected, err := service.SelectTV(t.Context(), 1, "42", nil)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Title != "Saved title" || selected.Overview != "Saved plot" || selected.Network != "Provider network" || len(selected.LockedFields) != 2 {
		t.Fatalf("provider replacement ignored TV locks: %+v", selected)
	}
	if _, err := service.SelectTVAndWrite(t.Context(), 1, "42", nil, []TVNFOInput{{MediaItemID: 1, Kind: "show", TargetPath: root + "/Show/tvshow.nfo"}}, false, func(string) bool { return true }); err == nil {
		t.Fatal("read-only direct TV write was accepted")
	}
	var lockJSON string
	if err := db.QueryRow(`SELECT locked_fields_json FROM tv_metadata WHERE show_id=1`).Scan(&lockJSON); err != nil || lockJSON != `["title","overview"]` {
		t.Fatalf("locks not persisted: %s %v", lockJSON, err)
	}
}

func TestTVSeasonJobHonorsLockedEpisodes(t *testing.T) {
	f := newTVJobFixture(t, 1)
	f.exec(t, `INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,overview) VALUES(1,1,1,'Local episode','Local plot')`)
	f.exec(t, `UPDATE tv_metadata SET locked_fields_json='["episodes"]' WHERE show_id=1`)
	f.p.fetch = func(_ context.Context) ([]TVEpisodeDetails, error) {
		return []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Provider episode", Overview: "Provider plot"}}, nil
	}
	result := f.enqueue(t)
	if err := f.run(t, result.Job.ID, func(int, string) {}); err != nil {
		t.Fatal(err)
	}
	var title, overview string
	if err := f.db.QueryRow(`SELECT title,overview FROM tv_episode_metadata WHERE show_id=1 AND season_number=1 AND episode_number=1`).Scan(&title, &overview); err != nil {
		t.Fatal(err)
	}
	if title != "Local episode" || overview != "Local plot" {
		t.Fatalf("locked episode metadata changed: %q %q", title, overview)
	}
	data, err := os.ReadFile(f.root + "/Show/Season 01/Show.S01E01.nfo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Local episode") || strings.Contains(string(data), "Provider episode") {
		t.Fatalf("locked episode NFO used provider data: %s", data)
	}
}

func TestTVProviderReplacementHonorsEpisodeLock(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	service := batch.metadata
	providerYear := 2025
	service.provider = staticTVProvider{details: TVDetails{Candidate: Candidate{ID: "42", Title: "Provider", Year: &providerYear, Overview: "Provider plot"}}, episodes: []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Provider episode"}}}
	if _, err := service.SaveTV(t.Context(), TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "old", Title: "Saved", LockedFields: []string{"episodes"}, Episodes: []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Local episode"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectTV(t.Context(), 1, "42", nil); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM tv_episode_metadata WHERE show_id=1 AND season_number=1 AND episode_number=1`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Local episode" {
		t.Fatalf("provider replacement changed locked episode: %q", title)
	}
}

func TestTVDirectEditHonorsLockedShowFields(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	service := batch.metadata
	if _, err := service.SaveTV(t.Context(), TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "42", Title: "Saved title", Overview: "Saved plot", LockedFields: []string{"title", "overview"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.repo.SaveTVEdit(t.Context(), TVEdit{ShowID: 1, Kind: "show", Title: "Direct title", Overview: "Direct plot"}, TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "42", Title: "Direct title", Overview: "Direct plot"}); err != nil {
		t.Fatal(err)
	}
	var title, overview string
	if err := db.QueryRow(`SELECT title,overview FROM tv_metadata WHERE show_id=1`).Scan(&title, &overview); err != nil {
		t.Fatal(err)
	}
	if title != "Saved title" || overview != "Saved plot" {
		t.Fatalf("direct edit bypassed TV locks: %q %q", title, overview)
	}
}

func TestTVDirectSeasonAndEpisodeEditsHonorPersistedEpisodesLock(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	service := batch.metadata
	if _, err := service.SaveTV(t.Context(), TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "42", Title: "Saved", LockedFields: []string{"episodes"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.repo.SaveTVEdit(t.Context(), TVEdit{ShowID: 1, Kind: "episode", SeasonNumber: 1, EpisodeNumber: 1, Title: "Edited", Overview: "Edited plot"}, TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "42", Episodes: []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Edited", Overview: "Edited plot"}}}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tv_episode_metadata WHERE show_id=1 AND season_number=1 AND episode_number=1`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("episode lock bypassed by direct edit, rows=%d", count)
	}
	if err := service.repo.SaveTVEdit(t.Context(), TVEdit{ShowID: 1, Kind: "season", SeasonNumber: 1, Title: "Season edit", Overview: "Season plot"}, TVRecord{ShowID: 1, Provider: "tmdb", ProviderID: "42"}); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM tv_seasons WHERE show_id=1 AND season_number=1`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "" {
		t.Fatalf("season edit bypassed persisted episodes lock: %q", title)
	}
}

func TestTVBatchRejectsWriteBlockedSource(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	if _, err := db.Exec(`UPDATE sources SET write_blocked=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(1)); err != ErrTVBatchConflict {
		t.Fatalf("write-blocked source preview error=%v", err)
	}
}

func TestTVBatchConfirmRechecksWriteBlockedSource(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	addTVBatchEpisodeMetadata(t, db, 1)
	plan, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sources SET write_blocked=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.Confirm(t.Context(), plan.ID); err != ErrTVBatchConflict {
		t.Fatalf("blocked source confirmation error=%v", err)
	}
}
