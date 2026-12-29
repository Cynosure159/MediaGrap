package jobs

import "testing"

func TestRetryRejectsTVSeasonScrape(t *testing.T) {
	s := newTestJobsService(t)
	j, err := s.Queue(t.Context(), "tv_season_scrape", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{StateFailed, StateCancelled, StateInterrupted} {
		if _, err = s.db.ExecContext(t.Context(), `UPDATE jobs SET state=? WHERE id=?`, state, j.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Retry(t.Context(), j.ID); err == nil {
			t.Fatalf("generic retry accepted %s", state)
		}
		current, err := s.Get(t.Context(), j.ID)
		if err != nil || current.State != state || current.RetryCount != 0 {
			t.Fatalf("job mutated: %+v %v", current, err)
		}
	}
}

func TestRetryRejectsRenameExecute(t *testing.T) {
	s := newTestJobsService(t)
	if _, err := s.db.Exec("INSERT INTO rename_plans(id,pattern) VALUES('fixture','Title')"); err != nil {
		t.Fatal(err)
	}
	job, err := s.QueuePayload(t.Context(), "rename_execute", nil, []byte(`{"planId":"fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{StateFailed, StateCancelled, StateInterrupted} {
		if _, err := s.db.Exec("UPDATE jobs SET state=? WHERE id=?", state, job.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Retry(t.Context(), job.ID); err == nil {
			t.Errorf("requeued %s rename", state)
		}
	}
}
