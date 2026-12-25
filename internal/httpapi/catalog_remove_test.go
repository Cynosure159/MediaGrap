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

func TestCatalogRemovalHTTP(t *testing.T) {
	for _, path := range []string{"/api/v1/media/1", "/api/v1/tv/shows/1"} {
		t.Run(path, func(t *testing.T) {
			tc := setupTVJobsHTTP(t)
			tvJobHTTP(t, tc, http.MethodPost, "/api/v1/tv/shows/1/seasons/1/scrape-jobs", `{"operation":"scrape_and_write_nfo"}`, true, true, 202)
			for _, query := range []string{
				`INSERT INTO write_plans(id,media_item_id,target_path,content,state) VALUES('plan',1,'show.nfo','','previewed')`,
				`INSERT INTO api_tokens(id,name,owner_user_id,token_prefix,token_hash,scopes_json,source_ids_json,expires_at,created_at) SELECT 'token','fixture',id,'test',X'42','[]','[1]',0,0 FROM users LIMIT 1`,
				`INSERT INTO automation_plans(id,token_id,source_id,media_id,kind,digest,operations_json,state,created_at,expires_at,root_identity,metadata_digest) VALUES ('pending','token',1,1,'write','','[]','approved',0,0,'',''), ('partial','token',1,1,'write','','[]','partial',0,0,'','')`,
				`INSERT INTO audit_entries(action,show_id,media_item_id) VALUES('prior',1,1)`,
				`INSERT INTO tv_artwork_candidates(id,show_id,scope,provider,provider_asset_id,kind,source_url,preview_url) VALUES('a',1,'show','test','a','poster','','')`,
			} {
				if _, err := tc.db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			// The sibling is already missing on disk but still belongs to the show.
			if _, err := tc.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(2,1,'Show/Other.mkv','Other',9,'2026',1);
				INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(2,1,1,1,3,3,'Other');`); err != nil {
				t.Fatal(err)
			}
			if path == "/api/v1/media/1" {
				tvJobHTTP(t, tc, http.MethodDelete, "/api/v1/media/2", "", true, true, http.StatusOK)
				var remaining int
				if err := tc.db.QueryRow("SELECT COUNT(*) FROM tv_episodes WHERE media_item_id=1 AND show_id=1").Scan(&remaining); err != nil || remaining != 1 {
					t.Fatalf("sibling removal: %d %v", remaining, err)
				}
			}
			tvJobHTTP(t, tc, http.MethodDelete, path, "", false, false, 401)
			tvJobHTTP(t, tc, http.MethodDelete, path, "", true, false, 403)
			rec := tvJobHTTP(t, tc, http.MethodDelete, path, "", true, true, 200)
			var result struct {
				Deleted bool
				ID      int64
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || !result.Deleted || result.ID != 1 {
				t.Fatalf("removal response: %s", rec.Body.String())
			}
			tvJobHTTP(t, tc, http.MethodDelete, path, "", true, true, 404)
			for _, table := range []string{"media_items", "tv_episodes", "tv_seasons", "tv_shows", "tv_metadata", "tv_artwork_candidates", "write_plans"} {
				var count int
				if err := tc.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
					t.Fatalf("%s count=%d err=%v", table, count, err)
				}
			}
			for _, query := range []string{
				`SELECT 1 FROM tv_season_jobs WHERE identity_invalidated=1`,
				`SELECT 1 FROM tv_season_job_targets WHERE media_item_id=1 AND identity_invalidated=1`,
				`SELECT 1 FROM automation_plans WHERE id='pending' AND state='conflicted'`,
				`SELECT 1 FROM automation_plans WHERE id='partial' AND state='needs_review'`,
				`SELECT 1 FROM audit_entries WHERE action='prior' AND media_item_id IS NULL AND show_id IS NULL`,
				`SELECT 1 FROM audit_entries WHERE action='catalog.remove' AND outcome='success' AND recoverability='none'`,
			} {
				var one int
				if err := tc.db.QueryRow(query).Scan(&one); err != nil {
					t.Fatalf("%s: %v", query, err)
				}
			}
			b, err := os.ReadFile(filepath.Join(tc.mediaRoot, "Show", "Season 01", "Show.S01E01.mkv"))
			if err != nil || string(b) != "synthetic" {
				t.Fatalf("video after removal: %q %v", b, err)
			}
		})
	}
}

func TestTVShowDetailSurvivesNFOCacheFailure(t *testing.T) {
	tc := setupTVJobsHTTP(t)
	if _, err := tc.db.Exec(`DELETE FROM tv_metadata`); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tc.mediaRoot, "Show")
	if err := os.WriteFile(filepath.Join(dir, "Season 01", "Show.S01E01.nfo"), []byte("<episodedetails><title>Pilot</title><season>1</season><episode>1</episode></episodedetails>"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(title string) {
		t.Helper()
		rec := tc.doRequest(httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows/1", nil), true, false)
		var detail struct {
			Metadata       metadata.TVRecord
			MetadataOrigin string
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &detail) != nil || detail.MetadataOrigin != "nfo" || detail.Metadata.Title != title || len(detail.Metadata.Episodes) != 1 || detail.Metadata.Episodes[0].Title != "Pilot" {
			t.Fatalf("detail: %d %s", rec.Code, rec.Body.String())
		}
		var count int
		if err := tc.db.QueryRow("SELECT COUNT(*) FROM tv_metadata").Scan(&count); err != nil || count != 0 {
			t.Fatalf("cached records: %d %v", count, err)
		}
	}
	check("")
	if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("<tvshow><title>Show</title></tvshow>"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`CREATE TRIGGER reject_cache BEFORE INSERT ON tv_metadata BEGIN SELECT RAISE(ABORT,'cache unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	check("Show")
	if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("<tvshow>"), 0600); err != nil {
		t.Fatal(err)
	}
	res := tvJobHTTP(t, tc, http.MethodGet, "/api/v1/tv/shows/1", "", true, false, http.StatusOK)
	var detail struct {
		Metadata    metadata.TVRecord
		NFOWarnings []metadata.TVNFOWarning
	}
	if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil || len(detail.NFOWarnings) != 1 || detail.NFOWarnings[0].Kind != "show" || len(detail.Metadata.Episodes) != 1 || detail.Metadata.Episodes[0].Title != "Pilot" {
		t.Fatalf("broken show NFO should warn without hiding the episode: %s", res.Body)
	}
}
