package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/nfo"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type tvJobProvider struct {
	staticTVProvider
	calls atomic.Int32
	fetch func(context.Context) ([]TVEpisodeDetails, error)
}

func (p *tvJobProvider) TVSeason(ctx context.Context, _ string, _ int) ([]TVEpisodeDetails, error) {
	p.calls.Add(1)
	return p.fetch(ctx)
}

type tvTestRunner struct {
	service *jobs.Service
	root    string
	allowed func(string) bool
}

func (r *tvTestRunner) RegisterJobHandler(kind string, h func(context.Context, jobs.Job, func(int, string)) error) {
	r.service.RegisterHandler(kind, h)
}
func (r *tvTestRunner) Job(ctx context.Context, id int64) (jobs.Job, error) {
	return r.service.Get(ctx, id)
}
func (r *tvTestRunner) OpenTVJobRoot(path string) (*os.Root, error) {
	if !r.Allowed(path) {
		return nil, ErrTVJobConflict
	}
	return os.OpenRoot(path)
}
func (r *tvTestRunner) Allowed(path string) bool {
	if r.allowed != nil {
		return r.allowed(path)
	}
	return path == r.root || strings.HasPrefix(path, r.root+string(filepath.Separator))
}

type tvJobFixture struct {
	s      *TVJobService
	db     *sql.DB
	root   string
	p      *tvJobProvider
	runner *tvTestRunner
}

