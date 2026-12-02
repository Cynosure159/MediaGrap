package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type tvRootProvider struct{}

func (tvRootProvider) SearchMovies(context.Context, string, *int) ([]metadata.Candidate, error) {
	return nil, nil
}
func (tvRootProvider) Movie(context.Context, string) (metadata.Details, error) {
	return metadata.Details{}, nil
}
func (tvRootProvider) SearchTV(context.Context, string, *int) ([]metadata.Candidate, error) {
	return nil, nil
}
func (tvRootProvider) TV(context.Context, string) (metadata.TVDetails, error) {
	return metadata.TVDetails{}, nil
}
func (tvRootProvider) TVSeason(context.Context, string, int) ([]metadata.TVEpisodeDetails, error) {
	return []metadata.TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Remote episode"}}, nil
}

type tvRootRunner struct {
	*Service
	handler func(context.Context, jobs.Job, func(int, string)) error
}

func (r *tvRootRunner) RegisterJobHandler(_ string, h func(context.Context, jobs.Job, func(int, string)) error) {
	r.handler = h
}

type tvRootFixture struct {
	db      *sql.DB
	runner  *tvRootRunner
	service *metadata.TVJobService
	anchor  string
	source  string
}

func newTVRootFixture(t *testing.T, alias bool) *tvRootFixture {
	t.Helper()
	anchor := filepath.Join(t.TempDir(), "trusted")
	source := filepath.Join(anchor, "parent", "source")
	if err := os.MkdirAll(filepath.Join(source, "Show", "Season 01"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "Show", "Season 01", "Show.S01E01.mkv"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if alias {
		link := filepath.Join(t.TempDir(), "trusted-alias")
		if err := os.Symlink(anchor, link); err != nil {
			t.Fatal(err)
		}
		anchor = link
		source = filepath.Join(link, "parent", "source")
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "tv-roots.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	f := &tvRootFixture{db: db, anchor: anchor, source: source}
	f.runner = &tvRootRunner{Service: NewService(db, []string{anchor})}
	f.service = metadata.NewTVJobService(db, metadata.NewService(db, tvRootProvider{}), f.runner, nil)
	f.exec(t, `INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`, source)
	f.exec(t, `INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`)
	f.exec(t, `INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`)
	f.exec(t, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Show/Season 01/Show.S01E01.mkv','Synthetic',9,'2026')`)
	f.exec(t, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(1,1,1,1,1,1,'Synthetic')`)
	f.exec(t, `INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Saved show')`)
	return f
}
func (f *tvRootFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatal(err)
	}
}
func (f *tvRootFixture) run(t *testing.T, id int64) error {
	t.Helper()
	f.exec(t, `UPDATE jobs SET state='running' WHERE id=?`, id)
	job, err := f.runner.Job(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	err = f.runner.handler(t.Context(), job, func(int, string) {})
	state := "succeeded"
	if err != nil {
		state = "failed"
	}
	f.exec(t, `UPDATE jobs SET state=? WHERE id=?`, state, id)
	return err
}
func (f *tvRootFixture) assertNoWrites(t *testing.T, source string) {
	t.Helper()
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM tv_episode_metadata`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("metadata written: %d %v", count, err)
	}
	for _, file := range []string{"season.nfo", "Show.S01E01.nfo"} {
		if _, err := os.Stat(filepath.Join(source, "Show", "Season 01", file)); !os.IsNotExist(err) {
			t.Fatalf("unexpected NFO %s: %v", file, err)
		}
	}
}
func TestTVJobRootTrustedStartupAliasAndOrdinaryRoot(t *testing.T) {
	for _, alias := range []bool{false, true} {
		name := "ordinary"
		if alias {
			name = "startup_alias"
		}
		t.Run(name, func(t *testing.T) {
			f := newTVRootFixture(t, alias)
			result, err := f.service.Enqueue(t.Context(), 1, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.run(t, result.Job.ID); err != nil {
				t.Fatal(err)
			}
			result, err = f.service.Result(t.Context(), result.Job.ID)
			if err != nil || result.Counts["succeeded"] != 2 {
				t.Fatalf("result: %+v %v", result, err)
			}
			for _, target := range result.Targets {
				if _, err = os.Stat(filepath.Join(f.source, target.TargetPath)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestTVJobRootEnqueueRejectsAncestorSymlink(t *testing.T) {
	for _, inside := range []bool{false, true} {
		name := "outside"
		if inside {
			name = "inside"
		}
		t.Run(name, func(t *testing.T) {
			f := newTVRootFixture(t, false)
			destination := filepath.Join(t.TempDir(), "moved-parent")
			if inside {
				destination = filepath.Join(f.anchor, "moved-parent")
			}
			if err := os.Rename(filepath.Dir(f.source), destination); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(destination, filepath.Dir(f.source)); err != nil {
				t.Fatal(err)
			}
			if _, err := f.service.Enqueue(t.Context(), 1, 1); err == nil {
				t.Fatal("ancestor symlink authorized")
			}
			f.assertNoWrites(t, filepath.Join(destination, "source"))
			var count int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("job inserted: %d %v", count, err)
			}
		})
	}
}
func TestTVJobRootExecutionAndRetryRejectAncestorSwap(t *testing.T) {
	for _, swapAnchor := range []bool{false, true} {
		name := "source_ancestor"
		if swapAnchor {
			name = "trusted_anchor"
		}
		t.Run(name, func(t *testing.T) {
			f := newTVRootFixture(t, false)
			result, err := f.service.Enqueue(t.Context(), 1, 1)
			if err != nil {
				t.Fatal(err)
			}
			original := filepath.Dir(f.source)
			outside := filepath.Join(t.TempDir(), "moved")
			outsideSource := filepath.Join(outside, "source")
			if swapAnchor {
				original = f.anchor
				outsideSource = filepath.Join(outside, "parent", "source")
			}
			// Move the original directories, preserving the frozen source inode. A
			// compare-only absolute reopen would accept this escape through the link.
			if err = os.Rename(original, outside); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(outside, original); err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if err = f.run(t, result.Job.ID); err == nil {
					t.Fatal("ancestor swap executed")
				}
				f.assertNoWrites(t, outsideSource)
				result, err = f.service.Result(t.Context(), result.Job.ID)
				if err != nil || result.Counts["failed"] != 2 {
					t.Fatalf("result: %+v %v", result, err)
				}
				if attempt == 0 {
					if _, err = f.service.RetryFailed(t.Context(), result.Job.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestTVJobRootOpenedHandleDoesNotFollowLaterAncestorSwap(t *testing.T) {
	f := newTVRootFixture(t, false)
	root, err := f.runner.OpenTVJobRoot(f.source)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	outside := filepath.Join(t.TempDir(), "outside")
	if err = os.MkdirAll(outside, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Dir(f.source)
	if err = os.Rename(original, original+"-original"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, original); err != nil {
		t.Fatal(err)
	}
	// The pinned handle still names the originally authorized directory; a new
	// acquisition must reject the replaced ancestry instead of following it.
	if _, err = root.Stat("Show/Season 01/Show.S01E01.mkv"); err != nil {
		t.Fatal(err)
	}
	if reopened, err := f.runner.OpenTVJobRoot(f.source); err == nil {
		reopened.Close()
		t.Fatal("reopen followed swapped ancestry")
	}
	f.assertNoWrites(t, outside)
}
