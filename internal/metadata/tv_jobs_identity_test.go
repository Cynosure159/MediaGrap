package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"
)

// Recreate identical rows, including their second-resolution timestamps. The
// filesystem is untouched, so only deletion invalidation can distinguish them.
func recreateTVIdentity(ctx context.Context, db *sql.DB, table string, rollback bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE sources SET name=name`); err != nil {
		return err
	}
	tables := []string{"sources", "tv_shows", "tv_seasons", "media_items", "tv_episodes", "tv_metadata", "tv_episode_metadata"}
	for _, name := range tables {
		if _, err = tx.ExecContext(ctx, `CREATE TEMP TABLE restore_`+name+` AS SELECT * FROM `+name); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
		return err
	}
	for _, name := range tables {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO `+name+` SELECT * FROM restore_`+name); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DROP TABLE restore_`+name); err != nil {
			return err
		}
	}
	if rollback {
		return tx.Rollback()
	}
	return tx.Commit()
}

func TestTVSeasonJobDeletedIdentityNeverRevives(t *testing.T) {
	for _, table := range []string{"sources", "tv_shows", "media_items"} {
		for _, state := range []string{"queued", "failed", "succeeded"} {
			t.Run(table+"/"+state, func(t *testing.T) {
				f := newTVJobFixture(t, 1)
				r := f.enqueue(t)
				if state == "failed" {
					f.exec(t, `UPDATE jobs SET state='failed'`)
					f.exec(t, `UPDATE tv_season_job_targets SET status='failed'`)
				}
				if state == "succeeded" {
					if err := f.run(t, r.Job.ID, nil); err != nil {
						t.Fatal(err)
					}
				}
				before := f.result(t, r.Job.ID)
				if err := recreateTVIdentity(t.Context(), f.db, table, false); err != nil {
					t.Fatal(err)
				}
				after := f.result(t, r.Job.ID)
				for i, target := range after.Targets {
					if target != before.Targets[i] {
						t.Fatalf("deletion rewrote outcome history: before=%+v after=%+v", before, after)
					}
				}
				if after.RetryEligible {
					t.Fatal("recreated identity is retry eligible")
				}
				if _, err := f.s.RetryFailed(t.Context(), r.Job.ID); !errors.Is(err, ErrTVJobConflict) {
					t.Fatalf("retry: %v", err)
				}
				if state == "queued" {
					if err := f.run(t, r.Job.ID, nil); err == nil {
						t.Fatal("recreated identity executed")
					}
					after = f.result(t, r.Job.ID)
					if after.Counts["succeeded"] != 0 || after.RetryEligible {
						t.Fatalf("floated authorization: %+v", after)
					}
				}
			})
		}
	}
}
func TestTVSeasonJobDeletionInvalidationRollsBack(t *testing.T) {
	for _, table := range []string{"sources", "tv_shows", "media_items"} {
		t.Run(table, func(t *testing.T) {
			f := newTVJobFixture(t, 1)
			r := f.enqueue(t)
			if err := recreateTVIdentity(t.Context(), f.db, table, true); err != nil {
				t.Fatal(err)
			}
			if err := f.run(t, r.Job.ID, nil); err != nil {
				t.Fatalf("rolled-back deletion invalidated job: %v", err)
			}
		})
	}
}
func TestTVSeasonJobEnqueueRejectsDeletionDuringSnapshot(t *testing.T) {
	for _, table := range []string{"sources", "tv_shows", "media_items"} {
		t.Run(table, func(t *testing.T) {
			f := newTVJobFixture(t, 1)
			f.runner.allowed = func(string) bool {
				if err := recreateTVIdentity(t.Context(), f.db, table, false); err != nil {
					t.Fatal(err)
				}
				return true
			}
			if _, err := f.s.Enqueue(t.Context(), 1, 1); !errors.Is(err, ErrTVEnqueueChanged) {
				t.Fatalf("snapshot race: %v", err)
			}
			var count int
			if err := f.db.QueryRow(`SELECT COUNT(*) FROM jobs`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("orphan job: %d %v", count, err)
			}
			f.runner.allowed = nil
			if _, err := f.s.Enqueue(t.Context(), 1, 1); err != nil {
				t.Fatalf("unchanged retry: %v", err)
			}
		})
	}
}
func TestTVSeasonJobEnqueueVersionGuardHoldsWriteOwnership(t *testing.T) {
	f := newTVJobFixture(t, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := f.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var version int64
	if err = conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	b, err := f.s.snapshot(ctx, conn, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := f.s.freeze(ctx, conn, &b)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// The same first-write/compare boundary used by Enqueue.
	res, err := tx.ExecContext(ctx, `INSERT INTO jobs(kind,source_id,state) VALUES(?,1,'queued')`, TVSeasonJobKind)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if err = checkTVEnqueueVersion(ctx, tx, version); err != nil {
		t.Fatal(err)
	}
	started, done := make(chan struct{}), make(chan error, 1)
	go func() { close(started); done <- recreateTVIdentity(ctx, f.db, "sources", false) }()
	<-started
	select {
	case err := <-done:
		t.Fatalf("writer crossed frozen transaction: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	data, digest := tvJSON(b)
	if _, err = tx.ExecContext(ctx, `INSERT INTO tv_season_jobs(job_id,source_id,show_id,season_number,snapshot_json,snapshot_hash) VALUES(?,1,1,1,?,?)`, id, data, digest); err != nil {
		t.Fatal(err)
	}
	for i, target := range targets {
		data, digest = tvJSON(target)
		if _, err = tx.ExecContext(ctx, `INSERT INTO tv_season_job_targets(job_id,target_id,media_item_id,snapshot_json,snapshot_hash) VALUES(?,?,?,?,?)`, id, i+1, target.MediaID, data, digest); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if err = f.run(t, id, nil); err == nil {
		t.Fatal("post-comparison deletion floated authorization")
	}
	if r := f.result(t, id); r.Counts["succeeded"] != 0 {
		t.Fatalf("unexpected publication: %+v", r)
	}
}
func TestTVSeasonJobDeletionTriggerLookupIndexes(t *testing.T) {
	f := newTVJobFixture(t, 1)
	for _, q := range []string{
		`SELECT job_id FROM tv_season_jobs WHERE source_id=1`,
		`SELECT job_id FROM tv_season_jobs WHERE show_id=1`,
		`SELECT job_id FROM tv_season_job_targets WHERE media_item_id=1`,
	} {
		rows, err := f.db.Query(`EXPLAIN QUERY PLAN ` + q)
		if err != nil {
			t.Fatal(err)
		}
		indexed := false
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			if len(detail) > 0 && detail[:6] == "SEARCH" {
				indexed = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !indexed {
			t.Fatal(fmt.Sprintf("trigger lookup would scan history: %s", q))
		}
	}
}
