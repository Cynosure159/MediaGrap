package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func newTestJobsService(t *testing.T) *Service {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "jobs_test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	return NewService(db, nil)
}

func TestQueueAndListJobs(t *testing.T) {
	service := newTestJobsService(t)
	ctx := t.Context()

	res, err := service.db.ExecContext(ctx, `INSERT INTO sources(name, root_path) VALUES('Test', '/media')`)
	if err != nil {
		t.Fatalf("insert source: %v", err)
	}
	sourceID, _ := res.LastInsertId()
	job, err := service.Queue(ctx, "scan", &sourceID)
	if err != nil {
		t.Fatalf("Queue failed: %v", err)
	}
	if job.ID == 0 || job.Kind != "scan" || job.State != StateQueued || *job.SourceID != sourceID {
		t.Fatalf("unexpected job queued: %+v", job)
	}

	list, err := service.List(ctx)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 1 || list[0].ID != job.ID {
		t.Fatalf("unexpected job list: %+v", list)
	}
}

func TestWorkerExecutesHandlerSuccessfully(t *testing.T) {
	service := newTestJobsService(t)
	ctx := t.Context()

	var executed atomic.Bool
	service.RegisterHandler("test_job", func(ctx context.Context, job Job, updateProgress func(current int, message string)) error {
		updateProgress(50, "Halfway done")
		executed.Store(true)
		return nil
	})

	job, err := service.Queue(ctx, "test_job", nil)
	if err != nil {
		t.Fatalf("Queue failed: %v", err)
	}

	// Run single iteration
	service.runOne(ctx)

	if !executed.Load() {
		t.Fatal("expected handler to be executed")
	}

	finished, err := service.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("Get job failed: %v", err)
	}
	if finished.State != StateSucceeded || finished.ProgressCurrent != 50 {
		t.Fatalf("unexpected finished job state: %+v", finished)
	}
}

func TestArtworkRetryStateAndEvent(t *testing.T) {
	for _, mode := range []string{"scheduled", "event failure", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			s := newTestJobsService(t)
			ctx := t.Context()
			job, err := s.Queue(ctx, "artwork_download", nil)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "event failure" {
				_, err = s.db.Exec(`CREATE TRIGGER reject_retry BEFORE INSERT ON job_events WHEN NEW.message='Automatic retry scheduled' BEGIN SELECT RAISE(ABORT,'fixture failure'); END`)
				if err != nil {
					t.Fatal(err)
				}
			}
			s.RegisterHandler(job.Kind, func(ctx context.Context, j Job, _ func(int, string)) error {
				if mode == "cancelled" {
					if _, err := s.Cancel(ctx, j.ID); err != nil {
						t.Fatal(err)
					}
				}
				return errors.New("download failed")
			})
			s.runOne(ctx)
			got, err := s.Get(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			var events int
			if err = s.db.QueryRow(`SELECT count(*) FROM job_events WHERE message='Automatic retry scheduled'`).Scan(&events); err != nil {
				t.Fatal(err)
			}
			state, count := StateQueued, 1
			switch mode {
			case "event failure":
				state, count = StateFailed, 0
			case "cancelled":
				state, count = StateCancelled, 0
			}
			if got.State != state || got.RetryCount != count || events != count {
				t.Fatalf("job=%+v retry events=%d", got, events)
			}
		})
	}
}

