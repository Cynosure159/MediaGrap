package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mediagrap/mediagrap/internal/backup"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	value = strings.TrimSpace(value)
	if value != "" {
		*s = append(*s, value)
	}
	return nil
}

func runBackupCommand(args []string) error {
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configDir := flags.String("config-dir", envDefault("MEDIAGRAP_CONFIG_DIR", "/config"), "stopped-instance config directory")
	webhookKey := flags.String("webhook-key", strings.TrimSpace(os.Getenv("MEDIAGRAP_WEBHOOK_KEY_FILE")), "separately mounted Webhook master key")
	output := flags.String("output", "", "backup .tar.gz output path")
	jsonOutput := flags.Bool("json", false, "print machine-readable output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	manifest, err := backup.CreateConfigBackup(context.Background(), backup.ConfigBackupOptions{
		ConfigDir:      *configDir,
		WebhookKeyPath: *webhookKey,
		OutputPath:     *output,
		Image:          backup.ImageInfo{Version: version, Commit: commit, BuiltAt: builtAt},
	})
	if err != nil {
		return err
	}
	return printJSONOrText(*jsonOutput, map[string]any{
		"kind":       manifest.Kind,
		"output":     filepath.Clean(*output),
		"createdAt":  manifest.CreatedAt,
		"image":      manifest.Image,
		"config":     manifest.ConfigSource,
		"webhookKey": manifest.WebhookKeySource,
		"summary":    manifest.Summary,
		"files":      len(manifest.Entries),
	}, fmt.Sprintf("Created config backup %s\nImage %s (%s)\nSources %d · locked media %d · jobs %d · files %d\n", filepath.Clean(*output), manifest.Image.Version, manifest.Image.Commit, manifest.Summary.Sources, manifest.Summary.LockedMedia, manifest.Summary.Jobs, len(manifest.Entries)))
}

func runRestoreCommand(args []string) error {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	archivePath := flags.String("archive", "", "config backup .tar.gz")
	configDir := flags.String("config-dir", envDefault("MEDIAGRAP_CONFIG_DIR", "/config"), "stopped-instance config directory")
	webhookKey := flags.String("webhook-key", strings.TrimSpace(os.Getenv("MEDIAGRAP_WEBHOOK_KEY_FILE")), "target path for the separately mounted Webhook key")
	apply := flags.Bool("apply", false, "apply the preview")
	confirm := flags.Bool("confirm", false, "confirm the exact preview range")
	jsonOutput := flags.Bool("json", false, "print machine-readable output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*archivePath) == "" {
		return errors.New("--archive is required")
	}
	plan, err := backup.PreviewConfigRestore(context.Background(), *archivePath, *configDir, *webhookKey)
	if err != nil {
		return err
	}
	defer plan.Close()
	if *apply && !*confirm {
		return backup.ErrConfirmationRequired
	}
	if *apply {
		if err := plan.Apply(context.Background(), true); err != nil {
			return err
		}
	}
	result := map[string]any{
		"kind":    plan.Manifest.Kind,
		"archive": filepath.Clean(*archivePath),
		"image":   plan.Manifest.Image,
		"summary": plan.Summary,
		"items":   plan.Items,
		"applied": *apply,
	}
	return printJSONOrText(*jsonOutput, result, restoreText(plan, *apply))
}

func runSidecarCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("sidecar requires backup or restore")
	}
	switch args[0] {
	case "backup":
		return runSidecarBackup(args[1:])
	case "restore":
		return runSidecarRestore(args[1:])
	default:
		return fmt.Errorf("unknown sidecar command %q", args[0])
	}
}

func runSidecarBackup(args []string) error {
	flags := flag.NewFlagSet("sidecar backup", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	root := flags.String("media-root", "", "media root containing sidecars")
	output := flags.String("output", "", "sidecar .tar.gz output path")
	jsonOutput := flags.Bool("json", false, "print machine-readable output")
	var paths stringList
	flags.Var(&paths, "path", "relative NFO/artwork file or directory to include; repeatable")
	if err := flags.Parse(args); err != nil {
		return err
	}
	manifest, err := backup.CreateSidecarBackup(context.Background(), backup.SidecarBackupOptions{
		MediaRoot:  *root,
		Paths:      paths,
		OutputPath: *output,
		Image:      backup.ImageInfo{Version: version, Commit: commit, BuiltAt: builtAt},
	})
	if err != nil {
		return err
	}
	return printJSONOrText(*jsonOutput, map[string]any{
		"kind":      manifest.Kind,
		"output":    filepath.Clean(*output),
		"mediaRoot": manifest.MediaRoot,
		"image":     manifest.Image,
		"files":     len(manifest.Entries),
	}, fmt.Sprintf("Created sidecar backup %s\nMedia root %s\nFiles %d\n", filepath.Clean(*output), manifest.MediaRoot, len(manifest.Entries)))
}

func runSidecarRestore(args []string) error {
	flags := flag.NewFlagSet("sidecar restore", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	archivePath := flags.String("archive", "", "sidecar backup .tar.gz")
	root := flags.String("media-root", "", "target media root")
	file := flags.String("file", "", "restore one relative NFO/artwork file")
	apply := flags.Bool("apply", false, "apply the preview")
	confirm := flags.Bool("confirm", false, "confirm the exact preview range")
	jsonOutput := flags.Bool("json", false, "print machine-readable output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*archivePath) == "" || strings.TrimSpace(*root) == "" {
		return errors.New("--archive and --media-root are required")
	}
	plan, err := backup.PreviewSidecarRestore(context.Background(), *archivePath, *root, *file)
	if err != nil {
		return err
	}
	defer plan.Close()
	if *apply && !*confirm {
		return backup.ErrConfirmationRequired
	}
	if *apply {
		if err := plan.Apply(context.Background(), true); err != nil {
			return err
		}
	}
	result := map[string]any{
		"kind":    plan.Manifest.Kind,
		"archive": filepath.Clean(*archivePath),
		"image":   plan.Manifest.Image,
		"items":   plan.Items,
		"applied": *apply,
	}
	return printJSONOrText(*jsonOutput, result, sidecarText(plan, *apply))
}

func printJSONOrText(jsonOutput bool, value any, human string) error {
	if jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}
	_, err := fmt.Fprint(os.Stdout, human)
	return err
}

func restoreText(plan *backup.RestorePlan, applied bool) string {
	var builder strings.Builder
	if applied {
		builder.WriteString("Restore applied\n")
	} else {
		builder.WriteString("Restore preview (no files changed)\n")
	}
	fmt.Fprintf(&builder, "Backup image %s (%s)\nSources %d · locked media %d · jobs %d\n", plan.Manifest.Image.Version, plan.Manifest.Image.Commit, plan.Summary.Sources, plan.Summary.LockedMedia, plan.Summary.Jobs)
	for _, item := range plan.Items {
		fmt.Fprintf(&builder, "%s %s %d bytes\n", item.Action, item.TargetPath, item.Size)
	}
	return builder.String()
}

func sidecarText(plan *backup.SidecarRestorePlan, applied bool) string {
	var builder strings.Builder
	if applied {
		builder.WriteString("Sidecar restore applied\n")
	} else {
		builder.WriteString("Sidecar restore preview (no files changed)\n")
	}
	for _, item := range plan.Items {
		fmt.Fprintf(&builder, "%s %s %d bytes\n", item.Action, item.TargetPath, item.Size)
		if item.Diff != "" {
			builder.WriteString(item.Diff)
		}
	}
	return builder.String()
}

func envDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
