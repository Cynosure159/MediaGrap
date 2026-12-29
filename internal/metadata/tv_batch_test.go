package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func (r *tvTestRunner) QueuePayload(ctx context.Context, kind string, sourceID *int64, payload []byte) (jobs.Job, error) {
	return r.service.QueuePayload(ctx, kind, sourceID, payload)
}

func newTVBatchFixture(t *testing.T, count int) (*TVBatchService, *tvTestRunner, *sql.DB, string) {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "tv-batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic',?)`,
		`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(1,1,'Show','Synthetic')`,
		`INSERT INTO tv_seasons(id,show_id,season_number) VALUES(1,1,1)`,
		`INSERT INTO tv_metadata(show_id,provider,provider_id,title,overview) VALUES(1,'tmdb','42','Synthetic','Plot')`,
	} {
		if _, err := db.Exec(q, root); err != nil && q != `INSERT INTO tv_metadata(show_id,provider,provider_id,title,overview) VALUES(1,'tmdb','42','Synthetic','Plot')` {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO tv_metadata(show_id,provider,provider_id,title,overview) VALUES(1,'tmdb','42','Synthetic','Plot')`); err == nil { /* duplicate is expected from loop guard */
	}
	if err := os.MkdirAll(filepath.Join(root, "Show", "Season 01"), 0700); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= count; i++ {
		path := fmt.Sprintf("Show/Season 01/Show.S01E%02d.mkv", i)
		if err := os.WriteFile(filepath.Join(root, path), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,1,?,'Synthetic',5,'2026')`, i, path); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,1,1,1,?,?,'Synthetic')`, i, i, i); err != nil {
			t.Fatal(err)
		}
	}
	provider := &staticTVProvider{}
	meta := NewService(db, provider)
	runner := &tvTestRunner{service: jobs.NewService(db, nil), root: root}
	batch := NewTVBatchService(db, meta, runner, nil)
	return batch, runner, db, root
}

func TestTVBatchPreviewMissingOnlyAndExecute(t *testing.T) {
	batch, runner, db, root := newTVBatchFixture(t, 2)
	// The fixture's metadata insert is idempotently repaired for the test setup.
	if _, err := db.Exec(`INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title) VALUES(1,1,1,'Episode')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title) VALUES(1,1,2,'Episode 2')`); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(root, "Show", "Season 01", "Show.S01E01.nfo")
	if err := os.WriteFile(first, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err := batch.Preview(t.Context(), []TVBatchTargetRequest{{ShowID: 1, Scope: "episode", EpisodeID: 2, NFO: true}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Executable != 1 || plan.Conflicts != 0 || len(plan.Targets) != 1 {
		t.Fatalf("plan=%+v", plan)
	}
	jobResult, err := batch.Confirm(t.Context(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if jobResult.Job.Kind != TVBatchJobKind || len(jobResult.Targets) != 1 {
		t.Fatalf("result=%+v", jobResult)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, jobResult.Job.ID); err != nil {
		t.Fatal(err)
	}
	job, err := runner.Job(t.Context(), jobResult.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.run(t.Context(), job, func(int, string) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Show", "Season 01", "Show.S01E02.nfo")); err != nil {
		t.Fatal(err)
	}
	out, err := batch.Result(t.Context(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out.Counts["succeeded"] != 1 {
		t.Fatalf("out=%+v", out)
	}
}

func TestTVBatchDetectsSeasonMetadataChangedAfterPreview(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	addTVBatchEpisodeMetadata(t, db, 1)
	plan, err := batch.Preview(t.Context(), []TVBatchTargetRequest{{ShowID: 1, Scope: "episode", EpisodeID: 1, NFO: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Status != "executable" {
		t.Fatalf("unexpected preview: %+v", plan)
	}
	if _, err := db.Exec(`UPDATE tv_episode_metadata SET overview='changed outside batch' WHERE show_id=1 AND season_number=1 AND episode_number=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.Confirm(t.Context(), plan.ID); err != ErrTVBatchConflict {
		t.Fatalf("confirm changed metadata: %v", err)
	}
	var status, code string
	if err := db.QueryRow(`SELECT status,conflict_code FROM tv_batch_plan_targets WHERE plan_id=? AND target_id=1`, plan.ID).Scan(&status, &code); err != nil {
		t.Fatal(err)
	}
	if status != "conflict" || code != "target_changed" {
		t.Fatalf("stale metadata was not persisted as target conflict: %q %q", status, code)
	}
}

