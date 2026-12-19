package library

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

type scanProgressUpdate struct {
	current int
	total   int
	message string
}

func TestScanProgressTotals(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 30)
	ctx := t.Context()

	first := make([]scanProgressUpdate, 0)
	if err := s.scan(ctx, 0, source.ID, "incremental", func(current, total int, message string) {
		first = append(first, scanProgressUpdate{current, total, message})
	}); err != nil {
		t.Fatal(err)
	}
	if len(first) < 2 {
		t.Fatalf("first scan updates: %+v", first)
	}
	if final := first[len(first)-1]; final != (scanProgressUpdate{30, 30, "Scan complete"}) {
		t.Fatalf("first scan final progress: %+v", final)
	}
	// A first scan has no baseline, so pre-completion updates stay indeterminate.
	for _, update := range first[:len(first)-1] {
		if update.total != 0 {
			t.Fatalf("first scan reported a total before completion: %+v", update)
		}
	}

	rescan := make([]scanProgressUpdate, 0)
	if err := s.scan(ctx, 0, source.ID, "incremental", func(current, total int, message string) {
		rescan = append(rescan, scanProgressUpdate{current, total, message})
	}); err != nil {
		t.Fatal(err)
	}
	if rescan[0] != (scanProgressUpdate{0, 30, "Indexing media files"}) {
		t.Fatalf("rescan initial progress: %+v", rescan[0])
	}
	if final := rescan[len(rescan)-1]; final != (scanProgressUpdate{30, 30, "Scan complete"}) {
		t.Fatalf("rescan final progress: %+v", final)
	}
	for _, update := range rescan[:len(rescan)-1] {
		if update.total != 30 {
			t.Fatalf("rescan changed baseline total unexpectedly: %+v", update)
		}
	}

	for i := 0; i < 3; i++ {
		snapshotFixture(t, root, filepath.Join("added", "Extra"+string(rune('A'+i))+".mkv"))
	}
	expanded := make([]scanProgressUpdate, 0)
	if err := s.scan(ctx, 0, source.ID, "incremental", func(current, total int, message string) {
		expanded = append(expanded, scanProgressUpdate{current, total, message})
	}); err != nil {
		t.Fatal(err)
	}
	if final := expanded[len(expanded)-1]; final != (scanProgressUpdate{33, 33, "Scan complete"}) {
		t.Fatalf("expanded scan final progress: %+v", final)
	}
	sawFallback := false
	for _, update := range expanded[:len(expanded)-1] {
		if update.total == 0 {
			sawFallback = true
		}
	}
	if !sawFallback {
		t.Fatalf("scan did not drop to indeterminate after exceeding baseline: %+v", expanded)
	}
}

func TestScanJobPersistsProgressTotals(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 30)
	job, err := s.QueueScan(t.Context(), source.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.RunWorker(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	waitJob := func(want string) Job {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			current, err := s.Job(t.Context(), job.ID)
			if err == nil && current.State == want {
				return current
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("job did not reach %s", want)
		return Job{}
	}
	finished := waitJob("succeeded")
	if finished.ProgressCurrent != 30 || finished.ProgressTotal != 30 {
		t.Fatalf("final persisted progress: %+v", finished)
	}

	snapshotFixture(t, root, "New.2024.mkv")
	job, err = s.QueueScan(t.Context(), source.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished = waitJob("succeeded")
	if finished.ProgressCurrent != 31 || finished.ProgressTotal != 31 {
		t.Fatalf("rescan persisted progress: %+v", finished)
	}
}
