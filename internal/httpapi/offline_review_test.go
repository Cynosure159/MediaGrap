package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/metadata"
)

func TestMovieDetailKeepsIndexedMetadataWhenDirectoryIsOffline(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	mediaDir := filepath.Join(tc.mediaRoot, "Films")
	if err := os.MkdirAll(mediaDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "North.2019.mkv"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := tc.db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies',?);
		INSERT INTO media_items(id,source_id,relative_path,title_hint,year_hint,file_size,modified_at) VALUES(1,1,'Films/North.2019.mkv','North',2019,9,'2026')`, tc.mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO media_metadata(media_item_id,provider,title,year,overview) VALUES(1,'manual','','2020','Saved while mounted')`); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(mediaDir, filepath.Join(tc.mediaRoot, "Films-offline")); err != nil {
		t.Fatal(err)
	}

	response := tc.doRequest(httptest.NewRequest(http.MethodGet, "/api/v1/media/1", nil), true, false)
	if response.Code != http.StatusOK {
		t.Fatalf("offline detail status %d: %s", response.Code, response.Body.String())
	}
	var detail struct {
		Metadata metadata.Record `json:"metadata"`
		Origin   string          `json:"metadataOrigin"`
		Warning  string          `json:"metadataWarning"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Origin != "indexed" || detail.Warning != "source_unavailable" {
		t.Fatalf("offline metadata state: %+v", detail)
	}
	if detail.Metadata.Title != "North" || detail.Metadata.Overview != "Saved while mounted" || detail.Metadata.Year == nil || *detail.Metadata.Year != 2020 {
		t.Fatalf("indexed metadata was discarded: %+v", detail.Metadata)
	}
}

func TestOfflineTVLibrarySaveSkipsSidecarReadAndBlocksNFOPreview(t *testing.T) {
	tc := twoSeasonShow(t)
	if _, err := tc.db.Exec(`DELETE FROM tv_metadata; DELETE FROM tv_episode_metadata; UPDATE tv_seasons SET title='', overview=''`); err != nil {
		t.Fatal(err)
	}
	showDir := filepath.Join(tc.mediaRoot, "Show")
	if err := os.Rename(showDir, filepath.Join(tc.mediaRoot, "Show-offline")); err != nil {
		t.Fatal(err)
	}

	// The metadata-only endpoint uses the indexed TV rows and does not require
	// the sidecar parent to be readable while the source is offline.
	tvJobHTTP(t, tc, http.MethodPost, tvShowURL+"/metadata", seasonEdit, true, true, http.StatusOK)
	var title, overview string
	if err := tc.db.QueryRow(`SELECT title,overview FROM tv_seasons WHERE show_id=1 AND season_number=1`).Scan(&title, &overview); err != nil {
		t.Fatal(err)
	}
	if title != "First winter" || overview != "Cold" {
		t.Fatalf("offline library save was not persisted: %q %q", title, overview)
	}

	response := tvEditHTTP(t, tc, tvShowURL+"/nfo-plans", episodeEdit, http.StatusConflict)
	if response.ID != "" {
		t.Fatalf("offline NFO preview returned a plan: %+v", response)
	}
	if got := tvFiles(t, tc)["Show.S01E03.nfo@Season 01"]; got == "" {
		t.Fatal("offline test lost the indexed sidecar")
	}
}
