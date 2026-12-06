package library

import (
	"errors"
	"os"
	"testing"
)

func TestDeleteMovieIsDatabaseOnlyAndAuditedAtomically(t *testing.T) {
	s, id, path := inspectionFixture(t)
	ctx := t.Context()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_removal_audit BEFORE INSERT ON audit_entries BEGIN SELECT RAISE(ABORT,'unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMediaItem(ctx, id); err == nil {
		t.Fatal("expected audit failure")
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_removal_audit`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMediaItem(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMediaItem(ctx, id); !errors.Is(err, ErrCatalogItemNotFound) {
		t.Fatalf("second deletion: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "video fixture" {
		t.Fatalf("movie changed: %q %v", data, err)
	}
}
