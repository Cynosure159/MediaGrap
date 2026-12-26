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

func TestSourceDiscoveryEndpointsKeepNameTypeIndependentAndPersistAssignments(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	body := bytes.NewBufferString(`{"name":"家庭剧集","rootPath":"` + tc.mediaRoot + `","sourceType":"tv","exclusionRules":[{"matchKind":"path","pattern":"Ignore/**"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sources", body)
	req.Header.Set("Content-Type", "application/json")
	rec := tc.doRequest(req, true, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create source: %d %s", rec.Code, rec.Body.String())
	}
	var source library.Source
	if err := json.Unmarshal(rec.Body.Bytes(), &source); err != nil {
		t.Fatal(err)
	}
	if source.Name != "家庭剧集" || source.SourceType != "tv" || len(source.ExclusionRules) != 1 || len(source.RecognitionExamples) == 0 || source.Permissions == "" {
		t.Fatalf("source preferences were not independent or visible: %+v", source)
	}
	writeHTTPDiscoveryFixture(t, tc.mediaRoot, "Example Show/Season 01/01.mkv", "Example Show/Season 01/02.mkv", "Ignore/Season 01/03.mkv")
	scanner := library.NewService(tc.db, []string{tc.mediaRoot})
	if err := scanner.ScanForAutomation(t.Context(), 0, source.ID, nil); err != nil {
		t.Fatal(err)
	}
	get := func() []library.TVDiscoveryCandidate {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/sources/%d/discovery", source.ID), nil)
		rec := tc.doRequest(req, true, false)
		if rec.Code != http.StatusOK {
			t.Fatalf("list discovery: %d %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Items []library.TVDiscoveryCandidate `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Items
	}
	candidates := get()
	if len(candidates) != 2 {
		t.Fatalf("excluded or missing discovery candidates: %+v", candidates)
	}
	ids := []int64{candidates[0].MediaItemID, candidates[1].MediaItemID}
	confirmBody, _ := json.Marshal(map[string]any{"mediaItemIds": ids, "showPath": "Example Show", "showTitle": "Example Show", "seasonNumber": 1})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%d/discovery/confirm", source.ID), bytes.NewReader(confirmBody))
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm discovery: %d %s", rec.Code, rec.Body.String())
	}
	showsReq := httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows", nil)
	showsRec := tc.doRequest(showsReq, true, false)
	if showsRec.Code != http.StatusOK || !bytes.Contains(showsRec.Body.Bytes(), []byte("Example Show")) {
		t.Fatalf("confirmed show missing: %d %s", showsRec.Code, showsRec.Body.String())
	}
	reassignBody, _ := json.Marshal(map[string]any{"mediaItemIds": ids, "showPath": "Example Show", "showTitle": "Renamed Show", "seasonNumber": 1})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%d/discovery/reassign", source.ID), bytes.NewReader(reassignBody))
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Renamed Show")) {
		t.Fatalf("reassign discovery: %d %s", rec.Code, rec.Body.String())
	}
	showsRec = tc.doRequest(httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows", nil), true, false)
	if showsRec.Code != http.StatusOK || !bytes.Contains(showsRec.Body.Bytes(), []byte("Renamed Show")) {
		t.Fatalf("reassigned show hint missing from TV catalog: %d %s", showsRec.Code, showsRec.Body.String())
	}
	revokeBody, _ := json.Marshal(map[string]any{"mediaItemIds": ids})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%d/discovery/revoke", source.ID), bytes.NewReader(revokeBody))
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke discovery: %d %s", rec.Code, rec.Body.String())
	}
	if got := get(); len(got) != 2 || got[0].State != "revoked" || got[1].State != "revoked" {
		t.Fatalf("revoked discovery not persisted: %+v", got)
	}
}

func TestSourceDiscoveryEndpointsAcceptRootLevelShowPath(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	body := bytes.NewBufferString(`{"name":"Root TV","rootPath":"` + tc.mediaRoot + `","sourceType":"tv"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sources", body)
	req.Header.Set("Content-Type", "application/json")
	rec := tc.doRequest(req, true, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create source: %d %s", rec.Code, rec.Body.String())
	}
	var source library.Source
	if err := json.Unmarshal(rec.Body.Bytes(), &source); err != nil {
		t.Fatal(err)
	}
	writeHTTPDiscoveryFixture(t, tc.mediaRoot, "Root Show.S01E01.mkv")
	scanner := library.NewService(tc.db, []string{tc.mediaRoot})
	if err := scanner.ScanForAutomation(t.Context(), 0, source.ID, nil); err != nil {
		t.Fatal(err)
	}
	get := func() []library.TVDiscoveryCandidate {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/sources/%d/discovery", source.ID), nil)
		rec := tc.doRequest(req, true, false)
		if rec.Code != http.StatusOK {
			t.Fatalf("list root discovery: %d %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Items []library.TVDiscoveryCandidate `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Items
	}
	candidates := get()
	if len(candidates) != 1 || candidates[0].ShowPath != "." {
		t.Fatalf("root discovery candidate=%+v", candidates)
	}
	confirmBody, _ := json.Marshal(map[string]any{"mediaItemIds": []int64{candidates[0].MediaItemID}, "showPath": ".", "showTitle": "Confirmed Root Show", "seasonNumber": 1})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%d/discovery/confirm", source.ID), bytes.NewReader(confirmBody))
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm root discovery: %d %s", rec.Code, rec.Body.String())
	}
	showsRec := tc.doRequest(httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows", nil), true, false)
	if showsRec.Code != http.StatusOK || !bytes.Contains(showsRec.Body.Bytes(), []byte(`"relativePath":"."`)) || !bytes.Contains(showsRec.Body.Bytes(), []byte("Confirmed Root Show")) {
		t.Fatalf("root show missing: %d %s", showsRec.Code, showsRec.Body.String())
	}
	reassignBody, _ := json.Marshal(map[string]any{"mediaItemIds": []int64{candidates[0].MediaItemID}, "showPath": ".", "showTitle": "Renamed Root Show", "seasonNumber": 1})
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%d/discovery/reassign", source.ID), bytes.NewReader(reassignBody))
	req.Header.Set("Content-Type", "application/json")
	rec = tc.doRequest(req, true, true)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Renamed Root Show")) {
		t.Fatalf("reassign root discovery: %d %s", rec.Code, rec.Body.String())
	}
	showsRec = tc.doRequest(httptest.NewRequest(http.MethodGet, "/api/v1/tv/shows", nil), true, false)
	if showsRec.Code != http.StatusOK || !bytes.Contains(showsRec.Body.Bytes(), []byte("Renamed Root Show")) {
		t.Fatalf("reassigned root show missing: %d %s", showsRec.Code, showsRec.Body.String())
	}
}

func writeHTTPDiscoveryFixture(t *testing.T, root string, paths ...string) {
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
