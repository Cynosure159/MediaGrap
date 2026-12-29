package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/backup"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func TestSidecarRestoreCLIReusesPreviewBaselineAndAuditsOutcome(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	nfoPath := filepath.Join(root, "Movie.nfo")
	if err := os.WriteFile(nfoPath, []byte("backup\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "sidecars.tar.gz")
	if _, err := backup.CreateSidecarBackup(ctx, backup.SidecarBackupOptions{MediaRoot: root, OutputPath: archivePath}); err != nil {
		t.Fatal(err)
	}
	auditDir := newMigratedConfigDir(t)
	previewArgs := []string{"--archive", archivePath, "--media-root", root, "--config-dir", auditDir, "--file", "Movie.nfo"}
	if err := runSidecarRestore(previewArgs); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nfoPath, []byte("human edit after preview\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	applyArgs := append(append([]string{}, previewArgs...), "--apply", "--confirm")
	if err := runSidecarRestore(applyArgs); !errors.Is(err, backup.ErrRestoreChanged) {
		t.Fatalf("expected stale preview refusal, got %v", err)
	}
	if data, err := os.ReadFile(nfoPath); err != nil || string(data) != "human edit after preview\n" {
		t.Fatalf("later sidecar edit was overwritten: %q %v", data, err)
	}
	assertAuditOutcome(t, auditDir, "restore.sidecar", "failed")

	if err := os.WriteFile(nfoPath, []byte("backup\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := runSidecarRestore(applyArgs); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(nfoPath); err != nil || string(data) != "backup\n" {
		t.Fatalf("sidecar restore did not publish the reviewed content: %q %v", data, err)
	}
	assertAuditOutcome(t, auditDir, "restore.sidecar", "success")
	if _, err := os.Stat(backup.RestorePlanPath(archivePath, "sidecar", root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore preview state remains after apply: %v", err)
	}
}

func TestConfigRestoreCLIRejectsChangedTargetFromPreviousCommand(t *testing.T) {
	ctx := context.Background()
	sourceDir := newMigratedConfigDir(t)
	if err := os.WriteFile(filepath.Join(sourceDir, "settings.json"), []byte("from backup\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "config.tar.gz")
	if _, err := backup.CreateConfigBackup(ctx, backup.ConfigBackupOptions{ConfigDir: sourceDir, OutputPath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetDir := newMigratedConfigDir(t)
	settingsPath := filepath.Join(targetDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte("target baseline\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	previewArgs := []string{"--archive", archivePath, "--config-dir", targetDir}
	if err := runRestoreCommand(previewArgs); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte("changed after preview\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	applyArgs := append(append([]string{}, previewArgs...), "--apply", "--confirm")
	if err := runRestoreCommand(applyArgs); !errors.Is(err, backup.ErrRestoreChanged) {
		t.Fatalf("expected stale config preview refusal, got %v", err)
	}
	if data, err := os.ReadFile(settingsPath); err != nil || string(data) != "changed after preview\n" {
		t.Fatalf("later config edit was overwritten: %q %v", data, err)
	}
	assertAuditOutcome(t, targetDir, "restore.config", "failed")
}

func TestConfigRestoreCLIReusesPreviewForMountedWebhookKey(t *testing.T) {
	ctx := context.Background()
	sourceDir := newMigratedConfigDir(t)
	sourceKey := filepath.Join(sourceDir, "webhook.key")
	if err := os.WriteFile(sourceKey, []byte("new-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "config.tar.gz")
	if _, err := backup.CreateConfigBackup(ctx, backup.ConfigBackupOptions{ConfigDir: sourceDir, WebhookKeyPath: sourceKey, OutputPath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetDir := newMigratedConfigDir(t)
	targetKey := filepath.Join(targetDir, "webhook.key")
	if err := os.WriteFile(targetKey, []byte("old-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDIAGRAP_WEBHOOK_KEY_FILE", targetKey)
	args := []string{"--archive", archivePath, "--config-dir", targetDir}
	if err := runRestoreCommand(args); err != nil {
		t.Fatal(err)
	}
	applyArgs := append(append([]string{}, args...), "--apply", "--confirm")
	if err := runRestoreCommand(applyArgs); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(targetKey); err != nil || string(data) != "new-key" {
		t.Fatalf("mounted Webhook key was not restored once: %q %v", data, err)
	}
	entries, err := filepath.Glob(filepath.Join(targetDir, ".mediagrap-restore-backup-*", "webhook.key"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one preserved Webhook key, entries=%v err=%v", entries, err)
	}
	if _, err := os.Stat(backup.RestorePlanPath(archivePath, "config", targetDir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore preview state remains after apply: %v", err)
	}
}

func newMigratedConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background(), db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func assertAuditOutcome(t *testing.T, configDir, action, outcome string) {
	t.Helper()
	db, err := database.Open(filepath.Join(configDir, "mediagrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_entries WHERE action=? AND outcome=?`, action, outcome).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("audit rows for %s/%s = %d, want 1", action, outcome, got)
	}
}
