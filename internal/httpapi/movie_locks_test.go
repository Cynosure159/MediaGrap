package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
)

func TestMovieLocksHTTPContract(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	source, err := library.NewService(tc.db, []string{tc.mediaRoot}).CreateSource(t.Context(), "Movies", tc.mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tc.mediaRoot, "Movie.mkv"), []byte("synthetic video"), 0600); err != nil {
		t.Fatal(err)
	}
	item, err := tc.db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,'Movie.mkv','Movie',15,'now')`, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, err := item.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/media/%d", id)
	save := func(body string, status int) metadata.Record {
		t.Helper()
		response := tc.doRequest(httptest.NewRequest(http.MethodPost, path+"/metadata", strings.NewReader(body)), true, true)
		if response.Code != status {
			t.Fatalf("save status %d, want %d: %s", response.Code, status, response.Body.String())
		}
		var record metadata.Record
		if status == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record.LockedFields == nil {
				t.Fatalf("locks must serialize as array: %s", response.Body.String())
			}
		} else if !strings.Contains(response.Body.String(), `"code":"invalid_metadata"`) {
			t.Fatalf("unexpected error: %s", response.Body.String())
		}
		return record
	}
	for _, test := range []struct {
		name, property string
		want           []string
	}{
		{"omitted", "", []string{"title"}},
		{"null", `,"lockedFields":null`, []string{"title"}},
		{"empty-array", `,"lockedFields":[]`, []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := tc.db.Exec(`DELETE FROM media_metadata WHERE media_item_id=?`, id); err != nil {
				t.Fatal(err)
			}
			fresh := save(`{"title":"Fresh"`+test.property+`}`, http.StatusOK)
			if len(fresh.LockedFields) != 0 {
				t.Fatalf("new record must have no locks: %+v", fresh)
			}
			save(`{"title":"Locked","lockedFields":["title"]}`, http.StatusOK)
			got := save(`{"title":"Manual edit"`+test.property+`}`, http.StatusOK)
			if got.Title != "Manual edit" || !reflect.DeepEqual(got.LockedFields, test.want) {
				t.Fatalf("wrong save semantics: %+v", got)
			}
			response := tc.doRequest(httptest.NewRequest(http.MethodGet, path, nil), true, false)
			var detail struct {
				Metadata metadata.Record `json:"metadata"`
			}
			if response.Code != http.StatusOK {
				t.Fatalf("detail: %d %s", response.Code, response.Body.String())
			}
			if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || !reflect.DeepEqual(detail.Metadata, got) {
				t.Fatalf("locks did not round-trip: %+v %v", detail, err)
			}
		})
	}
	canonical := []string{"title", "originalTitle", "year", "overview", "runtimeMinutes", "genres", "posterUrl", "backdropUrl", "rating", "votes", "contentRating", "directors", "writers", "studios", "cast"}
	locksJSON, err := json.Marshal(append(append([]string{}, canonical...), "title", "cast"))
	if err != nil {
		t.Fatal(err)
	}
	got := save(`{"title":"All locks","lockedFields":`+string(locksJSON)+`}`, http.StatusOK)
	if !reflect.DeepEqual(got.LockedFields, canonical) {
		t.Fatalf("canonical names/stable dedup: %+v", got)
	}
	for _, name := range []string{"Title", "overview ", "runtime", "posterURL", "provider", "providerId", "mediaItemId", "lockedFields", "updatedAt", "unknown", ""} {
		invalid, _ := json.Marshal([]string{"title", name})
		save(`{"title":"Invalid save","lockedFields":`+string(invalid)+`}`, http.StatusBadRequest)
	}
	persisted, err := metadata.NewService(tc.db, nil).Record(t.Context(), id)
	if err != nil || !reflect.DeepEqual(persisted, got) {
		t.Fatalf("invalid lock changed persisted record: %+v %v", persisted, err)
	}
	// A manual draft can override a lock on confirmation.
	response := tc.doRequest(httptest.NewRequest(http.MethodPost, path+"/write-plans", strings.NewReader(`{"title":"Preview manual override"}`)), true, true)
	if response.Code != http.StatusCreated {
		t.Fatalf("preview: %d %s", response.Code, response.Body.String())
	}
	var plan metadata.WritePlan
	if err := json.Unmarshal(response.Body.Bytes(), &plan); err != nil || !strings.Contains(plan.Content, "<title>Preview manual override</title>") {
		t.Fatalf("manual preview content: %+v %v", plan, err)
	}
	persisted, err = metadata.NewService(tc.db, nil).Record(t.Context(), id)
	if err != nil || !reflect.DeepEqual(persisted, got) {
		t.Fatalf("manual preview lost locks: %+v %v", persisted, err)
	}
	if _, err := os.Stat(filepath.Join(tc.mediaRoot, "Movie.nfo")); !os.IsNotExist(err) {
		t.Fatalf("preview unexpectedly wrote NFO: %v", err)
	}
	tvEditHTTP(t, tc, "/api/v1/write-plans/"+plan.ID+"/apply", "", 200)
	persisted, err = metadata.NewService(tc.db, nil).Record(t.Context(), id)
	if err != nil || persisted.Title != "Preview manual override" || !reflect.DeepEqual(persisted.LockedFields, canonical) {
		t.Fatalf("manual confirmation lost locks: %+v %v", persisted, err)
	}
}
