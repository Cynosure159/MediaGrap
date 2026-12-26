package metadata

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMovieNFORejectsVideoChangedDuringSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	provider := blockingMovieProvider{staticMovieProvider: staticMovieProvider{details: movieLocksDetails()}, started: make(chan struct{}), release: make(chan struct{})}
	s, path := movieLocksFixture(t, provider)
	if _, err := s.Save(ctx, Record{MediaItemID: 1, Title: "Manual"}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.SelectAndWrite(ctx, 1, "42", path, true, func(string) bool { return true })
		result <- err
	}()
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	modified := time.Unix(123456789, 0)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	if err := <-result; !errors.Is(err, ErrNFOStale) {
		t.Fatalf("expected stale selection, got %v", err)
	}
	if saved, err := s.Record(ctx, 1); err != nil || saved.Title != "Manual" {
		t.Fatalf("manual metadata changed: %+v %v", saved, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "Movie.nfo")); !os.IsNotExist(err) {
		t.Fatalf("unexpected NFO: %v", err)
	}
}

func TestMovieNFORetryAfterSave(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory modes are bypassed by root")
	}
	for _, change := range []string{"no_second_save", "file_changed", "video_changed", "library_changed"} {
		t.Run(change, func(t *testing.T) {
			s, original := movieLocksFixture(t, nil)
			dir := filepath.Join(filepath.Dir(original), "Film")
			path := dir + "/Movie.mkv"
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(original, path); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec("UPDATE media_items SET relative_path='Film/Movie.mkv' WHERE id=1"); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			p, err := s.Preview(ctx, Record{MediaItemID: 1, Title: "Saved"}, path, true)
			if err != nil {
				t.Fatal(err)
			}
			allowed := func(target string) bool { return target == dir+"/Movie.nfo" }
			if err := os.Chmod(dir, 0555); err != nil {
				t.Fatal(err)
			}
			first, err := s.Apply(ctx, p.ID, allowed)
			if err2 := os.Chmod(dir, 0700); err2 != nil {
				t.Fatal(err2)
			}
			if !errors.Is(err, ErrNFOWrite) || !first.MetadataSaved || first.NFOWritten || !first.Retryable {
				t.Fatalf("partial result: %+v %v", first, err)
			}
			if got, err := s.Record(ctx, 1); err != nil || got.Title != "Saved" {
				t.Fatalf("saved data missing: %+v %v", got, err)
			}
			if _, err := os.Stat(p.TargetPath); !os.IsNotExist(err) {
				t.Fatalf("unexpected file: %v", err)
			}
			switch change {
			case "library_changed":
				if _, err := s.Save(ctx, Record{MediaItemID: 1, Title: "New"}); err != nil {
					t.Fatal(err)
				}
			case "file_changed":
				if err := os.WriteFile(p.TargetPath, []byte("New"), 0600); err != nil {
					t.Fatal(err)
				}
			case "video_changed":
				if err := os.Truncate(path, 1); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.db.Exec("CREATE TRIGGER no_save BEFORE UPDATE ON media_metadata BEGIN SELECT RAISE(ABORT,'unexpected repeated save'); END;"); err != nil {
				t.Fatal(err)
			}
			again, err := s.Apply(ctx, p.ID, allowed)
			if change == "no_second_save" {
				if err != nil || !again.NFOWritten || again.Retryable {
					t.Fatalf("retry: %+v %v", again, err)
				}
				if data, err := os.ReadFile(p.TargetPath); err != nil || string(data) != p.Content {
					t.Fatalf("retry bytes: %q %v", data, err)
				}
			} else {
				if !errors.Is(err, ErrNFOStale) || again.Retryable {
					t.Fatalf("stale retry: %+v %v", again, err)
				}
				if change == "file_changed" {
					if data, err := os.ReadFile(p.TargetPath); err != nil || string(data) != "New" {
						t.Fatalf("manual edit lost: %q %v", data, err)
					}
				} else {
					if _, err := os.Stat(p.TargetPath); !os.IsNotExist(err) {
						t.Fatalf("unexpected file: %v", err)
					}
				}
			}
		})
	}
}

