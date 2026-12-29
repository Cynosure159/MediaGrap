package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/library"
)

func TestMediaVersionGroupAndSavedFilters(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	source, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(name,root_path) VALUES(?,?)`, "Versions", tc.mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	sourceID, _ := source.LastInsertId()
	directory := filepath.Join(tc.mediaRoot, "Film")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := []string{"Film/Film.4K.mkv", "Film/Film.4K.zh.ac3", "Film/Film.4K.zh.srt", "Film/Film.1080p.mkv", "Film/Film.1080p.en.srt"}
	for _, relative := range paths {
		if err := os.WriteFile(filepath.Join(tc.mediaRoot, relative), []byte(relative), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]int64, 0, 2)
	for _, relative := range []string{"Film/Film.4K.mkv", "Film/Film.1080p.mkv"} {
		info, err := os.Stat(filepath.Join(tc.mediaRoot, relative))
		if err != nil {
			t.Fatal(err)
		}
		result, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, sourceID, relative, "Film", info.Size(), info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		ids = append(ids, id)
		if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_metadata(media_item_id,provider,provider_id,title,year) VALUES(?,?,?,?,?)`, id, "tmdb", "42", "Film", 2024); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/media/%d/versions", ids[0]), nil)
	rec := tc.doRequest(req, true, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("version group status %d: %s", rec.Code, rec.Body.String())
	}
	var group library.MediaVersionGroup
	if err := json.Unmarshal(rec.Body.Bytes(), &group); err != nil {
		t.Fatal(err)
	}
	if group.ProviderID != "42" || len(group.Versions) != 2 || len(group.MatchingVersionIDs) != 2 {
		t.Fatalf("unexpected version group: %+v", group)
	}
	if group.Versions[0].SourceID != sourceID || group.Versions[0].SourceName != "Versions" || group.Versions[0].SourceRootPath != tc.mediaRoot {
		t.Fatalf("source context missing from version API: %+v", group.Versions[0])
	}
	if group.Versions[0].RelativePath == group.Versions[1].RelativePath || len(group.Versions[0].Inspection.Files) == 0 {
		t.Fatalf("versions did not retain independent paths and attachments: %+v", group.Versions)
	}

	body := bytes.NewBufferString(`{"name":"Chinese audio","hasChineseAudio":true}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/media/version-filters", body)
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("save filter status %d: %s", rec.Code, rec.Body.String())
	}
	var filter library.MediaVersionFilter
	if err := json.Unmarshal(rec.Body.Bytes(), &filter); err != nil || filter.ID < 1 {
		t.Fatalf("saved filter: %+v %v", filter, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/version-filters", nil)
	rec = tc.doRequest(req, true, false)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"Chinese audio"`)) {
		t.Fatalf("list filters status %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/media/%d/versions?filterId=%d", ids[0], filter.ID), nil)
	rec = tc.doRequest(req, true, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered group status %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &group); err != nil {
		t.Fatal(err)
	}
	if len(group.MatchingVersionIDs) != 1 || group.AppliedFilter == nil || !group.AppliedFilter.HasChineseAudio {
		t.Fatalf("saved filter was not applied: %+v", group)
	}
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/media/version-filters/%d", filter.ID), nil)
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete filter status %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tc.mediaRoot, "Film", "Film.4K.mkv")); err != nil {
		t.Fatal(err)
	}
	var mediaCount int
	if err := tc.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM media_items WHERE source_id=?`, sourceID).Scan(&mediaCount); err != nil || mediaCount != 2 {
		t.Fatalf("version comparison deleted indexed media: count=%d err=%v", mediaCount, err)
	}
}

func TestMediaVersionGroupRequiresConfirmedID(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	source, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(name,root_path) VALUES(?,?)`, "Versions", tc.mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	sourceID, _ := source.LastInsertId()
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Film.mkv"), []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, sourceID, "Film.mkv", "Film", 4, "now")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/media/%d/versions", id), nil)
	rec := tc.doRequest(req, true, false)
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte(`"media_unconfirmed"`)) {
		t.Fatalf("expected confirmed-id conflict, got %d: %s", rec.Code, rec.Body.String())
	}
}
