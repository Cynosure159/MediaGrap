package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mediagrap/mediagrap/internal/nfo"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func movieLocksFixture(t *testing.T, provider Provider) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	media := filepath.Join(root, "Movie.mkv")
	if err := os.WriteFile(media, []byte("synthetic video"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "movie-locks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Movies',?)`, root); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie.mkv','Movie',15,'now')`); err != nil {
		t.Fatal(err)
	}
	return NewService(db, provider), media
}

func movieLocksDetails() Details {
	year, runtime, votes, rating := 2025, 120, 500, 9.0
	return Details{Candidate: Candidate{ID: "42", Title: "Provider title", OriginalTitle: "Provider original", Year: &year, Overview: "Provider plot", PosterURL: "https://image.tmdb.org/t/p/original/provider.jpg"}, Runtime: &runtime, Genres: []string{"Provider genre"}, BackdropURL: "https://image.tmdb.org/t/p/original/backdrop.jpg", Rating: &rating, Votes: &votes, ContentRating: "PG", Directors: []string{"Provider director"}, Writers: []string{"Provider writer"}, Studios: []string{"Provider studio"}, Cast: []Person{{Name: "Provider actor", Role: "Role"}}}
}

func movieRecordJSON(t *testing.T, record Record) map[string]any {
	t.Helper()
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMovieLocksProviderReplacementEveryField(t *testing.T) {
	service, _ := movieLocksFixture(t, staticMovieProvider{details: movieLocksDetails()})
	providerRecord, err := service.Select(t.Context(), 1, "42")
	if err != nil {
		t.Fatal(err)
	}
	year, runtime, votes, rating := 1990, 90, 100, 4.0
	zero, zeroRating := 0, 0.0
	for _, saved := range []Record{
		{Title: "Saved title", OriginalTitle: "Saved original", Year: &year, Overview: "Saved plot", RuntimeMinutes: &runtime, Genres: []string{"Saved genre", "Second"}, PosterURL: "saved-poster", BackdropURL: "saved-backdrop", Rating: &rating, Votes: &votes, ContentRating: "Saved certification", Directors: []string{"Saved director"}, Writers: []string{"Saved writer"}, Studios: []string{"Saved studio"}, Cast: []Person{{Name: "Saved actor", Role: "Saved role", ProfileURL: "saved-thumb"}}},
		{Title: "Required title", Year: &zero, RuntimeMinutes: &zero, Rating: &zeroRating, Votes: &zero},
		{Title: "Required title"}, // NULL numeric fields and empty text/lists remain empty.
	} {
		for _, field := range movieLockFields {
			t.Run(field.name, func(t *testing.T) {
				saved.MediaItemID = 1
				saved.LockedFields = []string{field.name}
				before, err := service.Save(t.Context(), saved)
				if err != nil {
					t.Fatal(err)
				}
				got, err := service.Select(t.Context(), 1, "42")
				if err != nil {
					t.Fatal(err)
				}
				wantJSON, gotJSON, savedJSON := movieRecordJSON(t, providerRecord), movieRecordJSON(t, got), movieRecordJSON(t, before)
				wantJSON[field.name] = savedJSON[field.name]
				wantJSON["lockedFields"] = savedJSON["lockedFields"]
				delete(wantJSON, "updatedAt")
				delete(gotJSON, "updatedAt")
				if !reflect.DeepEqual(gotJSON, wantJSON) {
					t.Fatalf("replacement mismatch for %s: got %#v want %#v", field.name, gotJSON, wantJSON)
				}
			})
		}
	}
}

func TestMovieLocksManualEditUnlockAndValidation(t *testing.T) {
	service, _ := movieLocksFixture(t, staticMovieProvider{details: movieLocksDetails()})
	saved, err := service.Save(t.Context(), Record{MediaItemID: 1, Title: "Saved", LockedFields: []string{"title", "overview", "title"}})
	if err != nil || !reflect.DeepEqual(saved.LockedFields, []string{"title", "overview"}) {
		t.Fatalf("stable dedup: %+v %v", saved, err)
	}
	saved.Title, saved.Overview, saved.LockedFields = "Manual override", "New plot", nil
	saved, err = service.Save(t.Context(), saved)
	if err != nil || saved.Title != "Manual override" || len(saved.LockedFields) != 2 {
		t.Fatalf("manual override/omitted locks: %+v %v", saved, err)
	}
	for _, name := range []string{"Title", " title", "runtime", "posterURL", "provider", "providerId", "mediaItemId", "updatedAt", "lockedFields", "unknown", ""} {
		invalid := saved
		invalid.Title, invalid.LockedFields = "Must not persist", []string{name}
		if _, err := service.Save(t.Context(), invalid); err == nil || !strings.Contains(err.Error(), "unknown movie locked field") {
			t.Fatalf("accepted invalid lock %q: %v", name, err)
		}
	}
	got, err := service.Record(t.Context(), 1)
	if err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("invalid request changed data: %+v %v", got, err)
	}
	saved.LockedFields = []string{"overview"} // Explicit subset unlocks title only.
	if _, err := service.Save(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	got, err = service.Select(t.Context(), 1, "42")
	if err != nil || got.Title != "Provider title" || got.Overview != "New plot" {
		t.Fatalf("partial unlock: %+v %v", got, err)
	}
	got.LockedFields = []string{}
	if _, err := service.Save(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	got, err = service.Select(t.Context(), 1, "42")
	if err != nil || got.Overview != "Provider plot" || got.LockedFields == nil || len(got.LockedFields) != 0 {
		t.Fatalf("unlock all: %+v %v", got, err)
	}
}

type blockingMovieProvider struct {
	staticMovieProvider
	started chan struct{}
	release chan struct{}
}

func (p blockingMovieProvider) Movie(ctx context.Context, _ string) (Details, error) {
	close(p.started)
	select {
	case <-p.release:
		return p.details, nil
	case <-ctx.Done():
		return Details{}, ctx.Err()
	}
}

func TestMovieLocksConcurrentSaveDuringProviderFetchAndNFO(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	provider := blockingMovieProvider{staticMovieProvider: staticMovieProvider{details: movieLocksDetails()}, started: make(chan struct{}), release: make(chan struct{})}
	service, media := movieLocksFixture(t, provider)
	if _, err := service.Save(ctx, Record{MediaItemID: 1, Title: "Old", Overview: "Old plot", LockedFields: []string{"overview"}}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := service.SelectAndWrite(ctx, 1, "42", media, true, func(path string) bool { return filepath.Dir(path) == filepath.Dir(media) })
		result <- err
	}()
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// A separate service/repository proves this is not merely a local mutex.
	writer := NewService(service.db, nil)
	zero := 0
	if _, err := writer.Save(ctx, Record{MediaItemID: 1, Title: "Latest & locked", Votes: &zero, Genres: []string{}, LockedFields: []string{"title", "originalTitle", "year", "votes", "genres", "cast"}}); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	got, err := writer.Record(ctx, 1)
	if err != nil || got.Title != "Latest & locked" || got.OriginalTitle != "" || got.Year != nil || got.Votes == nil || *got.Votes != 0 || len(got.Genres) != 0 || len(got.Cast) != 0 || got.Overview != "Provider plot" || len(got.LockedFields) != 6 {
		t.Fatalf("latest locks not honored: %+v %v", got, err)
	}
	data, err := os.ReadFile(strings.TrimSuffix(media, ".mkv") + ".nfo")
	if err != nil {
		t.Fatal(err)
	}
	movie, err := nfo.ParseMovie(data)
	if err != nil || movie.Title != got.Title || movie.Plot != got.Overview || movie.Year != nil || movie.Votes == nil || *movie.Votes != 0 || len(movie.Genres) != 0 || len(movie.Cast) != 0 || movie.TMDbID != "42" {
		t.Fatalf("locked NFO: %+v %v\n%s", movie, err, data)
	}
	if !strings.Contains(string(data), "Latest &amp; locked") || strings.Contains(string(data), "Provider actor") {
		t.Fatalf("unexpected XML: %s", data)
	}
	var audits int
	if err := service.db.QueryRow(`SELECT count(*) FROM audit_entries WHERE action IN ('nfo.preview','nfo.apply') AND media_item_id=1`).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("expected preview/apply audit: %d %v", audits, err)
	}
}

type saveAfterMovieReplacement struct {
	Repository
	after func()
}

func (r saveAfterMovieReplacement) SaveMovieSelection(ctx context.Context, record Record, plans []WritePlan) (Record, error) {
	saved, err := r.Repository.SaveMovieSelection(ctx, record, plans)
	if err == nil {
		r.after()
	}
	return saved, err
}

func TestMovieLocksSelectAndWriteDoesNotResaveSnapshot(t *testing.T) {
	service, media := movieLocksFixture(t, staticMovieProvider{details: movieLocksDetails()})
	writer := NewService(service.db, nil)
	service.repo = saveAfterMovieReplacement{Repository: service.repo, after: func() {
		if _, err := writer.Save(t.Context(), Record{MediaItemID: 1, Title: "Later manual save", LockedFields: []string{"title"}}); err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := service.SelectAndWrite(t.Context(), 1, "42", media, true, func(path string) bool { return filepath.Dir(path) == filepath.Dir(media) }); !errors.Is(err, ErrNFOStale) {
		t.Fatalf("expected stale plan after concurrent edit: %v", err)
	}
	if _, err := os.Stat(strings.TrimSuffix(media, ".mkv") + ".nfo"); !os.IsNotExist(err) {
		t.Fatalf("stale snapshot published: %v", err)
	}
	got, err := writer.Record(t.Context(), 1)
	if err != nil || got.Title != "Later manual save" || !reflect.DeepEqual(got.LockedFields, []string{"title"}) {
		t.Fatalf("preview re-saved stale snapshot: %+v %v", got, err)
	}
}

func TestMovieLocksPreparedScanPreservesSavedData(t *testing.T) {
	service, media := movieLocksFixture(t, staticMovieProvider{details: movieLocksDetails()})
	if err := os.WriteFile(strings.TrimSuffix(media, ".mkv")+".nfo", []byte(`<movie><title>Local import</title><plot>Local plot</plot></movie>`), 0600); err != nil {
		t.Fatal(err)
	}
	prepared, found, err := service.PrepareExistingNFO(t.Context(), 1, media)
	if err != nil || !found {
		t.Fatalf("prepare: %t %v", found, err)
	}
	if _, err := service.Save(t.Context(), Record{MediaItemID: 1, Title: "Saved", Overview: "", LockedFields: []string{"overview"}}); err != nil {
		t.Fatal(err)
	}
	selected, err := service.Select(t.Context(), 1, "42")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.HydratePreparedNFO(t.Context(), prepared); err != nil {
		t.Fatal(err)
	}
	got, err := service.Record(t.Context(), 1)
	if err != nil || !reflect.DeepEqual(got, selected) || got.Overview != "" {
		t.Fatalf("scan replaced saved locks/values: %+v %v", got, err)
	}
}

func TestMovieLocksConcurrentRepositorySaveReplacement(t *testing.T) {
	service, _ := movieLocksFixture(t, nil)
	manualRepo, providerRepo := NewRepository(service.db), NewRepository(service.db)
	for attempt := 0; attempt < 30; attempt++ {
		if err := manualRepo.SaveRecord(t.Context(), Record{MediaItemID: 1, Title: "Old", LockedFields: []string{}}); err != nil {
			t.Fatal(err)
		}
		start, results := make(chan struct{}), make(chan error, 2)
		go func() {
			<-start
			results <- manualRepo.SaveRecord(t.Context(), Record{MediaItemID: 1, Title: "Latest", LockedFields: []string{"title", "overview"}})
		}()
		go func() {
			<-start
			_, err := providerRepo.ReplaceMovieRecord(t.Context(), Record{MediaItemID: 1, Title: "Provider", Overview: "Provider plot"})
			results <- err
		}()
		close(start)
		for range 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		got, err := manualRepo.GetRecord(t.Context(), 1)
		if err != nil || got.Title != "Latest" || got.Overview != "" || !reflect.DeepEqual(got.LockedFields, []string{"title", "overview"}) {
			t.Fatalf("racing replacement overwrote latest locked values: %+v %v", got, err)
		}
	}
}

func TestMovieLocksCandidateWriteStillValidatesTarget(t *testing.T) {
	for _, mode := range []string{"read-only", "outside-allowlist", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			service, media := movieLocksFixture(t, staticMovieProvider{details: movieLocksDetails()})
			if _, err := service.Save(t.Context(), Record{MediaItemID: 1, Title: "Locked", LockedFields: []string{"title"}}); err != nil {
				t.Fatal(err)
			}
			target := strings.TrimSuffix(media, ".mkv") + ".nfo"
			outside := filepath.Join(t.TempDir(), "outside.nfo")
			original := []byte("synthetic existing content")
			if err := os.WriteFile(outside, original, 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "symlink" {
				if err := os.Symlink(outside, target); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := service.SelectAndWrite(t.Context(), 1, "42", media, mode != "read-only", func(path string) bool {
				return mode != "outside-allowlist" && filepath.Dir(path) == filepath.Dir(media)
			}); err == nil {
				t.Fatal("unsafe candidate write accepted")
			}
			got, err := service.Record(t.Context(), 1)
			if err != nil || got.Title != "Locked" || got.ProviderID != "" {
				t.Fatalf("invalid target changed metadata: %+v %v", got, err)
			}
			if content, err := os.ReadFile(outside); err != nil || string(content) != string(original) {
				t.Fatalf("symlink destination changed: %s %v", content, err)
			}
			if mode != "symlink" {
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Fatalf("unsafe target written: %v", err)
				}
			}
			var count int
			if err := service.db.QueryRow(`SELECT count(*) FROM audit_entries WHERE action='nfo.apply'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("unsafe write reported as applied: %d %v", count, err)
			}
		})
	}
}

func TestMovieSelectionRejectsIncompletePlansBeforeReplacement(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"preview_audit", ErrNFOAudit},
		{"oversized_nfo", ErrNFOConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			details := movieLocksDetails()
			if tc.want == ErrNFOConflict {
				details.Overview = strings.Repeat("&", tvNFOLimit/5)
			}
			service, media := movieLocksFixture(t, staticMovieProvider{details: details})
			ctx := t.Context()
			before, err := service.Save(ctx, Record{MediaItemID: 1, Title: "Manual", Overview: "Saved plot", LockedFields: []string{"title"}})
			if err != nil {
				t.Fatal(err)
			}
			target := strings.TrimSuffix(media, ".mkv") + ".nfo"
			const original = "<movie><title>Original</title></movie>"
			if err := os.WriteFile(target, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.want == ErrNFOAudit {
				if _, err := service.db.Exec(`CREATE TRIGGER fail_preview BEFORE INSERT ON audit_entries
					WHEN NEW.action='nfo.preview' BEGIN SELECT RAISE(ABORT,'no preview audit'); END`); err != nil {
					t.Fatal(err)
				}
			}
			_, err = service.SelectAndWrite(ctx, 1, "42", media, true, func(path string) bool {
				return filepath.Dir(path) == filepath.Dir(media)
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("selection error: got %v, want %v", err, tc.want)
			}
			after, err := service.Record(ctx, 1)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("selection changed saved metadata: %+v %v", after, err)
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != original {
				t.Fatalf("selection changed the sidecar: %d bytes %v", len(data), err)
			}
			var count int
			if err := service.db.QueryRow(`SELECT (SELECT count(*) FROM write_plans)+(SELECT count(*) FROM audit_entries WHERE action='nfo.preview')`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("partial plans or audits: %d %v", count, err)
			}
		})
	}
}
