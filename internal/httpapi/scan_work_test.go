package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScanWorkItemEndpointsFilterAndAdvanceStatus(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(id,name,root_path) VALUES(7,'Fixture','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(8,7,'New.mkv','New',4,'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO jobs(id,kind,source_id,state) VALUES(9,'scan',7,'succeeded')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO scan_work_items(id,scan_job_id,source_id,media_item_id,change_type,reasons_json,affected_files_json,next_action,status) VALUES(11,9,7,8,'added','["unmatched","nfo_missing"]','["New.mkv"]','match','pending')`); err != nil {
		t.Fatal(err)
	}

	unauth := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items?scanId=9"), false, false)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status %d", unauth.Code)
	}
	rec := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items?sourceId=7&reason=nfo_missing"), true, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"scanId":9`) || !strings.Contains(rec.Body.String(), `"actionable":1`) {
		t.Fatalf("unexpected filtered response %d: %s", rec.Code, rec.Body.String())
	}
	var page struct {
		Items []struct {
			ID      int      `json:"id"`
			Reasons []string `json:"reasons"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].ID != 11 {
		t.Fatalf("unexpected page: %+v err=%v", page, err)
	}

	body := bytes.NewBufferString(`{"status":"completed"}`)
	req := httpTestRequest(http.MethodPost, "/api/v1/scan-work-items/11/status")
	req.Body = io.NopCloser(body)
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"attempt":1`) || !strings.Contains(rec.Body.String(), `"status":"completed"`) {
		t.Fatalf("unexpected status update %d: %s", rec.Code, rec.Body.String())
	}
	rec = tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/jobs/9/scan-work-items"), true, false)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"id":11`) {
		t.Fatalf("completed item should be absent from default job view: %d %s", rec.Code, rec.Body.String())
	}
	rec = tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/jobs/9/scan-work-items?status=all"), true, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":11`) {
		t.Fatalf("explicit all view missing completed item: %d %s", rec.Code, rec.Body.String())
	}

	bad := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items?reason=bad"), true, false)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid reason status %d", bad.Code)
	}
	bad = tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/jobs/9/scan-work-items?sort=bad"), true, false)
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), `"code":"invalid_scan_work_filter"`) {
		t.Fatalf("invalid job sort response %d: %s", bad.Code, bad.Body.String())
	}
	bad = tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items/summary?status=bad"), true, false)
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), `"code":"invalid_scan_work_filter"`) {
		t.Fatalf("invalid summary filter response %d: %s", bad.Code, bad.Body.String())
	}
	detail := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items/11"), true, false)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"id":11`) {
		t.Fatalf("scan work detail response %d: %s", detail.Code, detail.Body.String())
	}
}

func TestScanWorkItemMissingMediaKeepsStableDetailAfterDelete(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(id,name,root_path) VALUES(17,'Fixture','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO jobs(id,kind,source_id,state) VALUES(19,'scan',17,'succeeded')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(23,17,'Gone.mkv','Gone',4,'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO scan_work_items(id,scan_job_id,source_id,media_item_id,change_type,reasons_json,affected_files_json,next_action,status) VALUES(29,19,17,23,'missing','["missing"]','["Gone.mkv"]','verify_source','pending')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `DELETE FROM media_items WHERE id=23`); err != nil {
		t.Fatal(err)
	}
	var mediaID any
	if err := tc.db.QueryRowContext(t.Context(), `SELECT media_item_id FROM scan_work_items WHERE id=29`).Scan(&mediaID); err != nil {
		t.Fatal(err)
	}
	if mediaID != nil {
		t.Fatalf("deleted media should clear work-item media id, got %v", mediaID)
	}
	rec := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items/29"), true, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status %d: %s", rec.Code, rec.Body.String())
	}
	var item struct {
		MediaItemID *int64 `json:"mediaItemId"`
		MediaKind   string `json:"mediaKind"`
		Scope       string `json:"scope"`
		Missing     bool   `json:"missing"`
		Relative    string `json:"relativePath"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.MediaItemID != nil || !item.Missing || item.MediaKind != "movie" || item.Scope != "movie" || item.Relative != "Gone.mkv" {
		t.Fatalf("unstable missing detail: %+v", item)
	}
}

func TestScanWorkItemRetainsMissingMediaItemID(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO sources(id,name,root_path) VALUES(27,'Fixture','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO jobs(id,kind,source_id,state) VALUES(29,'scan',27,'succeeded')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(33,27,'Missing.mkv','Missing',4,'now',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.ExecContext(t.Context(), `INSERT INTO scan_work_items(id,scan_job_id,source_id,media_item_id,change_type,reasons_json,affected_files_json,next_action,status) VALUES(39,29,27,33,'missing','["missing"]','["Missing.mkv"]','verify_source','pending')`); err != nil {
		t.Fatal(err)
	}
	rec := tc.doRequest(httpTestRequest(http.MethodGet, "/api/v1/scan-work-items/39"), true, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mediaItemId":33`) || !strings.Contains(rec.Body.String(), `"missing":true`) || !strings.Contains(rec.Body.String(), `"mediaKind":"movie"`) || !strings.Contains(rec.Body.String(), `"scope":"movie"`) {
		t.Fatalf("missing media detail lost old id or scope: %d %s", rec.Code, rec.Body.String())
	}
}

func httpTestRequest(method, path string) *http.Request {
	return httptest.NewRequest(method, path, nil)
}
