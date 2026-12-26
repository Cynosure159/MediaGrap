package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMediaCatalogSeparatesLocalPosterFromRemotePoster(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(id,name,root_path) VALUES(1,'Movies',?)`, tc.mediaRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "North.mkv"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'North.mkv','North',5,'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_metadata(media_item_id,title,poster_url) VALUES(1,'North','https://image.example/north.jpg')`); err != nil {
		t.Fatal(err)
	}
	list := func(path string) struct {
		Items []struct {
			LocalPoster bool   `json:"localPoster"`
			PosterURL   string `json:"posterUrl"`
		}
		Total int `json:"total"`
	} {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := tc.doRequest(req, true, false)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var result struct {
			Items []struct {
				LocalPoster bool   `json:"localPoster"`
				PosterURL   string `json:"posterUrl"`
			}
			Total int `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	missing := list("/api/v1/media?page=1&pageSize=50&filter=poster_missing")
	if missing.Total != 1 || len(missing.Items) != 1 || missing.Items[0].LocalPoster || missing.Items[0].PosterURL != "https://image.example/north.jpg" {
		t.Fatalf("remote poster should remain local-missing: %+v", missing)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "poster.jpg"), []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO sidecar_assets(media_item_id,relative_path,kind) VALUES(1,'poster.jpg','image')`); err != nil {
		t.Fatal(err)
	}
	complete := list("/api/v1/media?page=1&pageSize=50&q=North")
	if complete.Total != 1 || len(complete.Items) != 1 || !complete.Items[0].LocalPoster || complete.Items[0].PosterURL != "/api/v1/media/1/local-artwork/poster" {
		t.Fatalf("local poster should be reported separately: %+v", complete)
	}
	missing = list("/api/v1/media?page=1&pageSize=50&filter=poster_missing")
	if missing.Total != 0 || len(missing.Items) != 0 {
		t.Fatalf("local poster should leave poster_missing: %+v", missing)
	}
}
