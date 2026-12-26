package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func TestFullEmptyScanPausesMissingReconciliationUntilConfirmed(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "scan-safety.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{root})
	source, err := service.CreateSource(t.Context(), "Movies", root)
	if err != nil {
		t.Fatal(err)
	}
	mediaPath := filepath.Join(root, "Movie.mkv")
	if err := os.WriteFile(mediaPath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mediaPath); err != nil {
		t.Fatal(err)
	}
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); !errors.Is(err, ErrScanNeedsConfirmation) {
		t.Fatalf("empty scan error = %v, want confirmation", err)
	}
	var missing, blocked int
	if err := db.QueryRow(`SELECT missing FROM media_items WHERE source_id=?`, source.ID).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT write_blocked FROM sources WHERE id=?`, source.ID).Scan(&blocked); err != nil {
		t.Fatal(err)
	}
	if missing != 0 || blocked != 1 {
		t.Fatalf("empty scan changed safety state: missing=%d blocked=%d", missing, blocked)
	}
	if err := service.scanWithOptions(t.Context(), 0, source.ID, "full", nil, true); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT missing, (SELECT write_blocked FROM sources WHERE id=?) FROM media_items WHERE source_id=?`, source.ID, source.ID).Scan(&missing, &blocked); err != nil {
		t.Fatal(err)
	}
	if missing != 1 || blocked != 0 {
		t.Fatalf("confirmed empty scan did not reconcile: missing=%d blocked=%d", missing, blocked)
	}
	if err := service.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatalf("subsequent empty scan after confirmation = %v", err)
	}
}
