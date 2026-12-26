package jellyfin

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRefreshMediaItemsTargetsOnlyIndexedPaths(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "jellyfin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie/Movie.mkv','Movie',1,'2026'),(2,1,'Gone/Gone.mkv','Gone',1,'2026')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media_items SET missing=1 WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s := New(db, nil)
	s.SetHTTPClient(&http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.URL.Path != "/Library/Media/Updated" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("X-MediaBrowser-Token") != "secret" {
			t.Errorf("missing token")
		}
		var body struct {
			Updates []struct {
				Path       string `json:"Path"`
				UpdateType string `json:"UpdateType"`
			} `json:"Updates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if len(body.Updates) != 1 || body.Updates[0].Path != "/media/Movie/Movie.mkv" || body.Updates[0].UpdateType != "Modified" {
			t.Errorf("updates: %+v", body.Updates)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})})
	if err := s.Configure(Config{Enabled: true, URL: "http://jellyfin.local", APIKey: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshMediaItems(t.Context(), []int64{1, 2}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls %d", calls.Load())
	}
}

func TestRefreshRetriesWithoutTouchingFiles(t *testing.T) {
	var calls atomic.Int32
	s := New(nil, nil)
	s.SetHTTPClient(&http.Client{Transport: roundTrip(func(_ *http.Request) (*http.Response, error) {
		if calls.Add(1) < 3 {
			return &http.Response{StatusCode: http.StatusBadGateway, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})})
	s.Configure(Config{Enabled: true, URL: "http://jellyfin.local", APIKey: "secret"})
	if err := s.RefreshPaths(t.Context(), []string{"/media/Movie/Movie.nfo", "/media/Movie/Movie.nfo"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls %d", calls.Load())
	}
}

func TestFailedRefreshLeavesLocalFileUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Movie.nfo")
	original := []byte("<movie><title>Local</title></movie>")
	if err := os.WriteFile(path, original, 0o640); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil)
	s.SetHTTPClient(&http.Client{Transport: roundTrip(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusBadGateway, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})})
	if err := s.Configure(Config{Enabled: true, URL: "http://jellyfin.local", APIKey: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshPaths(t.Context(), []string{path}); err == nil {
		t.Fatal("expected failed refresh")
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != string(original) {
		t.Fatalf("refresh changed local file: %q", contents)
	}
}

func TestDisabledRefreshIsNoOp(t *testing.T) {
	s := New(nil, nil)
	if err := s.Configure(Config{}); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshPaths(t.Context(), []string{"/media/Movie/Movie.nfo"}); err != nil {
		t.Fatal(err)
	}
}

func TestConfigureRejectsCredentialsAndUnsupportedURLs(t *testing.T) {
	s := New(nil, nil)
	for _, config := range []Config{
		{Enabled: true, URL: "", APIKey: "secret"},
		{Enabled: true, URL: "ftp://jellyfin.local", APIKey: "secret"},
		{Enabled: true, URL: "https://user@example.com", APIKey: "secret"},
		{Enabled: true, URL: "https://jellyfin.local/#fragment", APIKey: "secret"},
		{Enabled: true, URL: "https://jellyfin.local?view=all", APIKey: "secret"},
		{Enabled: true, URL: "https://jellyfin.local", APIKey: ""},
	} {
		if err := s.Configure(config); err != ErrInvalidConfiguration {
			t.Fatalf("config %+v accepted with %v", config, err)
		}
	}
	if err := s.Configure(Config{Enabled: true, URL: "https://jellyfin.local/", APIKey: "secret"}); err != nil {
		t.Fatal(err)
	}
	view := s.View()
	if !view.Enabled || view.URL != "https://jellyfin.local" || !view.APIKeyConfigured {
		t.Fatalf("unexpected view: %+v", view)
	}
}
