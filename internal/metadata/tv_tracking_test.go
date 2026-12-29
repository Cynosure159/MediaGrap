package metadata

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type trackingProvider struct {
	details     TVDetails
	seasons     map[int][]TVEpisodeDetails
	tvError     error
	seasonError map[int]error
}

func (p trackingProvider) SearchMovies(context.Context, string, *int) ([]Candidate, error) {
	return nil, nil
}
func (p trackingProvider) Movie(context.Context, string) (Details, error) { return Details{}, nil }
func (p trackingProvider) SearchTV(context.Context, string, *int) ([]Candidate, error) {
	return nil, nil
}
func (p trackingProvider) TV(context.Context, string) (TVDetails, error) {
	if p.tvError != nil {
		return TVDetails{}, p.tvError
	}
	return p.details, nil
}
func (p trackingProvider) TVSeason(_ context.Context, _ string, season int) ([]TVEpisodeDetails, error) {
	if err := p.seasonError[season]; err != nil {
		return nil, err
	}
	return p.seasons[season], nil
}

func trackingFixture(t *testing.T, provider Provider) (*Service, int64) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "tracking.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`, root); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Synthetic Show','Synthetic Show')`); err != nil {
		t.Fatal(err)
	}
	for season := 0; season <= 2; season++ {
		if _, err := db.Exec(`INSERT INTO tv_seasons(id,show_id,season_number) VALUES(?,?,?)`, season+1, 1, season); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Synthetic Show')`); err != nil {
		t.Fatal(err)
	}
	items := []struct {
		id      int
		path    string
		season  int
		first   int
		last    int
		missing bool
	}{
		{1, "Synthetic Show/Season 01/S01E01-E02.mkv", 1, 1, 2, false},
		{2, "Synthetic Show/Season 01/S01E04.mkv", 1, 4, 4, false},
		{3, "Synthetic Show/Season 01/S01E06.mkv", 1, 6, 6, true},
	}
	for _, item := range items {
		missing := 0
		if item.missing {
			missing = 1
		}
		if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(?,?,?,?,?,?,?)`, item.id, 1, item.path, "Synthetic", 10, "2026-01-01", missing); err != nil {
			t.Fatal(err)
		}
		seasonID := item.season + 1
		if _, err := db.Exec(`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,?,?,?,?,?,?)`, item.id, 1, seasonID, item.season, item.first, item.last, "Synthetic"); err != nil {
			t.Fatal(err)
		}
	}
	return NewService(db, provider), 1
}

func trackingEpisode(season, episode int, airDate, title string) TVEpisodeDetails {
	return TVEpisodeDetails{SeasonNumber: season, EpisodeNumber: episode, AirDate: airDate, Title: title}
}

func findTrackingSeason(summary TVTrackingSummary, number int) (TVTrackingSeason, bool) {
	for _, season := range summary.Seasons {
		if season.SeasonNumber == number {
			return season, true
		}
	}
	return TVTrackingSeason{}, false
}

func findTrackingEpisode(season TVTrackingSeason, number int) (TVTrackingEpisode, bool) {
	for _, episode := range season.Episodes {
		if episode.EpisodeNumber == number {
			return episode, true
		}
	}
	return TVTrackingEpisode{}, false
}

func TestRefreshTVTrackingClassifiesAiredRangesSpecialsAndOfflineFiles(t *testing.T) {
	provider := trackingProvider{
		details: TVDetails{Candidate: Candidate{ID: "42", Title: "Remote Show"}, SeasonNumbers: []int{0, 1, 2}},
		seasons: map[int][]TVEpisodeDetails{
			0: {trackingEpisode(0, 1, "2026-01-01", "Special")},
			1: {
				trackingEpisode(1, 1, "2026-01-01", "One"),
				trackingEpisode(1, 2, "2026-01-08", "Two"),
				trackingEpisode(1, 3, "2026-01-15", "Missing aired"),
				trackingEpisode(1, 4, "2026-01-22", "Four"),
				trackingEpisode(1, 5, "2099-01-01", "Unaired"),
				trackingEpisode(1, 6, "", "No date"),
			},
			2: {trackingEpisode(2, 1, "2026-01-01", "Whole season missing")},
		},
		seasonError: map[int]error{},
	}
	service, showID := trackingFixture(t, provider)
	summary, err := service.RefreshTVTracking(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != TVTrackingStateReady || summary.Coverage != "known" || summary.DataAt == "" {
		t.Fatalf("unexpected tracking header: %+v", summary)
	}
	record, err := service.TVRecord(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Title != "Synthetic Show" {
		t.Fatalf("tracking refresh replaced editable show metadata: %q", record.Title)
	}
	season1, ok := findTrackingSeason(summary, 1)
	if !ok || season1.Status != TVTrackingStatusMissingAired || season1.CoveredCount != 3 || season1.OfflineCount != 1 {
		t.Fatalf("unexpected season 1: %+v", season1)
	}
	for episode, want := range map[int]string{1: TVTrackingStatusCovered, 2: TVTrackingStatusCovered, 3: TVTrackingStatusMissingAired, 4: TVTrackingStatusCovered, 5: TVTrackingStatusUnaired, 6: TVTrackingStatusOffline} {
		got, ok := findTrackingEpisode(season1, episode)
		if !ok || got.Status != want {
			t.Fatalf("episode E%02d = %+v, want %s", episode, got, want)
		}
	}
	specials, ok := findTrackingSeason(summary, 0)
	if !ok || specials.Status != TVTrackingStatusSpecial || specials.Episodes[0].Status != TVTrackingStatusSpecial || !specials.Episodes[0].Special {
		t.Fatalf("unexpected specials: %+v", specials)
	}
	missingSeason, ok := findTrackingSeason(summary, 2)
	if !ok || missingSeason.Status != TVTrackingStatusMissingSeason {
		t.Fatalf("unexpected whole-season status: %+v", missingSeason)
	}
}

func TestTVTrackingWithoutRemoteRowsIsUnknown(t *testing.T) {
	provider := trackingProvider{
		details:     TVDetails{Candidate: Candidate{ID: "42", Title: "Remote Show"}},
		seasons:     map[int][]TVEpisodeDetails{1: {}},
		seasonError: map[int]error{},
	}
	service, showID := trackingFixture(t, provider)
	summary, err := service.RefreshTVTracking(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != TVTrackingStateReady || summary.Coverage != TVTrackingStateUnknown {
		t.Fatalf("expected unknown coverage, got %+v", summary)
	}
	season, ok := findTrackingSeason(summary, 1)
	if !ok || season.Status != TVTrackingStatusUnknown {
		t.Fatalf("expected unknown indexed season, got %+v", summary)
	}
}

func TestTVTrackingProviderFailureKeepsUnknownCoverage(t *testing.T) {
	provider := trackingProvider{tvError: errors.New("synthetic provider unavailable"), seasonError: map[int]error{}}
	service, showID := trackingFixture(t, provider)
	if _, err := service.RefreshTVTracking(t.Context(), showID); err == nil {
		t.Fatal("expected provider error")
	}
	summary, err := service.TVTracking(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != TVTrackingStateUnavailable || summary.Coverage != TVTrackingStateUnknown || summary.Error == "" {
		t.Fatalf("unexpected unavailable summary: %+v", summary)
	}
}

var _ TVProvider = trackingProvider{}

type flakyTrackingProvider struct {
	trackingProvider
	tvErr error
}

func (p *flakyTrackingProvider) TV(context.Context, string) (TVDetails, error) {
	if p.tvErr != nil {
		return TVDetails{}, p.tvErr
	}
	return p.details, nil
}

func TestTVTrackingProviderFailurePreservesLastSnapshot(t *testing.T) {
	provider := &flakyTrackingProvider{trackingProvider: trackingProvider{
		details:     TVDetails{Candidate: Candidate{ID: "42", Title: "Remote Show"}, SeasonNumbers: []int{1}},
		seasons:     map[int][]TVEpisodeDetails{1: {trackingEpisode(1, 1, "2026-01-01", "One")}},
		seasonError: map[int]error{},
	}}
	service, showID := trackingFixture(t, provider)
	previous, err := service.RefreshTVTracking(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	provider.tvErr = errors.New("synthetic provider unavailable")
	if _, err := service.RefreshTVTracking(t.Context(), showID); err == nil {
		t.Fatal("expected provider error")
	}
	current, err := service.TVTracking(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != TVTrackingStateUnavailable || current.Error == "" || current.DataAt != previous.DataAt || current.Coverage != "known" {
		t.Fatalf("last tracking snapshot was not preserved: previous=%+v current=%+v", previous, current)
	}
}
