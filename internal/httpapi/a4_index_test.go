package httpapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/library"
)

func TestMovieWriteUpdatesCatalogBeforeRescan(t *testing.T) {
	tc := movieNFOFixture(t, "")
	list := func(filter string) library.Page {
		t.Helper()
		res := tvJobHTTP(t, tc, http.MethodGet, "/api/v1/media?filter="+filter, "", true, false, 200)
		var p library.Page
		if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if list("nfo_missing").Total != 1 {
		t.Fatal("fixture must be missing before writing")
	}
	plan := previewMovieNFO(t, tc)
	if list("nfo_missing").Total != 1 {
		t.Fatal("preview changed the catalog")
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
	data, err := os.ReadFile(filepath.Join(tc.mediaRoot, "North.nfo"))
	if err != nil || string(data) != plan.Content {
		t.Fatalf("disk: %v %q", err, data)
	}
	page := list("")
	if len(page.Items) != 1 || len(page.Items[0].Sidecars) != 1 || page.Items[0].Sidecars[0].Kind != "nfo" {
		t.Errorf("catalog did not see NFO: %+v", page)
	}
	if missing := list("nfo_missing"); missing.Total != 0 || len(missing.Items) != 0 {
		t.Errorf("missing after write: %+v", missing)
	}
	var n int
	if err := tc.db.QueryRow("SELECT count(*) FROM sidecar_assets WHERE media_item_id=1 AND kind='nfo' AND relative_path='North.nfo'").Scan(&n); err != nil || n != 1 {
		t.Errorf("new NFO index rows: %d %v", n, err)
	}
}

func TestNfoMissingIncludesInvalidIndexedNFO(t *testing.T) {
	tc := movieNFOFixture(t, "")
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "North.nfo"), []byte("<movie><title>North"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO sidecar_assets(media_item_id,relative_path,kind,valid) VALUES(1,'North.nfo','nfo',0)`); err != nil {
		t.Fatal(err)
	}
	res := tvJobHTTP(t, tc, http.MethodGet, "/api/v1/media?filter=nfo_missing", "", true, false, 200)
	var page library.Page
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || len(page.Items[0].Sidecars) != 1 || page.Items[0].Sidecars[0].Valid == nil || *page.Items[0].Sidecars[0].Valid {
		t.Fatalf("invalid NFO was treated as ready: %+v", page)
	}
}

func TestNFOIndexRetryDoesNotWriteFileAgain(t *testing.T) {
	tc := movieNFOFixture(t, "")
	plan := previewMovieNFO(t, tc)
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
	path := filepath.Join(tc.mediaRoot, "North.nfo")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	otherRoot := t.TempDir()
	if _, err := tc.db.Exec("UPDATE sources SET root_path=? WHERE id=1", otherRoot); err != nil {
		t.Fatal(err)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/retry-index", "", 409)
	if _, err := tc.db.Exec("UPDATE sources SET root_path=? WHERE id=1", tc.mediaRoot); err != nil {
		t.Fatal(err)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/retry-index", "", 200)
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("index retry changed NFO: %v", err)
	}
}
