package jobs

import (
	"context"
	"testing"
)

func TestProgressHandlerUpdatesCurrentAndTotal(t *testing.T) {
	s := newTestJobsService(t)
	ctx := t.Context()
	s.RegisterHandlerWithProgress("scan", func(ctx context.Context, job Job, updateProgress ProgressFunc) error {
		updateProgress(2, 10, "Indexing media files")
		updateProgress(10, 10, "Scan complete")
		return nil
	})
	job, err := s.Queue(ctx, "scan", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.runOne(ctx)
	finished, err := s.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.State != StateSucceeded || finished.ProgressCurrent != 10 || finished.ProgressTotal != 10 {
		t.Fatalf("finished progress: %+v", finished)
	}
	events, err := s.EventsAfter(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.JobID == job.ID && event.Message == "Indexing media files" && event.ProgressCurrent == 2 && event.ProgressTotal == 10 {
			found = true
		}
	}
	if !found {
		t.Fatalf("total-aware progress event missing: %+v", events)
	}
}

func TestLegacyHandlerPreservesQueuedTotal(t *testing.T) {
	s := newTestJobsService(t)
	ctx := t.Context()
	s.RegisterHandler("legacy", func(ctx context.Context, job Job, updateProgress func(int, string)) error {
		updateProgress(5, "Halfway done")
		return nil
	})
	job, err := s.Queue(ctx, "legacy", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE jobs SET progress_total=20 WHERE id=?`, job.ID); err != nil {
		t.Fatal(err)
	}
	s.runOne(ctx)
	finished, err := s.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.ProgressCurrent != 5 || finished.ProgressTotal != 20 {
		t.Fatalf("legacy progress: %+v", finished)
	}
}

func TestRetryResetsScanProgressTotal(t *testing.T) {
	s := newTestJobsService(t)
	ctx := t.Context()
	res, err := s.db.ExecContext(ctx, `INSERT INTO sources(name, root_path) VALUES('Test', '/media')`)
	if err != nil {
		t.Fatal(err)
	}
	sourceID, _ := res.LastInsertId()
	scan, err := s.Queue(ctx, "scan", &sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE jobs SET state='failed', progress_current=10, progress_total=42 WHERE id=?`, scan.ID); err != nil {
		t.Fatal(err)
	}
	retried, err := s.Retry(ctx, scan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.State != StateQueued || retried.ProgressCurrent != 0 || retried.ProgressTotal != 0 {
		t.Fatalf("retried scan progress: %+v", retried)
	}
}