func newTVJobFixture(t *testing.T, n int) *tvJobFixture {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "tv-jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	f := &tvJobFixture{db: db, root: root}
	f.exec(t, `INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`, root)
	f.exec(t, `INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`)
	f.exec(t, `INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`)
	f.exec(t, `INSERT INTO tv_metadata(show_id,provider,provider_id,title) VALUES(1,'tmdb','42','Saved show')`)
	f.exec(t, `INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title) VALUES(1,2,1,'Other season')`)
	if err = os.MkdirAll(filepath.Join(root, "Show", "Season 01"), 0700); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		path := fmt.Sprintf("Show/Season 01/Show.S01E%02d.mkv", i)
		if err = os.WriteFile(filepath.Join(root, path), []byte("synthetic video"), 0600); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,1,?,'Synthetic',15,'2026-01-01')`, i, path)
		f.exec(t, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,1,1,1,?,?,'Synthetic')`, i, i, i)
	}
	f.p = &tvJobProvider{}
	f.p.fetch = func(context.Context) ([]TVEpisodeDetails, error) {
		eps := []TVEpisodeDetails{}
		for i := 1; i <= n; i++ {
			eps = append(eps, TVEpisodeDetails{SeasonNumber: 1, EpisodeNumber: i, Title: fmt.Sprintf("Remote %d", i)})
		}
		return eps, nil
	}
	f.runner = &tvTestRunner{service: jobs.NewService(db, nil), root: root}
	f.s = NewTVJobService(db, NewService(db, f.p), f.runner, nil)
	return f
}
func (f *tvJobFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatal(err)
	}
}
func (f *tvJobFixture) enqueue(t *testing.T) TVJobResult {
	t.Helper()
	r, err := f.s.Enqueue(t.Context(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func (f *tvJobFixture) result(t *testing.T, id int64) TVJobResult {
	t.Helper()
	r, err := f.s.Result(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func (f *tvJobFixture) run(t *testing.T, id int64, progress func(int, string)) error {
	t.Helper()
	f.exec(t, `UPDATE jobs SET state='running' WHERE id=?`, id)
	j, err := f.runner.Job(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if progress == nil {
		progress = func(int, string) {}
	}
	err = f.s.run(t.Context(), j, progress)
	state := "succeeded"
	if err != nil {
		state = "failed"
	}
	f.exec(t, `UPDATE jobs SET state=? WHERE id=? AND state='running'`, state, id)
	return err
}
func TestTVSeasonJobSharedSeasonTarget(t *testing.T) {
	for _, scenario := range []string{"at enqueue", "after enqueue", "after intent", "separate directories"} {
		t.Run(scenario, func(t *testing.T) {
			f := newTVJobFixture(t, 1)
			if err := os.Rename(filepath.Join(f.root, "Show/Season 01/Show.S01E01.mkv"), filepath.Join(f.root, "Show/Show.S01E01.mkv")); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE media_items SET relative_path='Show/Show.S01E01.mkv' WHERE id=1`)
			path := filepath.Join(f.root, "Show/season.nfo")
			original := `<season><season>1</season><title>First</title></season>`
			if scenario == "at enqueue" {
				original = `<season><season>2</season><title>Second</title></season>`
			}
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			addSeason := func(dir string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(f.root, dir), 0700); err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(dir, "Show.S02E01.mkv")
				if err := os.WriteFile(filepath.Join(f.root, file), []byte("synthetic video"), 0600); err != nil {
					t.Fatal(err)
				}
				f.exec(t, `INSERT INTO tv_seasons(id,show_id,season_number) VALUES(2,1,2)`)
				f.exec(t, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(2,1,?,'Synthetic',15,'2026-01-01')`, file)
				f.exec(t, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(2,1,2,2,1,1,'Synthetic')`)
			}
			switch scenario {
			case "at enqueue":
				addSeason("Show")
				if _, err := f.s.Enqueue(t.Context(), 1, 1); !errors.Is(err, ErrTVJobConflict) || !strings.Contains(err.Error(), "season.nfo") {
					t.Fatalf("expected shared season conflict: %v", err)
				}
			case "after enqueue", "after intent":
				job := f.enqueue(t)
				addSeason("Show")
				if scenario == "after intent" {
					// A scan makes the other season visible after the initial target check.
					f.exec(t, `UPDATE media_items SET missing=1 WHERE id=2`)
					f.exec(t, `CREATE TRIGGER reveal_season AFTER INSERT ON audit_entries
						WHEN NEW.action='tv.season_job.plan' AND NEW.target_path='Show/season.nfo'
						BEGIN UPDATE media_items SET missing=0 WHERE id=2; END`)
				}
				if err := f.run(t, job.Job.ID, nil); err == nil {
					t.Fatal("published a newly shared season target")
				}
				result := f.result(t, job.Job.ID)
				season := result.Targets[0]
				if season.Status != "failed" || season.ErrorMessage != "shared_season_nfo" || season.MetadataSaved || season.NFOWritten || !result.RetryEligible || result.Targets[1].Status != "succeeded" {
					t.Fatalf("incorrect per-target outcome: %+v", result)
				}
			case "separate directories":
				addSeason("Show/Season 02")
				job := f.enqueue(t)
				if err := f.run(t, job.Job.ID, nil); err != nil || f.result(t, job.Job.ID).Counts["succeeded"] != 2 {
					t.Fatalf("distinct targets failed: %v", err)
				}
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "separate directories" {
				if !strings.Contains(string(got), "<title>Season 1</title>") {
					t.Fatalf("season not published: %s", got)
				}
			} else if string(got) != original {
				t.Fatalf("shared season overwritten: %s", got)
			}
		})
	}
}

func TestTVSeasonJobPublicationAndDurableRunner(t *testing.T) {
	f := newTVJobFixture(t, 2)
	f.exec(t, `UPDATE tv_seasons SET title='Winter',overview='Snow' WHERE show_id=1 AND season_number=1`)
	r := f.enqueue(t)
	if len(r.Targets) != 3 || r.Targets[0].Kind != "season" {
		t.Fatalf("targets: %+v", r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.runner.service.RunWorker(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r = f.result(t, r.Job.ID)
		if r.Job.State == jobs.StateSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.Job.State != jobs.StateSucceeded || r.Counts["succeeded"] != 3 || f.p.calls.Load() != 1 {
		t.Fatalf("result: %+v", r)
	}
	for _, target := range r.Targets {
		info, err := os.Stat(filepath.Join(f.root, target.TargetPath))
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Fatalf("new NFO mode: %v %v", info, err)
		}
		data, err := os.ReadFile(filepath.Join(f.root, target.TargetPath))
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind == "episode" {
			ep, err := nfo.ParseEpisode(data)
			if err != nil || ep.Title != fmt.Sprintf("Remote %d", target.EpisodeNumber) || ep.Season != 1 || ep.Episode != target.EpisodeNumber {
				t.Fatalf("episode round trip: %+v %v", ep, err)
			}
		} else if season, err := nfo.ParseSeason(data); err != nil || season.Season != 1 || season.Title != "Winter" || season.Plot != "Snow" {
			t.Fatalf("not season NFO: %s", data)
		}
		if !target.NFOWritten || target.MetadataSaved != (target.Kind == "episode") {
			t.Fatalf("flags: %+v", target)
		}
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM audit_entries WHERE action='tv.season_job.apply'`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("audits: %d %v", count, err)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM system_events WHERE event_type='job.succeeded'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("terminal outbox: %d", count)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM write_plans`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("actionable plans created: %d %v", count, err)
	}
	var title string
	if err := f.db.QueryRow(`SELECT title FROM tv_episode_metadata WHERE season_number=2`).Scan(&title); err != nil || title != "Other season" {
		t.Fatalf("other season changed: %s %v", title, err)
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), f.root) {
		t.Fatalf("host path leaked: %s", data)
	}
}
func TestTVSeasonJobFrozenIdentityRejectsTampering(t *testing.T) {
	cases := map[string]func(*testing.T, *tvJobFixture, TVJobResult){
		"missing_media": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			if err := os.Remove(filepath.Join(f.root, "Show/Season 01/Show.S01E01.mkv")); err != nil {
				t.Fatal(err)
			}
		},
		"replaced_media": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			path := filepath.Join(f.root, "Show/Season 01/Show.S01E01.mkv")
			info, _ := os.Stat(path)
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("synthetic video"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		},
		"symlink_media": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			path := filepath.Join(f.root, "Show/Season 01/Show.S01E01.mkv")
			os.Rename(path, path+".old")
			if err := os.Symlink(path+".old", path); err != nil {
				t.Fatal(err)
			}
		},
		"symlink_parent": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			path := filepath.Join(f.root, "Show/Season 01")
			os.Rename(path, path+".old")
			if err := os.Symlink(path+".old", path); err != nil {
				t.Fatal(err)
			}
		},
		"symlink_target": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			if err := os.Symlink(filepath.Join(f.root, "Show/Season 01/Show.S01E01.mkv"), filepath.Join(f.root, r.Targets[1].TargetPath)); err != nil {
				t.Fatal(err)
			}
		},
		"sidecar_conflict": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			if err := os.WriteFile(filepath.Join(f.root, r.Targets[1].TargetPath), []byte("external edit"), 0600); err != nil {
				t.Fatal(err)
			}
		},
		"indexed_path": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			f.exec(t, `UPDATE media_items SET relative_path='../escape.mkv' WHERE id=1`)
		},
		"source_disabled": func(t *testing.T, f *tvJobFixture, r TVJobResult) { f.exec(t, `UPDATE sources SET enabled=0`) },
		"source_deleted":  func(t *testing.T, f *tvJobFixture, r TVJobResult) { f.exec(t, `DELETE FROM sources`) },
		"provider_changed": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			f.exec(t, `UPDATE tv_metadata SET provider_id='99'`)
		},
		"show_path": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			f.exec(t, `UPDATE tv_shows SET relative_path='Another'`)
		},
		"read_only_parent": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			path := filepath.Join(f.root, "Show/Season 01")
			if err := os.Chmod(path, 0500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(path, 0700) })
		},
		"replaced_root": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			old := f.root + "-old"
			if err := os.Rename(f.root, old); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(f.root); os.Rename(old, f.root) })
			if err := os.Mkdir(f.root, 0700); err != nil {
				t.Fatal(err)
			}
		},
		"snapshot_corruption": func(t *testing.T, f *tvJobFixture, r TVJobResult) {
			f.exec(t, `UPDATE tv_season_job_targets SET snapshot_json='{}' WHERE target_id=2`)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newTVJobFixture(t, 1)
			r := f.enqueue(t)
			mutate(t, f, r)
			if err := f.run(t, r.Job.ID, nil); err == nil {
				t.Fatal("changed frozen identity succeeded")
			}
			var n int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM tv_episode_metadata WHERE season_number=1`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("unsafe metadata save: %d %v", n, err)
			}
		})
	}
}
func TestTVSeasonJobProviderChangeDuringFetch(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	fetch := f.p.fetch
	f.p.fetch = func(ctx context.Context) ([]TVEpisodeDetails, error) {
		f.exec(t, `UPDATE tv_metadata SET provider_id='changed',title='Concurrent edit'`)
		return fetch(ctx)
	}
	if err := f.run(t, r.Job.ID, nil); err == nil {
		t.Fatal("changed provider accepted")
	}
	r = f.result(t, r.Job.ID)
	if r.Counts["failed"] != 2 {
		t.Fatalf("result: %+v", r)
	}
}
func TestTVSeasonJobPartialSaveAndFailedOnlyRetry(t *testing.T) {
	f := newTVJobFixture(t, 2)
	r := f.enqueue(t)
	// Revoke authorization after episode metadata commits, before publication.
	f.runner.allowed = func(string) bool {
		var n int
		_ = f.db.QueryRow(`SELECT COUNT(*) FROM tv_season_job_targets WHERE target_id=2 AND metadata_saved=1`).Scan(&n)
		return n == 0
	}
	if err := f.run(t, r.Job.ID, nil); err == nil {
		t.Fatal("expected partial failure")
	}
	r = f.result(t, r.Job.ID)
	if r.Targets[0].Status != "succeeded" || r.Targets[1].Status != "failed" || !r.Targets[1].MetadataSaved || r.Targets[1].NFOWritten {
		t.Fatalf("partial flags: %+v", r)
	}
	before, err := os.Stat(filepath.Join(f.root, r.Targets[0].TargetPath))
	if err != nil {
		t.Fatal(err)
	}
	f.runner.allowed = nil
	if _, err = f.s.RetryFailed(t.Context(), r.Job.ID); err != nil {
		t.Fatal(err)
	}
	if err = f.run(t, r.Job.ID, nil); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(f.root, r.Targets[0].TargetPath))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
		t.Fatal("successful target repeated")
	}
	r = f.result(t, r.Job.ID)
	if r.Counts["succeeded"] != 3 || f.p.calls.Load() != 2 {
		t.Fatalf("retry: %+v", r)
	}
}
func TestTVSeasonJobProviderFailureAndRetryBounds(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	f.p.fetch = func(context.Context) ([]TVEpisodeDetails, error) {
		return nil, errors.New("https://secret-provider.invalid?api_key=secret")
	}
	for attempt := 0; attempt <= 2; attempt++ {
		if err := f.run(t, r.Job.ID, nil); err == nil {
			t.Fatal("expected provider failure")
		}
		r = f.result(t, r.Job.ID)
		if r.Counts["failed"] != 2 {
			t.Fatalf("result: %+v", r)
		}
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), "secret") {
			t.Fatal("provider error leaked")
		}
		_, err := f.s.RetryFailed(t.Context(), r.Job.ID)
		if (attempt < 2) != (err == nil) {
			t.Fatalf("retry %d: %v", attempt, err)
		}
	}
	if f.p.calls.Load() != 3 {
		t.Fatal("provider count")
	}
}
func TestTVSeasonJobCancellationBoundaries(t *testing.T) {
	t.Run("before_first", func(t *testing.T) {
		f := newTVJobFixture(t, 2)
		r := f.enqueue(t)
		fetch := f.p.fetch
		f.p.fetch = func(ctx context.Context) ([]TVEpisodeDetails, error) {
			if _, err := f.runner.service.Cancel(ctx, r.Job.ID); err != nil {
				t.Fatal(err)
			}
			return fetch(ctx)
		}
		if err := f.run(t, r.Job.ID, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		r = f.result(t, r.Job.ID)
		if r.Counts["pending"] != 3 {
			t.Fatalf("targets touched: %+v", r)
		}
	})
	t.Run("before_next", func(t *testing.T) {
		f := newTVJobFixture(t, 2)
		r := f.enqueue(t)
		if err := f.run(t, r.Job.ID, func(int, string) {
			if _, err := f.runner.service.Cancel(t.Context(), r.Job.ID); err != nil {
				t.Fatal(err)
			}
		}); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
		r = f.result(t, r.Job.ID)
		if r.Counts["succeeded"] != 1 || r.Counts["pending"] != 2 {
			t.Fatalf("targets: %+v", r)
		}
		if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); err == nil {
			t.Fatal("pending cancellation replayed")
		}
	})
}
func TestTVSeasonJobRetryExcludesCancelledPendingAndNeedsReview(t *testing.T) {
	f := newTVJobFixture(t, 3)
	r := f.enqueue(t)
	f.exec(t, `UPDATE jobs SET state='cancelled' WHERE id=?`, r.Job.ID)
	f.exec(t, `UPDATE tv_season_job_targets SET status='failed' WHERE target_id=2`)
	f.exec(t, `UPDATE tv_season_job_targets SET status='needs_review' WHERE target_id=3`)
	if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.run(t, r.Job.ID, nil); err == nil {
		t.Fatal("incomplete targets claimed success")
	}
	r = f.result(t, r.Job.ID)
	if r.Counts["pending"] != 2 || r.Counts["needs_review"] != 1 || r.Counts["succeeded"] != 1 {
		t.Fatalf("retry scope: %+v", r)
	}
}
func TestTVSeasonJobCancellationUnwindExcludesRetryAndEnqueue(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	entered, release := make(chan struct{}), make(chan struct{})
	f.p.fetch = func(context.Context) ([]TVEpisodeDetails, error) {
		close(entered)
		<-release
		return nil, errors.New("failed")
	}
	f.exec(t, `UPDATE jobs SET state='running' WHERE id=?`, r.Job.ID)
	job, _ := f.runner.Job(t.Context(), r.Job.ID)
	done := make(chan error, 1)
	go func() { done <- f.s.run(t.Context(), job, func(int, string) {}) }()
	<-entered
	f.exec(t, `UPDATE tv_season_job_targets SET status='failed' WHERE target_id=2`)
	if _, err := f.runner.service.Cancel(t.Context(), r.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); err == nil {
		t.Fatal("old handler still active")
	}
	if _, err := f.s.Enqueue(t.Context(), 1, 1); err == nil {
		t.Fatal("duplicate while unwinding")
	}
	close(release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("run: %v", err)
	}
	if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); err != nil {
		t.Fatal(err)
	}
}
func TestTVSeasonJobTransactionalRacesAndRollback(t *testing.T) {
	f := newTVJobFixture(t, 1)
	var wins atomic.Int32
	var id atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			r, err := f.s.Enqueue(t.Context(), 1, 1)
			if err == nil {
				wins.Add(1)
				id.Store(r.Job.ID)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("enqueue winners: %d", wins.Load())
	}
	f.exec(t, `UPDATE jobs SET state='failed'`)
	f.exec(t, `UPDATE tv_season_job_targets SET status='failed'`)
	wins.Store(0)
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if _, err := f.s.RetryFailed(t.Context(), id.Load()); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("retry winners: %d", wins.Load())
	}
	r := f.result(t, id.Load())
	if r.Job.RetryCount != 1 {
		t.Fatalf("count: %+v", r)
	}
	f.exec(t, `UPDATE jobs SET state='failed'`)
	f.exec(t, `UPDATE tv_season_job_targets SET status='failed'`)
	f.exec(t, `CREATE TRIGGER reject_retry BEFORE UPDATE OF status ON tv_season_job_targets WHEN NEW.status='pending' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`)
	if _, err := f.s.RetryFailed(t.Context(), id.Load()); err == nil {
		t.Fatal("expected rollback")
	}
	r = f.result(t, id.Load())
	if r.Job.State != "failed" || r.Job.RetryCount != 1 || r.Counts["failed"] != 2 {
		t.Fatalf("non atomic retry: %+v", r)
	}
}
func TestTVSeasonJobEnqueueAtomicityAndBackpressure(t *testing.T) {
	f := newTVJobFixture(t, 1)
	f.exec(t, `CREATE TRIGGER reject_target BEFORE INSERT ON tv_season_job_targets BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`)
	if _, err := f.s.Enqueue(t.Context(), 1, 1); err == nil {
		t.Fatal("expected enqueue failure")
	}
	var count int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphan job: %d %v", count, err)
	}
	f.exec(t, `DROP TRIGGER reject_target`)
	f.s.SetBacklogLimit(1)
	f.exec(t, `INSERT INTO system_events(id,event_type,aggregate_id,aggregate_version,payload_bytes,occurred_at) VALUES('synthetic','job.succeeded','1',1,'{}',0)`)
	if _, err := f.s.Enqueue(t.Context(), 1, 1); err == nil {
		t.Fatal("backpressure ignored")
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("backpressure orphan: %d %v", count, err)
	}
}
func TestTVSeasonJobRecoveryAndPublicationAmbiguity(t *testing.T) {
	t.Run("restart", func(t *testing.T) {
		f := newTVJobFixture(t, 2)
		r := f.enqueue(t)
		f.exec(t, `UPDATE jobs SET state='cancelled'`)
		f.exec(t, `UPDATE tv_season_jobs SET execution_active=1`)
		f.exec(t, `UPDATE tv_season_job_targets SET status='running',metadata_saved=1 WHERE target_id=2`)
		f.exec(t, `UPDATE tv_season_job_targets SET status='succeeded',nfo_written=1 WHERE target_id=1`)
		if err := f.s.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		r = f.result(t, r.Job.ID)
		if r.Counts["needs_review"] != 1 || r.Counts["pending"] != 1 || r.Counts["succeeded"] != 1 || r.RetryEligible {
			t.Fatalf("recovery: %+v", r)
		}
		if _, err := f.runner.service.Retry(t.Context(), r.Job.ID); err == nil {
			t.Fatal("generic retry permitted")
		}
	})
	t.Run("published_audit_failure", func(t *testing.T) {
		f := newTVJobFixture(t, 1)
		r := f.enqueue(t)
		f.exec(t, `CREATE TRIGGER reject_audit BEFORE INSERT ON audit_entries WHEN NEW.action='tv.season_job.apply' BEGIN SELECT RAISE(ABORT,'synthetic audit fault'); END`)
		if err := f.run(t, r.Job.ID, nil); err == nil {
			t.Fatal("expected audit failure")
		}
		r = f.result(t, r.Job.ID)
		if r.Targets[0].Status != "needs_review" || r.Targets[1].Status != "pending" {
			t.Fatalf("ambiguous: %+v", r)
		}
		if _, err := os.Stat(filepath.Join(f.root, r.Targets[0].TargetPath)); err != nil {
			t.Fatal("publication absent", err)
		}
		if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); err == nil {
			t.Fatal("published target replay permitted")
		}
	})
}
func TestTVSeasonJobSnapshotLimitsAndConflicts(t *testing.T) {
	t.Run("cap", func(t *testing.T) {
		f := newTVJobFixture(t, 1)
		for i := 2; i <= 1001; i++ {
			f.exec(t, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,1,?,'Synthetic',1,'2026')`, i, fmt.Sprintf("Show/e%d.mkv", i))
			f.exec(t, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,1,1,1,?,?,'Synthetic')`, i, i, i)
		}
		if _, err := f.s.Enqueue(t.Context(), 1, 1); !errors.Is(err, ErrTVJobLimit) {
			t.Fatalf("cap: %v", err)
		}
	})
	t.Run("bounded_nfo", func(t *testing.T) {
		f := newTVJobFixture(t, 1)
		if err := os.WriteFile(filepath.Join(f.root, "Show/Season 01/season.nfo"), make([]byte, tvNFOLimit+1), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Enqueue(t.Context(), 1, 1); err == nil {
			t.Fatal("oversize NFO accepted")
		}
	})
	t.Run("duplicate_sidecar", func(t *testing.T) {
		f := newTVJobFixture(t, 1)
		f.exec(t, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(2,1,'Show/Season 01/Show.S01E01.mp4','Synthetic',1,'2026')`)
		f.exec(t, `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(2,1,1,1,1,2,'Synthetic')`)
		if err := os.WriteFile(filepath.Join(f.root, "Show/Season 01/Show.S01E01.mp4"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Enqueue(t.Context(), 1, 1); err == nil {
			t.Fatal("duplicate NFO accepted")
		}
	})
}
func TestTVSeasonJobListBoundedAndScoped(t *testing.T) {
	f := newTVJobFixture(t, 1)
	var last int64
	for i := 0; i < 22; i++ {
		r := f.enqueue(t)
		last = r.Job.ID
		f.exec(t, `UPDATE jobs SET state='cancelled' WHERE id=?`, last)
	}
	items, err := f.s.List(t.Context(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 20 || items[0].Job.ID != last || items[19].Job.ID != last-19 {
		t.Fatalf("list: %+v", items)
	}
	f.exec(t, `UPDATE tv_season_job_targets SET status='failed' WHERE job_id=? AND target_id=1`, last)
	f.exec(t, `UPDATE tv_season_job_targets SET status='needs_review' WHERE job_id=? AND target_id=2`, last)
	want := f.result(t, last).TVJobSummary
	if !want.RetryEligible || !want.NeedsReview {
		t.Fatalf("fixture summary: %+v", want)
	}
	f.exec(t, `UPDATE tv_season_job_targets SET snapshot_json='' WHERE job_id=?`, last)
	items, err = f.s.List(t.Context(), 1, 1)
	if err != nil || len(items) == 0 || !reflect.DeepEqual(items[0], want) {
		t.Fatalf("summary mismatch: %+v, want %+v (%v)", items, want, err)
	}
	f.enqueue(t)
	items, err = f.s.List(t.Context(), 1, 1)
	if err != nil || len(items) < 2 || items[1].RetryEligible {
		t.Fatalf("concurrent job should block retry: %+v (%v)", items, err)
	}
	for _, scope := range [][2]int{{1, 2}, {2, 1}} {
		items, err = f.s.List(t.Context(), int64(scope[0]), scope[1])
		if err != nil || len(items) != 0 {
			t.Fatalf("scope: %v %v", items, err)
		}
	}
}

func TestTVSeasonJobPreservesConcurrentShowAndOtherSeasonEdits(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	fetch := f.p.fetch
	f.p.fetch = func(ctx context.Context) ([]TVEpisodeDetails, error) {
		f.exec(t, `UPDATE tv_metadata SET title='Concurrent show edit',overview='Retained plot' WHERE show_id=1`)
		f.exec(t, `UPDATE tv_episode_metadata SET title='Concurrent other season' WHERE season_number=2`)
		return fetch(ctx)
	}
	if err := f.run(t, r.Job.ID, nil); err != nil {
		t.Fatal(err)
	}
	record, err := f.s.metadata.TVRecord(t.Context(), 1)
	if err != nil || record.Title != "Concurrent show edit" || record.Overview != "Retained plot" {
		t.Fatalf("show overwritten: %+v %v", record, err)
	}
	for _, ep := range record.Episodes {
		if ep.SeasonNumber == 2 && ep.Title != "Concurrent other season" {
			t.Fatalf("other season overwritten: %+v", ep)
		}
	}
}

func TestTVSeasonJobMissingProviderEpisodeIsSafelyFailed(t *testing.T) {
	f := newTVJobFixture(t, 2)
	r := f.enqueue(t)
	f.p.fetch = func(context.Context) ([]TVEpisodeDetails, error) {
		return []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 1, Title: "Present"}}, nil
	}
	if err := f.run(t, r.Job.ID, nil); err == nil {
		t.Fatal("expected unavailable episode")
	}
	r = f.result(t, r.Job.ID)
	if r.Counts["succeeded"] != 2 || r.Targets[2].Status != "failed" || r.Targets[2].MetadataSaved || r.Targets[2].NFOWritten || !r.RetryEligible {
		t.Fatalf("missing provider episode: %+v", r)
	}
}

func TestTVSeasonJobCancellationDuringPreflightLeavesPending(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	cancelled := false
	f.runner.allowed = func(string) bool {
		if !cancelled {
			cancelled = true
			if _, err := f.runner.service.Cancel(t.Context(), r.Job.ID); err != nil {
				t.Fatal(err)
			}
		}
		return false
	}
	if err := f.run(t, r.Job.ID, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	r = f.result(t, r.Job.ID)
	if r.Counts["pending"] != 2 || r.RetryEligible {
		t.Fatalf("untouched target became retryable: %+v", r)
	}
}

func TestTVSeasonJobQueuedRestartAndInterruptedJob(t *testing.T) {
	f := newTVJobFixture(t, 1)
	r := f.enqueue(t)
	f.exec(t, `UPDATE jobs SET state='running' WHERE id=?`, r.Job.ID)
	f.exec(t, `UPDATE tv_season_jobs SET execution_active=1`)
	f.exec(t, `UPDATE tv_season_job_targets SET status='running' WHERE target_id=1`)
	if err := f.s.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.runner.service.RunWorker(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r = f.result(t, r.Job.ID)
		if r.Job.State == jobs.StateInterrupted {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.Job.State != jobs.StateInterrupted || r.Targets[0].Status != "needs_review" || r.Targets[1].Status != "pending" || f.p.calls.Load() != 0 {
		t.Fatalf("restart replayed: %+v", r)
	}
}

type tvUnsupportedFileInfo struct{ os.FileInfo }

func (tvUnsupportedFileInfo) Sys() any { return nil }
func TestTVSeasonJobIdentityFailsClosedWithoutInodes(t *testing.T) {
	if _, err := tvIdentity(tvUnsupportedFileInfo{}); err == nil {
		t.Fatal("unsupported identity accepted")
	}
}

func TestTVSeasonJobExistingNFOReplacementAndContentConflict(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			f := newTVJobFixture(t, 1)
			path := filepath.Join(f.root, "Show/Season 01/Show.S01E01.nfo")
			if err := os.WriteFile(path, []byte("<old/>"), 0640); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			r := f.enqueue(t)
			if changed {
				if err = os.WriteFile(path, []byte("<new/>"), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			err = f.run(t, r.Job.ID, nil)
			if changed {
				if err == nil {
					t.Fatal("same-stat sidecar content change accepted")
				}
				data, e := os.ReadFile(path)
				if e != nil || string(data) != "<new/>" {
					t.Fatalf("external edit lost: %s %v", data, e)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				after, e := os.Stat(path)
				if e != nil || os.SameFile(before, after) || after.Mode().Perm() != before.Mode().Perm() {
					t.Fatalf("not atomically replaced: %v", e)
				}
				data, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				ep, e := nfo.ParseEpisode(data)
				if e != nil || ep.Title != "Remote 1" {
					t.Fatalf("replacement: %+v %v", ep, e)
				}
			}
		})
	}
}

func TestTVSeasonJobRetryProgressRetainsNonPrefixSuccesses(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprint(pending), func(t *testing.T) {
			f := newTVJobFixture(t, 4)
			r := f.enqueue(t)
			completeFetch := f.p.fetch
			f.p.fetch = func(context.Context) ([]TVEpisodeDetails, error) {
				return []TVEpisodeDetails{{SeasonNumber: 1, EpisodeNumber: 2, Title: "Two"}, {SeasonNumber: 1, EpisodeNumber: 4, Title: "Four"}}, nil
			}
			recordProgress := func(current int, _ string) {
				f.exec(t, `UPDATE jobs SET progress_current=? WHERE id=?`, current, r.Job.ID)
			}
			if err := f.run(t, r.Job.ID, recordProgress); err == nil {
				t.Fatal("expected initial failures")
			}
			r = f.result(t, r.Job.ID)
			if r.Job.ProgressCurrent != 5 || r.Counts["succeeded"] != 3 {
				t.Fatalf("initial progress: %+v", r)
			}
			if pending {
				// Simulate an untouched target from an earlier cancelled attempt. It must
				// remain excluded rather than completing the original total during retry.
				f.exec(t, `UPDATE tv_season_job_targets SET status='pending' WHERE target_id=4`)
			}
			retried, err := f.s.RetryFailed(t.Context(), r.Job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if retried.Job.ProgressCurrent != 3 || retried.Job.ProgressTotal != 5 {
				t.Fatalf("queued retry progress: %+v", retried.Job)
			}
			var eventProgress int
			if err = f.db.QueryRow(`SELECT progress_current FROM job_events WHERE job_id=? ORDER BY id DESC LIMIT 1`, r.Job.ID).Scan(&eventProgress); err != nil || eventProgress != 3 {
				t.Fatalf("retry event progress: %d %v", eventProgress, err)
			}
			f.p.fetch = func(ctx context.Context) ([]TVEpisodeDetails, error) {
				job, e := f.runner.Job(ctx, r.Job.ID)
				if e != nil || job.ProgressCurrent != 3 || job.ProgressTotal != 5 {
					t.Fatalf("provider-fetch progress: %+v %v", job, e)
				}
				return completeFetch(ctx)
			}
			observed := []int{}
			err = f.run(t, r.Job.ID, func(current int, message string) {
				observed = append(observed, current)
				recordProgress(current, message)
			})
			if (err != nil) != pending {
				t.Fatalf("retry outcome: %v", err)
			}
			want := []int{4, 5}
			if pending {
				want = []int{4}
			}
			if fmt.Sprint(observed) != fmt.Sprint(want) {
				t.Fatalf("regressing/double-counted progress: %v want %v", observed, want)
			}
			r = f.result(t, r.Job.ID)
			if r.Job.ProgressTotal != 5 || r.Job.ProgressCurrent != want[len(want)-1] {
				t.Fatalf("final progress: %+v", r)
			}
			if pending && (r.Counts["pending"] != 1 || r.Job.State != "failed") {
				t.Fatalf("incomplete retry claimed completion: %+v", r)
			}
		})
	}
}