func TestMovieNFOPreviewBaselines(t *testing.T) {
	for _, change := range []string{"cancel", "other_preview_first", "external_same_size", "db_only", "audit_failed_after_file"} {
		t.Run(change, func(t *testing.T) {
			s, path := movieLocksFixture(t, nil)
			target := strings.TrimSuffix(path, ".mkv") + ".nfo"
			original := "<movie><title>2019</title></movie>"
			write := func(content string) {
				if err := os.WriteFile(target, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(original)
			ctx := t.Context()
			allowed := func(p string) bool { return p == target }
			save := func(title string) {
				if _, err := s.Save(ctx, Record{MediaItemID: 1, Title: title, LockedFields: []string{"title"}}); err != nil {
					t.Fatal(err)
				}
			}
			save("Saved")
			preview := func(title string) WritePlan {
				p, err := s.Preview(ctx, Record{MediaItemID: 1, Title: title, Overview: "Bill & Ted"}, path, true)
				if err != nil {
					t.Fatal(err)
				}
				if p.Original != original || !p.WillReplace || p.TargetPath != target || !strings.Contains(p.Content, "Bill &amp; Ted") {
					t.Fatalf("wrong preview %v", p)
				}
				return p
			}
			verify := func(title, expected string) {
				got, err := s.Record(ctx, 1)
				if err != nil || got.Title != title || len(got.LockedFields) != 1 || got.LockedFields[0] != "title" {
					t.Fatalf("wrong saved metadata: %+v, %v", got, err)
				}
				data, err := os.ReadFile(target)
				if err != nil || string(data) != expected {
					t.Fatalf("wrong NFO: %q, %v", data, err)
				}
			}
			a := preview("Title A")
			verify("Saved", original)
			switch change {
			case "cancel":
				return
			case "other_preview_first":
				b := preview("Title B")
				if _, err := s.Apply(ctx, b.ID, allowed); err != nil {
					t.Fatal(err)
				}
				if _, err := s.Apply(ctx, a.ID, allowed); !errors.Is(err, ErrNFOStale) {
					t.Fatalf("old plan accepted: %v", err)
				}
				verify("Title B", b.Content)
			case "external_same_size":
				modified := strings.Replace(original, "2019", "2022", 1)
				write(modified)
				if _, err := s.Apply(ctx, a.ID, allowed); !errors.Is(err, ErrNFOStale) {
					t.Fatalf("file overwritten: %v", err)
				}
				verify("Saved", modified)
			case "db_only":
				// Keep the exact updated_at to exercise same-second changes.
				if _, err := s.db.Exec("UPDATE media_metadata SET title='Manual' WHERE media_item_id=1"); err != nil {
					t.Fatal(err)
				}
				if _, err := s.Apply(ctx, a.ID, allowed); !errors.Is(err, ErrNFOStale) {
					t.Fatalf("data overwritten: %v", err)
				}
				verify("Manual", original)
			case "audit_failed_after_file":
				refresher := &refreshSpy{}
				s.SetMediaRefresher(refresher)
				if _, err := s.db.Exec("CREATE TRIGGER stop_apply BEFORE INSERT ON audit_entries WHEN NEW.action='nfo.apply' BEGIN SELECT RAISE(ABORT,'synthetic audit unavailable'); END;"); err != nil {
					t.Fatal(err)
				}
				p, err := s.Apply(ctx, a.ID, allowed)
				if !errors.Is(err, ErrNFOAudit) || !errors.Is(err, ErrNFOReview) || !p.NFOWritten || !p.MetadataSaved || p.Retryable {
					t.Fatalf("bad outcome: %+v %v", p, err)
				}
				if len(refresher.media) != 1 || refresher.media[0] != 1 {
					t.Fatalf("written file was not refreshed after audit failure: %v", refresher.media)
				}
				verify("Title A", a.Content)
				if _, err := s.Apply(ctx, a.ID, allowed); !errors.Is(err, ErrNFOReview) {
					t.Fatalf("ambiguous write replayed: %v", err)
				}
			}
		})
	}
}
