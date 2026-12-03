package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsRenamePreview(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	post := func(body string, session, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/settings/rename-preview", strings.NewReader(body))
		return tc.doRequest(req, session, csrf)
	}
	const movie = `{"kind":"movie","pattern":"${title}/${title}${ (,year,)}${ -,edition,}","values":{"title":"Film/A:B","year":"2024"}}`
	for _, tt := range []struct {
		name, body, folder, filename, err string
	}{
		{"movie optional", movie, "Film A B", "Film A B (2024)", ""},
		{"TV sample", `{"kind":"tv","pattern":"${showTitle}/S${seasonNumberPad}E${episodeNumberPad}${ - ,episodeTitle,}"}`, "绝命毒师", "S01E01 - 化学老师", ""},
		{"empty values", `{"kind":"movie","pattern":"${originalTitle}","values":{}}`, "", "Inception", ""},
		{"missing required", `{"kind":"movie","pattern":"${year}","values":{"title":"Film"}}`, "", "", "no available value"},
		{"unsupported supplied token", `{"kind":"tv","pattern":"${title}","values":{"title":"Film"}}`, "", "", "unsupported naming token"},
		{"traversal", `{"kind":"tv","pattern":"../file"}`, "", "", "invalid path segment"},
		{"incomplete", `{"kind":"movie","pattern":"${"}`, "", "", "malformed naming expression"},
		{"empty directory", `{"kind":"movie","pattern":"${,edition,}/file"}`, "", "", "invalid directory segment"},
		{"empty filename", `{"kind":"movie","pattern":"folder/${title}","values":{"title":"../"}}`, "", "", "empty filename"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(tt.body, true, true)
			var result struct {
				OK                            bool
				Path, Folder, Filename, Error string
			}
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil {
				t.Fatalf("response %d: %s", rec.Code, rec.Body.String())
			}
			if tt.err != "" {
				if result.OK || !strings.Contains(result.Error, tt.err) {
					t.Fatalf("unexpected result %+v", result)
				}
				return
			}
			path := tt.filename
			if tt.folder != "" {
				path = tt.folder + "/" + path
			}
			if !result.OK || result.Path != path || result.Folder != tt.folder || result.Filename != tt.filename {
				t.Fatalf("unexpected result %+v", result)
			}
		})
	}
	for _, tt := range []struct {
		body          string
		session, csrf bool
		status        int
	}{
		{movie, false, false, http.StatusUnauthorized},
		{movie, true, false, http.StatusForbidden},
		{`{"kind":"episode"}`, true, true, http.StatusBadRequest},
		{`{"kind":`, true, true, http.StatusBadRequest},
		{movie + " trailing", true, true, http.StatusBadRequest},
	} {
		if rec := post(tt.body, tt.session, tt.csrf); rec.Code != tt.status {
			t.Errorf("status %d, want %d: %s", rec.Code, tt.status, rec.Body.String())
		}
	}
}