func addTVBatchEpisodeMetadata(t *testing.T, db *sql.DB, count int) {
	t.Helper()
	for i := 1; i <= count; i++ {
		if _, err := db.Exec(`INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,overview) VALUES(1,1,?, ?, ?)`, i, fmt.Sprintf("Episode %d", i), fmt.Sprintf("Plot %d", i)); err != nil {
			t.Fatal(err)
		}
	}
}

func tvBatchEpisodeRequests(count int) []TVBatchTargetRequest {
	requests := make([]TVBatchTargetRequest, 0, count)
	for i := 1; i <= count; i++ {
		requests = append(requests, TVBatchTargetRequest{ShowID: 1, Scope: "episode", EpisodeID: int64(i), NFO: true})
	}
	return requests
}

func tvBatchEpisodeNFO(root string, episode int) string {
	return filepath.Join(root, "Show", "Season 01", fmt.Sprintf("Show.S01E%02d.nfo", episode))
}

func TestTVBatchTenTargetsOnlyExecutesConfirmedEightAndDoesNotReplaySuccesses(t *testing.T) {
	batch, runner, db, root := newTVBatchFixture(t, 10)
	addTVBatchEpisodeMetadata(t, db, 10)
	for _, episode := range []int{9, 10} {
		if err := os.Symlink("missing.nfo", tvBatchEpisodeNFO(root, episode)); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(10))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Executable != 8 || plan.Conflicts != 2 || len(plan.Targets) != 10 {
		t.Fatalf("plan=%+v", plan)
	}
	selected := make([]int, 0, plan.Executable)
	for _, target := range plan.Targets {
		if target.Status == "executable" {
			selected = append(selected, target.ID)
		}
	}
	result, err := batch.ConfirmSelected(t.Context(), plan.ID, selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Targets) != 8 || result.Job.State != jobs.StateQueued {
		t.Fatalf("queued result=%+v", result)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, result.Job.ID); err != nil {
		t.Fatal(err)
	}
	job, err := runner.Job(t.Context(), result.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.run(t.Context(), job, func(int, string) {}); err != nil {
		t.Fatal(err)
	}
	first, err := batch.Result(t.Context(), result.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Counts["succeeded"] != 8 || first.Counts["failed"] != 0 || first.Counts["needs_review"] != 0 {
		t.Fatalf("first result=%+v", first)
	}
	var applied int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_entries WHERE action='tv.batch.apply'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 8 {
		t.Fatalf("applied audits=%d", applied)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, result.Job.ID); err != nil {
		t.Fatal(err)
	}
	job, err = runner.Job(t.Context(), result.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.run(t.Context(), job, func(int, string) {}); err != nil {
		t.Fatal(err)
	}
	var replayed int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_entries WHERE action='tv.batch.apply'`).Scan(&replayed); err != nil {
		t.Fatal(err)
	}
	if replayed != applied {
		t.Fatalf("successful targets replayed: before=%d after=%d", applied, replayed)
	}
	for episode := 1; episode <= 8; episode++ {
		if _, err := os.Stat(tvBatchEpisodeNFO(root, episode)); err != nil {
			t.Fatalf("episode %d NFO: %v", episode, err)
		}
	}
	for episode := 9; episode <= 10; episode++ {
		info, err := os.Lstat(tvBatchEpisodeNFO(root, episode))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("conflict episode %d changed: info=%v err=%v", episode, info, err)
		}
	}
}

func TestTVBatchRetryRejectsTargetChangedTargets(t *testing.T) {
	batch, runner, db, root := newTVBatchFixture(t, 2)
	addTVBatchEpisodeMetadata(t, db, 2)
	plan, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(2))
	if err != nil {
		t.Fatal(err)
	}
	queued, err := batch.Confirm(t.Context(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.nfo", tvBatchEpisodeNFO(root, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	job, err := runner.Job(t.Context(), queued.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.run(t.Context(), job, func(int, string) {}); err == nil {
		t.Fatal("expected incomplete batch result")
	}
	if _, err := db.Exec(`UPDATE tv_batch_job_targets SET status='failed',error_code='target_changed' WHERE job_id=? AND target_id=2`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='failed' WHERE id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	failed, err := batch.Result(t.Context(), queued.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Counts["succeeded"] != 1 || failed.Counts["failed"] != 1 || failed.RetryEligible {
		t.Fatalf("failed result=%+v", failed)
	}
	if _, err := batch.RetryFailed(t.Context(), queued.Job.ID); err != ErrTVBatchConflict {
		t.Fatalf("target_changed retry was accepted: %v", err)
	}
}

func TestTVBatchRetryLeavesTargetChangedRowsFailed(t *testing.T) {
	batch, _, db, root := newTVBatchFixture(t, 2)
	addTVBatchEpisodeMetadata(t, db, 2)
	plan, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(2))
	if err != nil {
		t.Fatal(err)
	}
	queued, err := batch.Confirm(t.Context(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='failed' WHERE id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.nfo", tvBatchEpisodeNFO(root, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tv_batch_job_targets SET status='failed',error_code=CASE WHEN target_id=2 THEN 'target_changed' ELSE 'write_failed' END WHERE job_id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.RetryFailed(t.Context(), queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	var retryStatus, changedStatus, changedCode string
	if err := db.QueryRow(`SELECT status FROM tv_batch_job_targets WHERE job_id=? AND target_id=1`, queued.Job.ID).Scan(&retryStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status,error_code FROM tv_batch_job_targets WHERE job_id=? AND target_id=2`, queued.Job.ID).Scan(&changedStatus, &changedCode); err != nil {
		t.Fatal(err)
	}
	if retryStatus != "pending" || changedStatus != "failed" || changedCode != "target_changed" {
		t.Fatalf("retry statuses=%s/%s code=%s", retryStatus, changedStatus, changedCode)
	}
}

func TestTVBatchCancelAndRecoveryExposeReviewState(t *testing.T) {
	batch, runner, db, _ := newTVBatchFixture(t, 1)
	addTVBatchEpisodeMetadata(t, db, 1)
	plan, err := batch.Preview(t.Context(), tvBatchEpisodeRequests(1))
	if err != nil {
		t.Fatal(err)
	}
	queued, err := batch.Confirm(t.Context(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.service.Cancel(t.Context(), queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := batch.Result(t.Context(), queued.Job.ID)
	if err != nil || cancelled.Job.State != jobs.StateCancelled {
		t.Fatalf("cancelled=%+v err=%v", cancelled, err)
	}
	if _, err := db.Exec(`UPDATE jobs SET state='interrupted' WHERE id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tv_batch_job_targets SET status='running' WHERE job_id=?`, queued.Job.ID); err != nil {
		t.Fatal(err)
	}
	if err := batch.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	recovered, err := batch.Result(t.Context(), queued.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Counts["needs_review"] != 1 || !recovered.NeedsReview || recovered.Targets[0].ReviewURL == "" {
		t.Fatalf("recovered=%+v", recovered)
	}
}

func TestTVBatchPreviewMarksUnmatchedShowWithoutMetadata(t *testing.T) {
	batch, _, db, _ := newTVBatchFixture(t, 1)
	if _, err := db.Exec(`DELETE FROM tv_metadata WHERE show_id=1`); err != nil {
		t.Fatal(err)
	}
	plan, err := batch.Preview(t.Context(), []TVBatchTargetRequest{{ShowID: 1, Scope: "show", NFO: true}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Executable != 0 || plan.Conflicts != 1 || len(plan.Targets) != 1 || plan.Targets[0].ConflictCode != "unmatched" {
		t.Fatalf("unmatched plan=%+v", plan)
	}
	if _, err := batch.Confirm(t.Context(), plan.ID); err != ErrTVBatchNoExecutable {
		t.Fatalf("confirm unmatched error=%v", err)
	}
}
