package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func TestScanWorkItemsTrackRescanChangesAndStatus(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "scan-work.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{root})
	service.SetMetadataHydrator(metadata.NewService(db, nil))
	source, err := service.CreateSource(t.Context(), "Fixture", root)
	if err != nil {
		t.Fatal(err)
	}
	writeVideo := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	queueScan := func() int64 {
		t.Helper()
		result, err := db.ExecContext(t.Context(), `INSERT INTO jobs(kind,source_id,state) VALUES('scan',?,'running')`, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	writeVideo("First.mkv")
	if err := service.scan(t.Context(), queueScan(), source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM scan_work_items`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("first scan should only summarize inventory, count=%d err=%v", count, err)
	}

	writeVideo("Added.mkv")
	if err := os.WriteFile(filepath.Join(root, "Added.nfo"), []byte("<movie>broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	scanID := queueScan()
	if err := service.scan(t.Context(), scanID, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	page, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &scanID})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ChangeType != "added" || page.Items[0].Status != ScanWorkStatusPending {
		t.Fatalf("unexpected added work item: %+v", page.Items)
	}
	if got := page.Items[0].Reasons; len(got) != 2 || got[0] != ScanWorkReasonUnmatched || got[1] != ScanWorkReasonNFOInvalid {
		t.Fatalf("unexpected reasons: %#v", got)
	}
	if len(page.Items[0].AffectedFiles) != 2 || page.Items[0].NextAction != "inspect_nfo" {
		t.Fatalf("unexpected files/action: %+v", page.Items[0])
	}
	if page.Summary.Actionable != 1 || page.Summary.ByReason[ScanWorkReasonNFOInvalid] != 1 {
		t.Fatalf("unexpected summary: %+v", page.Summary)
	}

	completed, err := service.UpdateScanWorkItem(t.Context(), page.Items[0].ID, ScanWorkStatusCompleted)
	if err != nil || completed.Attempt != 1 || completed.Status != ScanWorkStatusCompleted || completed.CompletedAt == "" {
		t.Fatalf("unexpected completed item: %+v err=%v", completed, err)
	}
	page, err = service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &scanID})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("completed work item should not be actionable: %+v err=%v", page.Items, err)
	}
	all, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &scanID, Status: "all"})
	if err != nil || len(all.Items) != 1 || all.Summary.Actionable != 0 {
		t.Fatalf("resolved work item missing from explicit all view: %+v summary=%+v err=%v", all.Items, all.Summary, err)
	}

	if err := os.WriteFile(filepath.Join(root, "Added.mkv"), []byte("changed video"), 0o600); err != nil {
		t.Fatal(err)
	}
	fullScanID := queueScan()
	if err := service.scan(t.Context(), fullScanID, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	updated, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &fullScanID})
	if err != nil || len(updated.Items) != 1 || updated.Items[0].ChangeType != "updated" {
		t.Fatalf("full scan should track changed files, items=%+v err=%v", updated.Items, err)
	}
	if _, err := service.UpdateScanWorkItem(t.Context(), updated.Items[0].ID, ScanWorkStatusSnoozed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Added.mkv"), []byte("changed again"), 0o600); err != nil {
		t.Fatal(err)
	}
	rescanID := queueScan()
	if err := service.scan(t.Context(), rescanID, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	reopened, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &rescanID})
	if err != nil || len(reopened.Items) != 1 || reopened.Items[0].Status != ScanWorkStatusPending {
		t.Fatalf("changed file should reopen snoozed item, items=%+v err=%v", reopened.Items, err)
	}

	if err := os.Remove(filepath.Join(root, "Added.mkv")); err != nil {
		t.Fatal(err)
	}
	missingScanID := queueScan()
	if err := service.scan(t.Context(), missingScanID, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	missing, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &missingScanID, ChangeType: "missing"})
	if err != nil || len(missing.Items) != 1 || missing.Items[0].ChangeType != "missing" || missing.Items[0].Reasons[0] != ScanWorkReasonMissing {
		if len(missing.Items) == 1 {
			t.Fatalf("unexpected missing work item: change=%q reasons=%#v files=%#v status=%q action=%q err=%v", missing.Items[0].ChangeType, missing.Items[0].Reasons, missing.Items[0].AffectedFiles, missing.Items[0].Status, missing.Items[0].NextAction, err)
		}
		for i, item := range missing.Items {
			t.Logf("missing[%d] id=%d change=%q media=%v reasons=%#v files=%#v", i, item.ID, item.ChangeType, item.MediaItemID, item.Reasons, item.AffectedFiles)
		}
		t.Fatalf("unexpected missing work item: len=%d err=%v", len(missing.Items), err)
	}
}

func TestScanWorkItemFiltersRejectInvalidValues(t *testing.T) {
	if _, _, err := scanWorkWhere(ScanWorkFilters{ChangeType: "bad"}); err == nil {
		t.Fatal("expected invalid change type")
	}
	if _, _, err := scanWorkWhere(ScanWorkFilters{Status: "bad"}); err == nil {
		t.Fatal("expected invalid status")
	}
}

func TestScanWorkFirstInventoryWithExistingRowsOnlySummarizes(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "first-inventory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{root})
	service.SetMetadataHydrator(metadata.NewService(db, nil))
	source, err := service.CreateSource(t.Context(), "Fixture", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Existing.mkv"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, source.ID, "Existing.mkv", "Existing", 5, "now"); err != nil {
		t.Fatal(err)
	}
	queueScan := func() int64 {
		t.Helper()
		result, err := db.ExecContext(t.Context(), `INSERT INTO jobs(kind,source_id,state) VALUES('scan',?,'running')`, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if err := service.scan(t.Context(), queueScan(), source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM scan_work_items`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("first inventory should not create review rows, count=%d err=%v", count, err)
	}
	if err := os.WriteFile(filepath.Join(root, "Added.mkv"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	scanID := queueScan()
	if err := service.scan(t.Context(), scanID, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	page, err := service.ListScanWorkItems(t.Context(), ScanWorkFilters{ScanID: &scanID})
	if err != nil || len(page.Items) != 1 || page.Items[0].ChangeType != "added" {
		t.Fatalf("second scan should track added files, items=%+v err=%v", page.Items, err)
	}
}