func TestFailedStartupRecoveryPausesQueue(t *testing.T) {
	s := newTestJobsService(t)
	ctx, cancel := context.WithTimeout(t.Context(), 1200*time.Millisecond)
	defer cancel()
	_, err := s.db.Exec(`INSERT INTO jobs(kind,state) VALUES('scan','running'),('scan','queued'); CREATE TRIGGER reject_recovery BEFORE UPDATE ON jobs WHEN NEW.state='interrupted' BEGIN SELECT RAISE(ABORT,'fixture failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	s.RunWorker(ctx)
	list, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].State != StateQueued || list[1].State != StateRunning {
		t.Fatalf("jobs after recovery failure: %+v", list)
	}
}

func TestWorkerHandlesHandlerFailure(t *testing.T) {
	service := newTestJobsService(t)
	ctx := t.Context()

	service.RegisterHandler("failing_job", func(ctx context.Context, job Job, updateProgress func(current int, message string)) error {
		return errors.New("simulated task failure")
	})

	job, err := service.Queue(ctx, "failing_job", nil)
	if err != nil {
		t.Fatalf("Queue failed: %v", err)
	}

	service.runOne(ctx)

	failed, err := service.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("Get failed job failed: %v", err)
	}
	if failed.State != StateFailed || failed.ErrorMessage != "simulated task failure" {
		t.Fatalf("unexpected failed job: %+v", failed)
	}
}

func TestWorkerHandlesUnregisteredJobKind(t *testing.T) {
	service := newTestJobsService(t)
	ctx := t.Context()

	job, err := service.Queue(ctx, "unknown_kind", nil)
	if err != nil {
		t.Fatalf("Queue failed: %v", err)
	}

	service.runOne(ctx)

	failed, err := service.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("Get job failed: %v", err)
	}
	if failed.State != StateFailed {
		t.Fatalf("expected state failed for unknown handler, got %s", failed.State)
	}
}

func TestWorkerCancellation(t *testing.T) {
	service := newTestJobsService(t)
	ctx, cancel := context.WithCancel(t.Context())

	done := make(chan struct{})
	go func() {
		service.RunWorker(ctx)
		close(done)
	}()

	cancel()
	select {
	case <-done:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not exit upon context cancellation")
	}
}

func TestCancelQueuedJobAndRetry(t *testing.T) {
	service := newTestJobsService(t)
	job, err := service.Queue(t.Context(), "test_job", nil)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := service.Cancel(t.Context(), job.ID)
	if err != nil || cancelled.State != StateCancelled {
		t.Fatalf("cancel queued job: %+v err=%v", cancelled, err)
	}
	retried, err := service.Retry(t.Context(), job.ID)
	if err != nil || retried.State != StateQueued || retried.RetryCount != 1 {
		t.Fatalf("retry cancelled job: %+v err=%v", retried, err)
	}
	events, err := service.EventsAfter(t.Context(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].State != StateQueued || events[1].State != StateCancelled || events[2].State != StateQueued {
		t.Fatalf("unexpected job events: %+v", events)
	}
}

func TestCancelRunningJobPropagatesContext(t *testing.T) {
	service := newTestJobsService(t)
	started := make(chan struct{})
	service.RegisterHandler("blocking_job", func(ctx context.Context, _ Job, _ func(int, string)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	job, err := service.Queue(t.Context(), "blocking_job", nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { service.runOne(t.Context()); close(done) }()
	<-started
	if _, err := service.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("running handler did not receive cancellation")
	}
	current, err := service.Get(t.Context(), job.ID)
	if err != nil || current.State != StateCancelled {
		t.Fatalf("unexpected cancelled state: %+v err=%v", current, err)
	}
}

func TestRunningCancellationObserverWaitsForHandlerExit(t *testing.T) {
	s := newTestJobsService(t)
	started := make(chan struct{})
	job, err := s.Queue(t.Context(), "blocking_job", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.RegisterHandler("blocking_job", func(ctx context.Context, _ Job, _ func(int, string)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	observed := make(chan Job, 1)
	s.SetTerminalObserver(func(_ context.Context, current Job) { observed <- current })
	done := make(chan struct{})
	go func() {
		s.runOne(t.Context())
		close(done)
	}()
	<-started
	if _, err := s.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled handler did not exit")
	}
	select {
	case current := <-observed:
		if current.State != StateCancelled {
			t.Fatalf("observer state %q, want %q", current.State, StateCancelled)
		}
	case <-time.After(time.Second):
		t.Fatal("running cancellation observer was not called")
	}
}

func TestTerminalObserverCoversCancelledAndInterrupted(t *testing.T) {
	for _, state := range []string{StateCancelled, StateInterrupted} {
		t.Run(state, func(t *testing.T) {
			s := newTestJobsService(t)
			job, err := s.Queue(t.Context(), "write_job", nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, job.ID); err != nil {
				t.Fatal(err)
			}
			observed := make(chan Job, 1)
			s.SetTerminalObserver(func(_ context.Context, current Job) { observed <- current })
			if err := s.commitTerminal(t.Context(), job.ID, state, "stopped"); err != nil {
				t.Fatal(err)
			}
			select {
			case current := <-observed:
				if current.State != state {
					t.Fatalf("observer state %q, want %q", current.State, state)
				}
			case <-time.After(time.Second):
				t.Fatal("terminal observer was not called")
			}
		})
	}
}

func TestCancelNotifiesTerminalObserver(t *testing.T) {
	s := newTestJobsService(t)
	job, err := s.Queue(t.Context(), "write_job", nil)
	if err != nil {
		t.Fatal(err)
	}
	observed := make(chan Job, 1)
	s.SetTerminalObserver(func(_ context.Context, current Job) { observed <- current })
	if _, err := s.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case current := <-observed:
		if current.State != StateCancelled {
			t.Fatalf("observer state %q, want %q", current.State, StateCancelled)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel observer was not called")
	}
}

func TestStartupRecoveryNotifiesInterruptedObserver(t *testing.T) {
	s := newTestJobsService(t)
	jobResult, err := s.db.Exec(`INSERT INTO jobs(kind,state) VALUES('write_job','running')`)
	if err != nil {
		t.Fatal(err)
	}
	jobID, _ := jobResult.LastInsertId()
	observed := make(chan Job, 1)
	s.SetTerminalObserver(func(_ context.Context, current Job) { observed <- current })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		s.RunWorker(ctx)
		close(done)
	}()
	select {
	case current := <-observed:
		if current.ID != jobID || current.State != StateInterrupted {
			t.Fatalf("observer saw %+v", current)
		}
	case <-time.After(time.Second):
		cancel()
		<-done
		t.Fatal("startup recovery observer was not called")
	}
	cancel()
	<-done
}

func TestTerminalOutboxRollbackAndRetryVersion(t *testing.T) {
	s := newTestJobsService(t)
	job, err := s.Queue(t.Context(), "scan", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER reject_outbox BEFORE INSERT ON system_events BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err = s.commitTerminal(t.Context(), job.ID, StateSucceeded, ""); err == nil {
		t.Fatal("expected outbox failure")
	}
	current, _ := s.Get(t.Context(), job.ID)
	if current.State != StateRunning {
		t.Fatal("state escaped rollback")
	}
	if _, err = s.db.Exec(`DROP TRIGGER reject_outbox`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = s.commitTerminal(t.Context(), job.ID, StateFailed, "secret=/host/private"); err != nil {
			t.Fatal(err)
		}
		if err = s.commitTerminal(t.Context(), job.ID, StateFailed, ""); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if _, err = s.Retry(t.Context(), job.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, job.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	var count, version int
	if err = s.db.QueryRow(`SELECT COUNT(*),MAX(aggregate_version) FROM system_events`).Scan(&count, &version); err != nil {
		t.Fatal(err)
	}
	if count != 2 || version != 2 {
		t.Fatalf("events=%d version=%d", count, version)
	}
	var body string
	if err = s.db.QueryRow(`SELECT payload_bytes FROM system_events LIMIT 1`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "/host") {
		t.Fatal("sensitive detail in outbox")
	}
}

func TestSummaryProjectionFailureKeepsTerminalJob(t *testing.T) {
	s := newTestJobsService(t)
	ctx := t.Context()
	result, err := s.db.Exec(`INSERT INTO sources(name,root_path) VALUES('Movies','/media')`)
	if err != nil {
		t.Fatal(err)
	}
	sourceID, _ := result.LastInsertId()
	job, err := s.Queue(ctx, "scan", &sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE jobs SET state='running',scan_added=1,scan_added_ids='[99]' WHERE id=?`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(99,?,'Movie/Movie.mkv','Movie',1,'2026')`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER reject_summary BEFORE INSERT ON system_events WHEN NEW.event_type='library.summary' BEGIN SELECT RAISE(ABORT,'summary unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if err = s.commitTerminal(ctx, job.ID, StateSucceeded, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, job.ID)
	if err != nil || got.State != StateSucceeded {
		t.Fatalf("terminal job rolled back: %+v %v", got, err)
	}
	var base, summary int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM system_events WHERE event_type='job.succeeded'`).Scan(&base); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM system_events WHERE event_type='library.summary'`).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if base != 1 || summary != 0 {
		t.Fatalf("events base=%d summary=%d", base, summary)
	}
}

func TestTerminalObserverSeesCommittedWriteResult(t *testing.T) {
	s := newTestJobsService(t)
	ctx := t.Context()
	var observed Job
	s.SetTerminalObserver(func(ctx context.Context, job Job) {
		current, err := s.Get(ctx, job.ID)
		if err != nil {
			t.Errorf("observer could not read committed job: %v", err)
			return
		}
		observed = current
	})
	job, err := s.Queue(ctx, "write_job", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.RegisterHandler(job.Kind, func(context.Context, Job, func(int, string)) error { return errors.New("partial write") })
	s.runOne(ctx)
	if observed.ID != job.ID || observed.State != StateFailed {
		t.Fatalf("observer saw %+v, want failed job %d", observed, job.ID)
	}
}

func TestCancellationWinsTerminalRace(t *testing.T) {
	for _, state := range []string{StateSucceeded, StateFailed} {
		t.Run(state, func(t *testing.T) {
			s := newTestJobsService(t)
			job, err := s.Queue(t.Context(), "scan", nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`UPDATE jobs SET state='running' WHERE id=?`, job.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Cancel(t.Context(), job.ID); err != nil {
				t.Fatal(err)
			}
			if err = s.commitTerminal(t.Context(), job.ID, state, ""); err != nil {
				t.Fatal(err)
			}
			var count int
			s.db.QueryRow(`SELECT COUNT(*) FROM system_events`).Scan(&count)
			if count != 0 {
				t.Fatal("cancelled job emitted terminal event")
			}
		})
	}
}
