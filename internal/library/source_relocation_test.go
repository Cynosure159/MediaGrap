package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRelocationPreservesEditsAndReportsScanChanges(t *testing.T) {
	s, source, old, _ := scanBatchFixture(t, 102)
	ctx := t.Context()
	target := t.TempDir()
	s.roots = append(s.roots, target)
	if err := s.scan(ctx, 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	const first = "Movie00000.2024.mkv"
	var mediaID int64
	if err := s.db.QueryRow(`SELECT id FROM media_items WHERE relative_path=?`, first).Scan(&mediaID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO media_metadata(media_item_id,title) VALUES(?,'Edited title')`, mediaID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO write_plans(id,media_item_id,target_path,content,state) VALUES('old',?,?,'nfo','previewed')`, mediaID, filepath.Join(old, "movie.nfo")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO write_plans(id,media_item_id,target_path,content,state,metadata_saved) VALUES('retry',?,?,'nfo','failed',1)`, mediaID, filepath.Join(old, "movie.nfo")); err != nil {
		t.Fatal(err)
	}
	snapshotFixture(t, target, first)
	snapshotFixture(t, target, "New.mkv")
	preview, err := s.QueueRelocation(ctx, source.ID, target)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.previewRelocation(ctx, preview, func(int, string) {}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE jobs SET state='succeeded' WHERE id=?`, preview.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.Relocation(ctx, source.ID)
	if err != nil || p.Found != 1 || p.Absent != 101 || len(p.Examples) != 20 {
		t.Fatalf("preview %+v: %v", p, err)
	}
	if _, err = s.ApplyRelocation(ctx, source.ID, preview.ID+1); !errors.Is(err, ErrRelocationConflict) {
		t.Fatal(err)
	}
	scanID, err := s.ApplyRelocation(ctx, source.ID, preview.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.scan(ctx, scanID, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	job, err := s.jobs.Get(ctx, scanID)
	if err != nil || job.ScanAdded == nil || *job.ScanAdded != 1 || *job.ScanMissing != 101 || *job.ScanRestored != 0 {
		t.Fatalf("summary %+v: %v", job, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM write_plans WHERE state='conflicted'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("pending and retry plans must both expire: %d %v", count, err)
	}
	var title, root, state string
	if err = s.db.QueryRow(`SELECT title,root_path,state FROM media_metadata JOIN media_items ON media_items.id=media_metadata.media_item_id JOIN sources ON sources.id=media_items.source_id JOIN write_plans ON write_plans.media_item_id=media_items.id WHERE media_items.id=?`, mediaID).Scan(&title, &root, &state); err != nil || title != "Edited title" || root != target || state != "conflicted" {
		t.Fatalf("index after migration: %q %q %q %v", title, root, state, err)
	}
	page, err := s.MissingPaths(ctx, source.ID, 0)
	if err != nil || len(page.Items) != 100 || page.Next == 0 {
		t.Fatalf("first missing page: %d %v", len(page.Items), err)
	}
	last, err := s.MissingPaths(ctx, source.ID, page.Next)
	if err != nil || len(last.Items) != 1 || last.Next != 0 || last.Items[0].ID <= page.Next {
		t.Fatalf("next missing page: %+v %v", last, err)
	}
	snapshotFixture(t, target, last.Items[0].Path)
	if err = s.scan(ctx, scanID, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	job, err = s.jobs.Get(ctx, scanID)
	if err != nil || *job.ScanRestored != 1 || *job.ScanAdded != 0 || *job.ScanMissing != 0 {
		t.Fatalf("restored %+v %v", job, err)
	}
	if _, err = os.Stat(filepath.Join(old, fmt.Sprintf("Movie%05d.2024.mkv", 101))); err != nil {
		t.Fatal(err)
	}
}
