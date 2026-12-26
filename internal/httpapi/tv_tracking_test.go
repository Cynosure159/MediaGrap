package httpapi_test

import (
	"context"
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

type trackingHTTPProvider struct{}

func (trackingHTTPProvider) SearchMovies(context.Context, string, *int) ([]metadata.Candidate, error) {
	return nil, nil
}
func (trackingHTTPProvider) Movie(context.Context, string) (metadata.Details, error) {
	return metadata.Details{}, nil
}
func (trackingHTTPProvider) SearchTV(context.Context, string, *int) ([]metadata.Candidate, error) {
	return nil, nil
}
func (trackingHTTPProvider) TV(context.Context, string) (metadata.TVDetails, error) {
	return metadata.TVDetails{Candidate: metadata.Candidate{ID: "42", Title: "Remote Show"}, SeasonNumbers: []int{1}}, nil
}
func (trackingHTTPProvider) TVSeason(_ context.Context, _ string, season int) ([]metadata.TVEpisodeDetails, error) {
	return []metadata.TVEpisodeDetails{
		{SeasonNumber: season, EpisodeNumber: 1, Title: "One", AirDate: "2026-01-01"},
		{SeasonNumber: season, EpisodeNumber: 2, Title: "Two", AirDate: "2026-01-02"},
		{SeasonNumber: season, EpisodeNumber: 3, Title: "Three", AirDate: "2099-01-01"},
	}, nil
}

func setupTVTrackingHTTP(t *testing.T) *testContext {
	t.Helper()
	tc := setupTestContext(t)
	lib := library.NewService(tc.db, []string{tc.mediaRoot})
	meta := metadata.NewService(tc.db, trackingHTTPProvider{})
	tc.server = httpapi.NewServer(tLogger(), tc.db, httpapi.BuildInfo{}, tc.authService, lib, meta, settings.NewService(tc.db, settings.Defaults{MediaRoots: []string{tc.mediaRoot}}))
	if err := os.MkdirAll(filepath.Join(tc.mediaRoot, "Show", "Season 01"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E01-E02.mkv"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	queries := []string{
		`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`,
		`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`,
		`INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`,
		`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Show/Season 01/Show.S01E01-E02.mkv','Synthetic',9,'2026')`,
		`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(1,1,1,1,1,2,'Synthetic')`,
		`INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Synthetic')`,
	}
	for _, query := range queries {
		args := []any{}
		if strings.Contains(query, "root_path") {
			args = append(args, tc.mediaRoot)
		}
		if _, err := tc.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	tc.createAdminSession(t)
	return tc
}

func tLogger() *slog.Logger { return slog.Default() }

func TestTVTrackingEndpointRequiresCSRFForExplicitRefresh(t *testing.T) {
	tc := setupTVTrackingHTTP(t)
	get := httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows/1/tracking", nil)
	if rec := tc.doRequest(get, false, false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated read got %d", rec.Code)
	}
	post := httptest.NewRequest(http.MethodPost, "/api/v1/tv/shows/1/tracking/refresh", nil)
	if rec := tc.doRequest(post, true, false); rec.Code != http.StatusForbidden {
		t.Fatalf("refresh without csrf got %d: %s", rec.Code, rec.Body.String())
	}
	post = httptest.NewRequest(http.MethodPost, "/api/v1/tv/shows/1/tracking/refresh", nil)
	rec := tc.doRequest(post, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh got %d: %s", rec.Code, rec.Body.String())
	}
	var summary metadata.TVTrackingSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Coverage != "known" || summary.DataAt == "" || len(summary.Seasons) != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.Seasons[0].Episodes[2].Status != metadata.TVTrackingStatusUnaired {
		t.Fatalf("future episode was actionable: %+v", summary.Seasons[0])
	}
	if _, err := os.Stat(filepath.Join(tc.mediaRoot, "Show", "tvshow.nfo")); !os.IsNotExist(err) {
		t.Fatalf("tracking refresh wrote an NFO: %v", err)
	}

	get = httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows/1/tracking", nil)
	rec = tc.doRequest(get, true, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"coverage":"known"`) {
		t.Fatalf("read summary got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTVTrackingRefreshWithoutProviderMatchReturnsConflict(t *testing.T) {
	tc := setupTVTrackingHTTP(t)
	if _, err := tc.db.Exec(`UPDATE tv_metadata SET provider_id='' WHERE show_id=1`); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tv/shows/1/tracking/refresh", nil)
	rec := tc.doRequest(req, true, true)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unmatched refresh got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "tv_tracking_not_configured" {
		t.Fatalf("unmatched refresh code = %q, want tv_tracking_not_configured", body.Error.Code)
	}
}

var _ metadata.Provider = trackingHTTPProvider{}
