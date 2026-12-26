package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func TestConfigBackupRestorePreviewIncludesWebhookAndDatabaseSummary(t *testing.T) {
	ctx := context.Background()
	configDir := t.TempDir()
	db, err := database.Open(filepath.Join(configDir, "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO sources(id,name,root_path) VALUES(1,'Synthetic','/fixtures')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie.mkv','Movie',1,'2026-01-01')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO media_metadata(media_item_id,title,locked_fields_json) VALUES(1,'Saved', '["title"]')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO jobs(id,kind,state) VALUES(1,'scan','queued')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "webhook.key")
	if err := os.WriteFile(keyPath, []byte("synthetic-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "config.tar.gz")
	manifest, err := CreateConfigBackup(ctx, ConfigBackupOptions{ConfigDir: configDir, WebhookKeyPath: keyPath, OutputPath: archivePath, Image: ImageInfo{Version: "1.4.0", Commit: "abc123", BuiltAt: "2026-01-01"}})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Summary.Sources != 1 || manifest.Summary.LockedMedia != 1 || manifest.Summary.Jobs != 1 {
		t.Fatalf("unexpected backup summary: %+v", manifest.Summary)
	}
	if manifest.Image.Version != "1.4.0" || manifest.WebhookKeySource != keyPath {
		t.Fatalf("manifest omitted image/key source: %+v", manifest)
	}

	restoreDir := t.TempDir()
	restoreKey := filepath.Join(t.TempDir(), "restored-webhook.key")
	if err := os.WriteFile(restoreKey, []byte("old-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := PreviewConfigRestore(ctx, archivePath, restoreDir, restoreKey)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if plan.Summary.Sources != 1 || plan.Summary.LockedMedia != 1 || plan.Summary.Jobs != 1 {
		t.Fatalf("unexpected restore summary: %+v", plan.Summary)
	}
	if len(plan.Items) < 2 {
		t.Fatalf("expected database and key entries, got %d", len(plan.Items))
	}
	if err := plan.Apply(ctx, false); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("expected explicit confirmation error, got %v", err)
	}
	if err := plan.Apply(ctx, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(restoreDir, "mediagrap.db")); err != nil || len(data) == 0 {
		t.Fatalf("restored database missing: %v", err)
	}
	if data, err := os.ReadFile(restoreKey); err != nil || string(data) != "synthetic-key" {
		t.Fatalf("restored Webhook key mismatch: %q %v", data, err)
	}
}

func TestSidecarRestoreShowsNFOChangeAndRejectsLaterEdit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	nfoPath := filepath.Join(root, "Movie.nfo")
	if err := os.WriteFile(nfoPath, []byte("<movie><title>Before</title></movie>\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "poster.jpg"), []byte("image-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Movie.mkv"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "sidecars.tar.gz")
	if _, err := CreateSidecarBackup(ctx, SidecarBackupOptions{MediaRoot: root, OutputPath: archivePath, Image: ImageInfo{Version: "1.4.0"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nfoPath, []byte("<movie><title>Human edit</title></movie>\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	plan, err := PreviewSidecarRestore(ctx, archivePath, root, "Movie.nfo")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 1 || plan.Items[0].Action != "replace" || !strings.Contains(plan.Items[0].Diff, "Human edit") || !strings.Contains(plan.Items[0].Diff, "Before") {
		t.Fatalf("unexpected NFO preview: %+v", plan.Items)
	}
	if err := plan.Apply(ctx, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(nfoPath); err != nil || !strings.Contains(string(data), "Before") {
		t.Fatalf("NFO was not restored: %q %v", data, err)
	}
	entries, err := filepath.Glob(filepath.Join(root, ".mediagrap-sidecar-backup-*", "Movie.nfo"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected preserved old NFO, entries=%v err=%v", entries, err)
	}
	old, err := os.ReadFile(entries[0])
	if err != nil || !strings.Contains(string(old), "Human edit") {
		t.Fatalf("preserved NFO mismatch: %q %v", old, err)
	}

	plan, err = PreviewSidecarRestore(ctx, archivePath, root, "Movie.nfo")
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if err := os.WriteFile(nfoPath, []byte("<movie><title>Changed after preview</title></movie>\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(ctx, true); !errors.Is(err, ErrRestoreChanged) {
		t.Fatalf("expected changed-target refusal, got %v", err)
	}
	data, err := os.ReadFile(nfoPath)
	if err != nil || !strings.Contains(string(data), "Changed after preview") {
		t.Fatalf("later edit was overwritten: %q %v", data, err)
	}
}

func TestSidecarRestorePersistsPreviewAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "Movie.nfo")
	if err := os.WriteFile(target, []byte("backup baseline\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "sidecars.tar.gz")
	if _, err := CreateSidecarBackup(ctx, SidecarBackupOptions{MediaRoot: root, OutputPath: archivePath}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("current\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	plan, err := PreviewSidecarRestore(ctx, archivePath, root, "Movie.nfo")
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "preview.json")
	if err := plan.SavePreview(planPath); err != nil {
		plan.Close()
		t.Fatal(err)
	}
	plan.Close()
	if err := os.WriteFile(target, []byte("changed after preview\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	plan, err = PreviewSidecarRestore(ctx, archivePath, root, "Movie.nfo")
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if err := plan.LoadPreview(planPath); err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(ctx, true); !errors.Is(err, ErrRestoreChanged) {
		t.Fatalf("expected persisted baseline refusal, got %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "changed after preview\n" {
		t.Fatalf("changed sidecar was overwritten: %q %v", data, err)
	}
}

func TestSidecarRestoreTreatsModeChangeAsReplacement(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	path := filepath.Join(source, "Movie.nfo")
	if err := os.WriteFile(path, []byte("same\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "sidecars.tar.gz")
	if _, err := CreateSidecarBackup(ctx, SidecarBackupOptions{MediaRoot: source, OutputPath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetRoot := t.TempDir()
	target := filepath.Join(targetRoot, "Movie.nfo")
	if err := os.WriteFile(target, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := PreviewSidecarRestore(ctx, archivePath, targetRoot, "Movie.nfo")
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	if len(plan.Items) != 1 || plan.Items[0].Action != "replace" {
		t.Fatalf("expected permission-only replacement, got %+v", plan.Items)
	}
	if err := plan.Apply(ctx, true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("restored mode = %o, want 600", got)
	}
}

func TestBackupExcludesInternalPreservationDirectories(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	for _, dir := range []string{".mediagrap-sidecar-backup-old", ".mediagrap-restore-backup-old"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "old.nfo"), []byte("old"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "Movie.nfo"), []byte("current"), 0o640); err != nil {
		t.Fatal(err)
	}
	manifest, err := CreateSidecarBackup(ctx, SidecarBackupOptions{MediaRoot: root, OutputPath: filepath.Join(t.TempDir(), "sidecars.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Entries) != 1 || manifest.Entries[0].RelativePath != "Movie.nfo" {
		t.Fatalf("preservation directories were archived: %+v", manifest.Entries)
	}
	configDir := t.TempDir()
	db, err := database.Open(filepath.Join(configDir, "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".mediagrap-sidecar-backup-old", ".mediagrap-restore-backup-old"} {
		if err := os.MkdirAll(filepath.Join(configDir, dir), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(configDir, dir, "old.txt"), []byte("old"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	configManifest, err := CreateConfigBackup(ctx, ConfigBackupOptions{ConfigDir: configDir, OutputPath: filepath.Join(t.TempDir(), "config.tar.gz")})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range configManifest.Entries {
		if strings.Contains(entry.RelativePath, ".mediagrap-sidecar-backup-") || strings.Contains(entry.RelativePath, ".mediagrap-restore-backup-") {
			t.Fatalf("config preservation directory was archived: %+v", configManifest.Entries)
		}
	}
}

func TestBackupRejectsOutputSymlinkIntoRoot(t *testing.T) {
	ctx := context.Background()
	configDir := t.TempDir()
	db, err := database.Open(filepath.Join(configDir, "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	aliasRoot := filepath.Join(t.TempDir(), "config-alias")
	if err := os.Symlink(configDir, aliasRoot); err != nil {
		t.Fatal(err)
	}
	_, err = CreateConfigBackup(ctx, ConfigBackupOptions{ConfigDir: configDir, OutputPath: filepath.Join(aliasRoot, "backup.tar.gz")})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected symlinked output refusal, got %v", err)
	}
}
