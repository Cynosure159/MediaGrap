// Package backup implements the offline backup and restore workflows.
//
// Config backups are intentionally separate from the running HTTP process. A
// caller stops MediaGrap, creates a tar.gz containing the complete config
// directory and the optional Webhook key, and can then preview a restore before
// applying it. Media sidecars use a second archive so a config restore never
// rewrites media files.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

const (
	ManifestVersion      = 1
	configArchivePrefix  = "config/"
	webhookArchivePath   = "secrets/webhook.key"
	sidecarArchivePrefix = "media/"
	maxArchiveFileSize   = int64(4 << 30)
	configPlanPrefix     = ".mediagrap-restore-plan-config-"
	sidecarPlanPrefix    = ".mediagrap-restore-plan-sidecar-"
)

var (
	ErrConfirmationRequired = errors.New("explicit restore confirmation is required")
	ErrRestoreChanged       = errors.New("a restore target changed after preview; preview again")
	ErrRestoreConflict      = errors.New("a restore target is not a regular file")
	ErrRestorePreview       = errors.New("restore preview is unavailable; preview again before applying")
)

const restorePlanVersion = 1

// ImageInfo records the build that created a backup. The values come from the
// binary's reviewed build metadata and are never secrets.
type ImageInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	BuiltAt string `json:"builtAt"`
}

type Manifest struct {
	FormatVersion    int             `json:"formatVersion"`
	Kind             string          `json:"kind"`
	CreatedAt        string          `json:"createdAt"`
	Image            ImageInfo       `json:"image"`
	ConfigSource     string          `json:"configSource,omitempty"`
	WebhookKeySource string          `json:"webhookKeySource,omitempty"`
	MediaRoot        string          `json:"mediaRoot,omitempty"`
	Summary          ConfigSummary   `json:"summary,omitempty"`
	Entries          []ManifestEntry `json:"entries"`
}

type ManifestEntry struct {
	ArchivePath  string `json:"archivePath"`
	RelativePath string `json:"relativePath"`
	Role         string `json:"role"`
	Size         int64  `json:"size"`
	Mode         uint32 `json:"mode"`
}

// ConfigSummary is copied into a backup manifest and recalculated from the
// staged database during restore preview.
type ConfigSummary struct {
	Sources     int            `json:"sources"`
	LockedMedia int            `json:"lockedMedia"`
	Jobs        int            `json:"jobs"`
	JobsByState map[string]int `json:"jobsByState,omitempty"`
}

type ConfigBackupOptions struct {
	ConfigDir      string
	WebhookKeyPath string
	OutputPath     string
	Image          ImageInfo
}

type SidecarBackupOptions struct {
	MediaRoot  string
	Paths      []string
	OutputPath string
	Image      ImageInfo
}

type RestoreItem struct {
	Role         string `json:"role"`
	ArchivePath  string `json:"archivePath"`
	RelativePath string `json:"relativePath"`
	TargetPath   string `json:"targetPath"`
	Action       string `json:"action"`
	Size         int64  `json:"size"`
	CurrentSize  int64  `json:"currentSize"`
	Diff         string `json:"diff,omitempty"`
}

type RestorePlan struct {
	Manifest Manifest      `json:"manifest"`
	Items    []RestoreItem `json:"items"`
	Summary  ConfigSummary `json:"summary"`

	archivePath string
	stageDir    string
	configDir   string
	keyPath     string
	current     map[string]fileSnapshot
	baseline    map[string]persistedSnapshot
	targetRoles map[string]string
}

type SidecarRestorePlan struct {
	Manifest Manifest      `json:"manifest"`
	Items    []RestoreItem `json:"items"`

	archivePath  string
	stageDir     string
	mediaRoot    string
	relativeFile string
	current      map[string]fileSnapshot
	baseline     map[string]persistedSnapshot
}

type fileSnapshot struct {
	exists bool
	mode   fs.FileMode
	data   []byte
}

type persistedSnapshot struct {
	TargetPath string `json:"targetPath"`
	Exists     bool   `json:"exists"`
	Mode       uint32 `json:"mode"`
	Size       int64  `json:"size"`
	Digest     string `json:"digest,omitempty"`
}

type persistedRestorePlan struct {
	Version       int                 `json:"version"`
	Kind          string              `json:"kind"`
	ArchivePath   string              `json:"archivePath"`
	ArchiveDigest string              `json:"archiveDigest"`
	ConfigDir     string              `json:"configDir,omitempty"`
	WebhookKey    string              `json:"webhookKey,omitempty"`
	MediaRoot     string              `json:"mediaRoot,omitempty"`
	RelativeFile  string              `json:"relativeFile,omitempty"`
	Manifest      Manifest            `json:"manifest"`
	Items         []RestoreItem       `json:"items"`
	Snapshots     []persistedSnapshot `json:"snapshots"`
}

type sourceFile struct {
	path         string
	archivePath  string
	relativePath string
	role         string
	info         fs.FileInfo
}

func CreateConfigBackup(ctx context.Context, options ConfigBackupOptions) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	configDir, err := requireDirectory(options.ConfigDir, "config directory")
	if err != nil {
		return Manifest{}, err
	}
	if strings.TrimSpace(options.OutputPath) == "" {
		return Manifest{}, errors.New("backup output path is required")
	}
	keyPath := strings.TrimSpace(options.WebhookKeyPath)
	if keyPath != "" {
		keyPath, err = filepath.Abs(filepath.Clean(keyPath))
		if err != nil {
			return Manifest{}, err
		}
	}
	files, err := collectTree(configDir, configDir, configArchivePrefix, "config")
	if err != nil {
		return Manifest{}, err
	}
	if keyPath != "" {
		files = excludeSourcePath(files, keyPath)
	}
	if len(files) == 0 {
		return Manifest{}, errors.New("config directory is empty")
	}
	if err := requireDatabase(configDir); err != nil {
		return Manifest{}, err
	}
	if isWithin(options.OutputPath, configDir) {
		return Manifest{}, errors.New("backup output must be outside the config directory")
	}

	manifest := newManifest("config", options.Image)
	manifest.ConfigSource = configDir
	if keyPath != "" {
		key, keyErr := collectFile(keyPath, webhookArchivePath, "webhook-key")
		if keyErr != nil {
			return Manifest{}, keyErr
		}
		files = append(files, key)
		manifest.WebhookKeySource = filepath.Clean(keyPath)
	}
	snapshotFiles, snapshotDir, err := snapshotConfigFiles(files)
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(snapshotDir)
	manifest.Summary, err = summarizeDatabase(filepath.Join(snapshotDir, configArchivePrefix, "mediagrap.db"))
	if err != nil {
		return Manifest{}, err
	}
	manifest.Entries = entriesFor(files)
	if err := writeArchive(ctx, options.OutputPath, manifest, snapshotFiles); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func CreateSidecarBackup(ctx context.Context, options SidecarBackupOptions) (Manifest, error) {
	if err := ctx.Err(); err != nil {
		return Manifest{}, err
	}
	root, err := requireDirectory(options.MediaRoot, "media root")
	if err != nil {
		return Manifest{}, err
	}
	if strings.TrimSpace(options.OutputPath) == "" {
		return Manifest{}, errors.New("backup output path is required")
	}
	if isWithin(options.OutputPath, root) {
		return Manifest{}, errors.New("backup output must be outside the media root")
	}

	files, err := collectSidecars(root, options.Paths)
	if err != nil {
		return Manifest{}, err
	}
	if len(files) == 0 {
		return Manifest{}, errors.New("no NFO or artwork sidecars found")
	}
	manifest := newManifest("sidecar", options.Image)
	manifest.MediaRoot = root
	manifest.Entries = entriesFor(files)
	if err := writeArchive(ctx, options.OutputPath, manifest, files); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func PreviewConfigRestore(ctx context.Context, archivePath, configDir, webhookKeyPath string) (*RestorePlan, error) {
	manifest, stageDir, err := extractArchive(archivePath, "config")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	if strings.TrimSpace(configDir) == "" {
		return nil, errors.New("restore config directory is required")
	}
	configDir, err = filepath.Abs(filepath.Clean(configDir))
	if err != nil {
		return nil, err
	}
	if configDir == string(filepath.Separator) {
		return nil, errors.New("restore config directory is invalid")
	}
	keyPath := strings.TrimSpace(webhookKeyPath)
	if keyPath != "" {
		keyPath, err = filepath.Abs(filepath.Clean(keyPath))
		if err != nil {
			return nil, err
		}
	}
	plan := &RestorePlan{
		Manifest:    manifest,
		archivePath: archivePath,
		stageDir:    stageDir,
		configDir:   configDir,
		keyPath:     keyPath,
		current:     make(map[string]fileSnapshot),
	}
	if keyPath == "" {
		plan.keyPath = ""
	}
	seenTargets := make(map[string]string)
	plan.targetRoles = seenTargets
	if err := plan.buildItems(ctx); err != nil {
		_ = os.RemoveAll(stageDir)
		return nil, err
	}
	cleanup = false
	return plan, nil
}

// RestorePlanPath returns the sidecar file used to carry a preview baseline
// across separate offline CLI invocations. When a target root is provided the
// state stays with that writable mount, while the archive can remain read-only.
func RestorePlanPath(archivePath, kind string, targetRoot ...string) string {
	prefix := configPlanPrefix
	if kind == "sidecar" {
		prefix = sidecarPlanPrefix
	}
	if len(targetRoot) > 0 && strings.TrimSpace(targetRoot[0]) != "" {
		return filepath.Join(absolutePath(targetRoot[0]), prefix+filepath.Base(filepath.Clean(archivePath))+".json")
	}
	return filepath.Clean(archivePath) + "." + kind + ".mediagrap-plan.json"
}

// SavePreview persists the exact actions and target snapshots shown by a
// preview. The file contains digests rather than target contents so a plan
// cannot duplicate the potentially sensitive config or Webhook data.
func (p *RestorePlan) SavePreview(path string) error {
	if p == nil || p.stageDir == "" {
		return ErrRestorePreview
	}
	archiveDigest, err := digestFile(p.archivePath)
	if err != nil {
		return err
	}
	return writePersistedRestorePlan(path, persistedRestorePlan{
		Version:       restorePlanVersion,
		Kind:          p.Manifest.Kind,
		ArchivePath:   absolutePath(p.archivePath),
		ArchiveDigest: archiveDigest,
		ConfigDir:     p.configDir,
		WebhookKey:    p.keyPath,
		Manifest:      p.Manifest,
		Items:         p.Items,
		Snapshots:     persistedSnapshots(p.current),
	})
}

// LoadPreview attaches a persisted preview baseline to a newly extracted
// archive. The newly read files provide the bytes needed for preservation,
// while the persisted snapshots and actions keep the original preview scope.
func (p *RestorePlan) LoadPreview(path string) error {
	state, err := readPersistedRestorePlan(path)
	if err != nil {
		return err
	}
	archiveDigest, err := digestFile(p.archivePath)
	if err != nil {
		return err
	}
	if state.Kind != "config" || state.Version != restorePlanVersion ||
		state.ArchivePath != absolutePath(p.archivePath) ||
		state.ArchiveDigest == "" || state.ArchiveDigest != archiveDigest ||
		state.ConfigDir != p.configDir || state.WebhookKey != p.keyPath ||
		!reflect.DeepEqual(state.Manifest, p.Manifest) {
		return ErrRestorePreview
	}
	baseline, err := baselineMap(state.Snapshots, state.Items)
	if err != nil {
		return err
	}
	p.Items = state.Items
	p.baseline = baseline
	return nil
}

func (p *RestorePlan) buildItems(ctx context.Context) error {
	if p.Manifest.ConfigSource == "" {
		return errors.New("backup manifest has no config source")
	}
	if !hasEntry(p.Manifest, "config/mediagrap.db") {
		return errors.New("config backup does not contain mediagrap.db")
	}
	for _, entry := range p.Manifest.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		var target string
		switch entry.Role {
		case "config":
			var joinErr error
			target, joinErr = safeJoin(p.configDir, entry.RelativePath)
			if joinErr != nil {
				return joinErr
			}
		case "webhook-key":
			if p.keyPath == "" {
				return errors.New("backup contains a Webhook key; provide --webhook-key for restore")
			}
			target = filepath.Clean(p.keyPath)
		default:
			return fmt.Errorf("unsupported config entry role %q", entry.Role)
		}
		if err := validateTargetPath(target); err != nil {
			return err
		}
		if previousRole, exists := p.targetRoles[target]; exists {
			if (previousRole == "config" && entry.Role == "webhook-key") || (previousRole == "webhook-key" && entry.Role == "config") {
				continue
			}
			return fmt.Errorf("backup contains duplicate restore target %q", target)
		}
		p.targetRoles[target] = entry.Role
		stagePath := filepath.Join(p.stageDir, filepath.FromSlash(entry.ArchivePath))
		snapshot, err := readSnapshot(target)
		if err != nil {
			return err
		}
		p.current[target] = snapshot
		item := RestoreItem{Role: entry.Role, ArchivePath: entry.ArchivePath, RelativePath: entry.RelativePath, TargetPath: target, Size: entry.Size}
		item.Action = actionFor(snapshot, stagePath, fs.FileMode(entry.Mode))
		if snapshot.exists {
			item.CurrentSize = int64(len(snapshot.data))
		}
		p.Items = append(p.Items, item)
	}
	summary, err := summarizeDatabase(filepath.Join(p.stageDir, "config", "mediagrap.db"))
	if err != nil {
		return fmt.Errorf("inspect restored database: %w", err)
	}
	p.Summary = summary
	return nil
}

func (p *RestorePlan) Apply(ctx context.Context, confirm bool) error {
	if !confirm {
		return ErrConfirmationRequired
	}
	if p == nil || p.stageDir == "" {
		return errors.New("restore plan is unavailable")
	}
	for _, item := range p.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := readSnapshot(item.TargetPath)
		if err != nil {
			return err
		}
		if expected, ok := p.baseline[item.TargetPath]; ok {
			if !matchesPersistedSnapshot(current, expected) {
				return fmt.Errorf("%w: %s", ErrRestoreChanged, item.TargetPath)
			}
		} else if !sameSnapshot(current, p.current[item.TargetPath]) {
			return fmt.Errorf("%w: %s", ErrRestoreChanged, item.TargetPath)
		}
	}
	mutations, err := prepareRestoreMutations(p.Items, p.Manifest, p.stageDir, p.current)
	if err != nil {
		return err
	}
	if err := applyRestoreMutations(ctx, mutations, p.configDir, ".mediagrap-restore-backup-"); err != nil {
		return err
	}
	_ = os.RemoveAll(p.stageDir)
	p.stageDir = ""
	return nil
}

func (p *RestorePlan) Close() error {
	if p == nil || p.stageDir == "" {
		return nil
	}
	err := os.RemoveAll(p.stageDir)
	p.stageDir = ""
	return err
}

type restoreMutation struct {
	item     RestoreItem
	data     []byte
	mode     fs.FileMode
	previous fileSnapshot
}

func prepareRestoreMutations(items []RestoreItem, manifest Manifest, stageDir string, current map[string]fileSnapshot) ([]restoreMutation, error) {
	mutations := make([]restoreMutation, 0, len(items))
	for _, item := range items {
		if item.Action == "unchanged" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stageDir, filepath.FromSlash(item.ArchivePath)))
		if err != nil {
			return nil, fmt.Errorf("read staged restore %s: %w", item.TargetPath, err)
		}
		mutations = append(mutations, restoreMutation{
			item:     item,
			data:     data,
			mode:     fs.FileMode(itemMode(manifest, item.ArchivePath)),
			previous: current[item.TargetPath],
		})
	}
	return mutations, nil
}

func applyRestoreMutations(ctx context.Context, mutations []restoreMutation, root, backupPrefix string) error {
	if len(mutations) == 0 {
		return nil
	}
	backupDir := filepath.Join(root, backupPrefix+randomSuffix())
	for _, mutation := range mutations {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !mutation.previous.exists {
			continue
		}
		backupPath, err := backupPathFor(mutation.item.TargetPath, root, backupDir)
		if err != nil {
			if mutation.item.Role != "webhook-key" {
				return err
			}
			backupPath = mutation.item.TargetPath + ".mediagrap-restore-backup-" + randomSuffix()
		}
		if err := copyFile(mutation.previous.data, mutation.previous.mode, backupPath); err != nil {
			return fmt.Errorf("preserve %s: %w", mutation.item.TargetPath, err)
		}
	}

	temporary := make([]string, len(mutations))
	cleanupTemporary := func() {
		for _, path := range temporary {
			if path != "" {
				_ = os.Remove(path)
			}
		}
	}
	for i, mutation := range mutations {
		if err := ctx.Err(); err != nil {
			cleanupTemporary()
			return err
		}
		path, err := prepareAtomicFile(mutation.data, mutation.mode, mutation.item.TargetPath)
		if err != nil {
			cleanupTemporary()
			return fmt.Errorf("stage restore %s: %w", mutation.item.TargetPath, err)
		}
		temporary[i] = path
	}

	published := 0
	for i, mutation := range mutations {
		if err := ctx.Err(); err != nil {
			cleanupTemporary()
			return rollbackRestoreMutations(mutations[:published], err)
		}
		if err := os.Rename(temporary[i], mutation.item.TargetPath); err != nil {
			cleanupTemporary()
			return rollbackRestoreMutations(mutations[:published], fmt.Errorf("publish restore %s: %w", mutation.item.TargetPath, err))
		}
		temporary[i] = ""
		published++
	}
	return nil
}

func prepareAtomicFile(data []byte, mode fs.FileMode, target string) (string, error) {
	if err := validateTargetPath(target); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".mediagrap-restore-*.tmp")
	if err != nil {
		return "", err
	}
	temporaryName := temporary.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(temporaryName)
		}
	}()
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return "", err
	}
	if mode.Perm() == 0 {
		mode = 0o644
	}
	if err := temporary.Chmod(mode.Perm()); err != nil {
		temporary.Close()
		return "", err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return temporaryName, nil
}

func rollbackRestoreMutations(published []restoreMutation, cause error) error {
	var rollbackErr error
	for i := len(published) - 1; i >= 0; i-- {
		mutation := published[i]
		if mutation.previous.exists {
			if err := copyFile(mutation.previous.data, mutation.previous.mode, mutation.item.TargetPath); err != nil {
				rollbackErr = errors.Join(rollbackErr, err)
			}
			continue
		}
		if err := os.Remove(mutation.item.TargetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			rollbackErr = errors.Join(rollbackErr, err)
		}
	}
	if rollbackErr != nil {
		return errors.Join(cause, fmt.Errorf("rollback restore: %w", rollbackErr))
	}
	return cause
}

func PreviewSidecarRestore(ctx context.Context, archivePath, mediaRoot, relativeFile string) (*SidecarRestorePlan, error) {
	manifest, stageDir, err := extractArchive(archivePath, "sidecar")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	root, err := filepath.Abs(filepath.Clean(mediaRoot))
	if err != nil {
		return nil, err
	}
	if err := validateTargetPath(root); err != nil {
		return nil, err
	}
	plan := &SidecarRestorePlan{Manifest: manifest, archivePath: archivePath, stageDir: stageDir, mediaRoot: root, current: make(map[string]fileSnapshot)}
	filter := filepath.Clean(strings.TrimSpace(relativeFile))
	if filter == "." {
		filter = ""
	}
	plan.relativeFile = filter
	for _, entry := range manifest.Entries {
		if entry.Role != "sidecar" {
			return nil, fmt.Errorf("unsupported sidecar entry role %q", entry.Role)
		}
		if filter != "" && filepath.Clean(filepath.FromSlash(entry.RelativePath)) != filter {
			continue
		}
		target, err := safeJoin(root, entry.RelativePath)
		if err != nil {
			return nil, err
		}
		if err := validateTargetPath(target); err != nil {
			return nil, err
		}
		stagePath := filepath.Join(stageDir, filepath.FromSlash(entry.ArchivePath))
		snapshot, err := readSnapshot(target)
		if err != nil {
			return nil, err
		}
		plan.current[target] = snapshot
		item := RestoreItem{Role: entry.Role, ArchivePath: entry.ArchivePath, RelativePath: entry.RelativePath, TargetPath: target, Size: entry.Size, Action: actionFor(snapshot, stagePath, fs.FileMode(entry.Mode))}
		if snapshot.exists {
			item.CurrentSize = int64(len(snapshot.data))
		}
		if strings.EqualFold(filepath.Ext(entry.RelativePath), ".nfo") && snapshot.exists {
			proposed, readErr := os.ReadFile(stagePath)
			if readErr != nil {
				return nil, readErr
			}
			item.Diff = textDiff(string(snapshot.data), string(proposed))
		}
		plan.Items = append(plan.Items, item)
	}
	if len(plan.Items) == 0 {
		return nil, errors.New("no matching sidecar entries in backup")
	}
	cleanup = false
	return plan, nil
}

// SavePreview persists the exact sidecar actions and target snapshots shown by
// a preview so a later CLI invocation can apply only that reviewed range.
func (p *SidecarRestorePlan) SavePreview(path string) error {
	if p == nil || p.stageDir == "" {
		return ErrRestorePreview
	}
	archiveDigest, err := digestFile(p.archivePath)
	if err != nil {
		return err
	}
	return writePersistedRestorePlan(path, persistedRestorePlan{
		Version:       restorePlanVersion,
		Kind:          p.Manifest.Kind,
		ArchivePath:   absolutePath(p.archivePath),
		ArchiveDigest: archiveDigest,
		MediaRoot:     p.mediaRoot,
		RelativeFile:  p.relativeFile,
		Manifest:      p.Manifest,
		Items:         p.Items,
		Snapshots:     persistedSnapshots(p.current),
	})
}

// LoadPreview attaches a persisted sidecar preview baseline to a newly
// extracted archive while retaining the new target bytes for preservation.
func (p *SidecarRestorePlan) LoadPreview(path string) error {
	state, err := readPersistedRestorePlan(path)
	if err != nil {
		return err
	}
	archiveDigest, err := digestFile(p.archivePath)
	if err != nil {
		return err
	}
	if state.Kind != "sidecar" || state.Version != restorePlanVersion ||
		state.ArchivePath != absolutePath(p.archivePath) ||
		state.ArchiveDigest == "" || state.ArchiveDigest != archiveDigest ||
		state.MediaRoot != p.mediaRoot || state.RelativeFile != p.relativeFile ||
		!reflect.DeepEqual(state.Manifest, p.Manifest) {
		return ErrRestorePreview
	}
	baseline, err := baselineMap(state.Snapshots, state.Items)
	if err != nil {
		return err
	}
	p.Items = state.Items
	p.baseline = baseline
	return nil
}

func (p *SidecarRestorePlan) Apply(ctx context.Context, confirm bool) error {
	if !confirm {
		return ErrConfirmationRequired
	}
	if p == nil || p.stageDir == "" {
		return errors.New("sidecar restore plan is unavailable")
	}
	for _, item := range p.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := readSnapshot(item.TargetPath)
		if err != nil {
			return err
		}
		if expected, ok := p.baseline[item.TargetPath]; ok {
			if !matchesPersistedSnapshot(current, expected) {
				return fmt.Errorf("%w: %s", ErrRestoreChanged, item.TargetPath)
			}
		} else if !sameSnapshot(current, p.current[item.TargetPath]) {
			return fmt.Errorf("%w: %s", ErrRestoreChanged, item.TargetPath)
		}
	}
	mutations, err := prepareRestoreMutations(p.Items, p.Manifest, p.stageDir, p.current)
	if err != nil {
		return err
	}
	if err := applyRestoreMutations(ctx, mutations, p.mediaRoot, ".mediagrap-sidecar-backup-"); err != nil {
		return err
	}
	_ = os.RemoveAll(p.stageDir)
	p.stageDir = ""
	return nil
}

func (p *SidecarRestorePlan) Close() error {
	if p == nil || p.stageDir == "" {
		return nil
	}
	err := os.RemoveAll(p.stageDir)
	p.stageDir = ""
	return err
}

func collectTree(root, current, prefix, role string) ([]sourceFile, error) {
	var files []sourceFile
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && isPreservationPath(root, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if isPreservationPath(root, path) {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not allowed in backup: %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular file is not allowed in backup: %s", path)
		}
		rel, err := filepath.Rel(current, path)
		if err != nil || !isLocalRelative(rel) {
			return fmt.Errorf("invalid backup path: %s", path)
		}
		files = append(files, sourceFile{path: path, archivePath: filepath.ToSlash(filepath.Join(prefix, rel)), relativePath: filepath.ToSlash(rel), role: role, info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].archivePath < files[j].archivePath })
	return files, nil
}

func excludeSourcePath(files []sourceFile, target string) []sourceFile {
	target = absolutePath(target)
	filtered := make([]sourceFile, 0, len(files))
	for _, file := range files {
		if absolutePath(file.path) == target {
			continue
		}
		filtered = append(filtered, file)
	}
	return filtered
}

func snapshotConfigFiles(files []sourceFile) ([]sourceFile, string, error) {
	directory, err := os.MkdirTemp("", "mediagrap-config-snapshot-")
	if err != nil {
		return nil, "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(directory)
		}
	}()
	snapshots := make([]sourceFile, 0, len(files))
	for _, file := range files {
		destination := filepath.Join(directory, filepath.FromSlash(file.archivePath))
		if err := snapshotFile(file.path, destination, file.info.Mode().Perm(), file.info.Size()); err != nil {
			return nil, "", err
		}
		snapshot := file
		snapshot.path = destination
		snapshots = append(snapshots, snapshot)
	}
	cleanup = false
	return snapshots, directory, nil
}

func snapshotFile(source, destination string, mode fs.FileMode, expectedSize int64) error {
	if expectedSize > maxArchiveFileSize {
		return fmt.Errorf("archive file is too large: %s", source)
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(destination), ".mediagrap-snapshot-*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(mode.Perm()); err != nil {
		temporary.Close()
		return err
	}
	copied, copyErr := io.Copy(temporary, io.LimitReader(input, maxArchiveFileSize+1))
	if copyErr == nil && copied != expectedSize {
		copyErr = fmt.Errorf("file changed while creating backup snapshot: %s", source)
	}
	if copyErr == nil {
		copyErr = temporary.Sync()
	}
	if closeErr := temporary.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return copyErr
	}
	return os.Rename(temporaryName, destination)
}

func collectSidecars(root string, paths []string) ([]sourceFile, error) {
	if len(paths) == 0 {
		return collectSidecarsTree(root, root)
	}
	seen := make(map[string]struct{})
	var files []sourceFile
	for _, raw := range paths {
		path := strings.TrimSpace(raw)
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		path = filepath.Clean(path)
		if !isWithin(path, root) {
			return nil, fmt.Errorf("sidecar path is outside media root: %s", raw)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			if isPreservationPath(root, path) {
				continue
			}
			items, walkErr := collectSidecarsTree(root, path)
			if walkErr != nil {
				return nil, walkErr
			}
			for _, item := range items {
				if _, ok := seen[item.relativePath]; ok {
					continue
				}
				seen[item.relativePath] = struct{}{}
				files = append(files, item)
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("sidecar path is not a regular file: %s", raw)
		}
		if isPreservationPath(root, path) {
			continue
		}
		if !isSidecar(path) {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		files = append(files, sourceFile{path: path, archivePath: filepath.ToSlash(filepath.Join(sidecarArchivePrefix, rel)), relativePath: filepath.ToSlash(rel), role: "sidecar", info: info})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].archivePath < files[j].archivePath })
	return files, nil
}

func collectSidecarsTree(root, start string) ([]sourceFile, error) {
	if isPreservationPath(root, start) {
		return nil, nil
	}
	var files []sourceFile
	err := filepath.WalkDir(start, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if isPreservationPath(root, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not allowed in sidecar backup: %s", path)
		}
		if !isSidecar(path) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular sidecar is not allowed: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || !isLocalRelative(rel) {
			return fmt.Errorf("invalid sidecar path: %s", path)
		}
		files = append(files, sourceFile{path: path, archivePath: filepath.ToSlash(filepath.Join(sidecarArchivePrefix, rel)), relativePath: filepath.ToSlash(rel), role: "sidecar", info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].archivePath < files[j].archivePath })
	return files, nil
}

func collectFile(path, archivePath, role string) (sourceFile, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return sourceFile{}, err
	}
	path = absolute
	info, err := os.Lstat(path)
	if err != nil {
		return sourceFile{}, fmt.Errorf("read %s: %w", role, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return sourceFile{}, fmt.Errorf("%s must be a regular file", role)
	}
	if info.Size() > maxArchiveFileSize {
		return sourceFile{}, fmt.Errorf("%s is too large", role)
	}
	return sourceFile{path: path, archivePath: archivePath, relativePath: filepath.Base(path), role: role, info: info}, nil
}

func writeArchive(ctx context.Context, output string, manifest Manifest, files []sourceFile) error {
	output = filepath.Clean(output)
	parent := filepath.Dir(output)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return err
	}
	temp, err := os.CreateTemp(parent, ".mediagrap-backup-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	gz := gzip.NewWriter(temp)
	tarWriter := tar.NewWriter(gz)
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err == nil {
		err = writeTarBytes(tarWriter, "manifest.json", manifestBytes, 0o600)
	}
	for _, file := range files {
		if err != nil {
			break
		}
		if err = ctx.Err(); err != nil {
			break
		}
		if file.info.Size() > maxArchiveFileSize {
			err = fmt.Errorf("archive file is too large: %s", file.path)
			break
		}
		input, openErr := os.Open(file.path)
		if openErr != nil {
			err = openErr
			break
		}
		header := &tar.Header{Name: file.archivePath, Mode: int64(file.info.Mode().Perm()), Size: file.info.Size(), ModTime: file.info.ModTime(), Typeflag: tar.TypeReg}
		err = tarWriter.WriteHeader(header)
		if err == nil {
			var copied int64
			copied, err = io.Copy(tarWriter, io.LimitReader(input, maxArchiveFileSize+1))
			if err == nil && copied != file.info.Size() {
				err = fmt.Errorf("file changed while backing up: %s", file.path)
			}
		}
		closeErr := input.Close()
		if err == nil {
			err = closeErr
		}
	}
	if closeErr := tarWriter.Close(); err == nil {
		err = closeErr
	}
	if closeErr := gz.Close(); err == nil {
		err = closeErr
	}
	if syncErr := temp.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tempName, output)
}

func extractArchive(archivePath, expectedKind string) (Manifest, string, error) {
	input, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, "", err
	}
	defer input.Close()
	gz, err := gzip.NewReader(input)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("open backup archive: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	stageDir, err := os.MkdirTemp("", "mediagrap-restore-")
	if err != nil {
		return Manifest{}, "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	var manifest Manifest
	seen := make(map[string]bool)
	for {
		header, readErr := reader.Next()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return Manifest{}, "", fmt.Errorf("read backup archive: %w", readErr)
		}
		if header.Name == "" || filepath.IsAbs(header.Name) || !isLocalRelative(filepath.FromSlash(header.Name)) {
			return Manifest{}, "", errors.New("backup archive contains an unsafe path")
		}
		if header.Typeflag != tar.TypeReg {
			if header.Typeflag == tar.TypeDir {
				continue
			}
			return Manifest{}, "", errors.New("backup archive contains a non-regular entry")
		}
		if header.Size < 0 || header.Size > maxArchiveFileSize {
			return Manifest{}, "", errors.New("backup archive entry is too large")
		}
		if header.Name == "manifest.json" {
			if seen[header.Name] {
				return Manifest{}, "", errors.New("duplicate manifest entry")
			}
			if header.Size < 0 || header.Size > 1<<20 {
				return Manifest{}, "", errors.New("backup manifest is too large")
			}
			data, readErr := io.ReadAll(io.LimitReader(reader, 1<<20))
			if readErr != nil {
				return Manifest{}, "", readErr
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return Manifest{}, "", fmt.Errorf("decode backup manifest: %w", err)
			}
			seen[header.Name] = true
			continue
		}
		if !seen["manifest.json"] {
			return Manifest{}, "", errors.New("backup manifest must be first")
		}
		if seen[header.Name] {
			return Manifest{}, "", fmt.Errorf("duplicate archive entry %q", header.Name)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(stageDir, filepath.FromSlash(header.Name))), 0o750); err != nil {
			return Manifest{}, "", err
		}
		path := filepath.Join(stageDir, filepath.FromSlash(header.Name))
		out, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fs.FileMode(header.Mode)&0o777)
		if createErr != nil {
			return Manifest{}, "", createErr
		}
		copied, copyErr := io.Copy(out, io.LimitReader(reader, maxArchiveFileSize+1))
		closeErr := out.Close()
		if copyErr != nil {
			return Manifest{}, "", copyErr
		}
		if closeErr != nil {
			return Manifest{}, "", closeErr
		}
		if copied != header.Size {
			return Manifest{}, "", fmt.Errorf("truncated backup archive entry %q", header.Name)
		}
		seen[header.Name] = true
	}
	if manifest.FormatVersion != ManifestVersion || manifest.Kind != expectedKind {
		return Manifest{}, "", fmt.Errorf("unsupported backup manifest kind or version")
	}
	for _, entry := range manifest.Entries {
		if entry.ArchivePath == "manifest.json" || entry.ArchivePath == "" || seen[entry.ArchivePath] == false {
			return Manifest{}, "", fmt.Errorf("backup manifest entry %q is missing", entry.ArchivePath)
		}
		if filepath.IsAbs(entry.ArchivePath) || !isLocalRelative(filepath.FromSlash(entry.ArchivePath)) {
			return Manifest{}, "", errors.New("backup manifest contains an unsafe path")
		}
		if entry.Size < 0 || entry.Size > maxArchiveFileSize {
			return Manifest{}, "", errors.New("backup manifest entry is too large")
		}
		staged, statErr := os.Stat(filepath.Join(stageDir, filepath.FromSlash(entry.ArchivePath)))
		if statErr != nil || staged.Size() != entry.Size {
			return Manifest{}, "", fmt.Errorf("backup entry %q does not match its manifest size", entry.ArchivePath)
		}
	}
	allowed := make(map[string]bool, len(manifest.Entries))
	for _, entry := range manifest.Entries {
		allowed[entry.ArchivePath] = true
	}
	for path := range seen {
		if path != "manifest.json" && !allowed[path] {
			return Manifest{}, "", fmt.Errorf("backup archive entry %q is not in the manifest", path)
		}
	}
	cleanup = false
	return manifest, stageDir, nil
}

func summarizeDatabase(path string) (ConfigSummary, error) {
	db, err := database.OpenReadOnly(path)
	if err != nil {
		return ConfigSummary{}, err
	}
	defer db.Close()
	var result ConfigSummary
	if err := db.QueryRow(`SELECT COUNT(*) FROM sources`).Scan(&result.Sources); err != nil {
		return ConfigSummary{}, err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_metadata WHERE locked_fields_json <> '[]'`).Scan(&result.LockedMedia); err != nil {
		return ConfigSummary{}, err
	}
	result.JobsByState = make(map[string]int)
	rows, err := db.Query(`SELECT state, COUNT(*) FROM jobs GROUP BY state`)
	if err != nil {
		return ConfigSummary{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var count int
		if err := rows.Scan(&state, &count); err != nil {
			return ConfigSummary{}, err
		}
		result.JobsByState[state] = count
		result.Jobs += count
	}
	return result, rows.Err()
}

func newManifest(kind string, image ImageInfo) Manifest {
	return Manifest{FormatVersion: ManifestVersion, Kind: kind, CreatedAt: time.Now().UTC().Format(time.RFC3339), Image: image}
}

func entriesFor(files []sourceFile) []ManifestEntry {
	entries := make([]ManifestEntry, 0, len(files))
	for _, file := range files {
		entries = append(entries, ManifestEntry{ArchivePath: file.archivePath, RelativePath: file.relativePath, Role: file.role, Size: file.info.Size(), Mode: uint32(file.info.Mode().Perm())})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ArchivePath < entries[j].ArchivePath })
	return entries
}

func writeTarBytes(writer *tar.Writer, name string, data []byte, mode int64) error {
	if err := writer.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := writer.Write(data)
	return err
}

func requireDirectory(path, label string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%s is required", label)
	}
	path, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", label, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", label)
	}
	return path, nil
}

func requireDatabase(configDir string) error {
	info, err := os.Stat(filepath.Join(configDir, "mediagrap.db"))
	if err != nil {
		return fmt.Errorf("config database is unavailable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("config database is not a regular file")
	}
	return nil
}

func safeJoin(root, relative string) (string, error) {
	if filepath.IsAbs(relative) {
		return "", errors.New("archive path must be relative")
	}
	relative = filepath.Clean(filepath.FromSlash(relative))
	if !isLocalRelative(relative) {
		return "", errors.New("archive path escapes its root")
	}
	target := filepath.Join(root, relative)
	if !isWithin(target, root) {
		return "", errors.New("archive path escapes its root")
	}
	return target, nil
}

func validateTargetPath(path string) error {
	path = filepath.Clean(path)
	parent := filepath.Dir(path)
	for {
		info, err := os.Lstat(parent)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("restore path contains a symlink: %s", parent)
			}
			if !info.IsDir() {
				return fmt.Errorf("restore parent is not a directory: %s", parent)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		next := filepath.Dir(parent)
		if next == parent {
			break
		}
		parent = next
	}
	return nil
}

func readSnapshot(path string) (fileSnapshot, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileSnapshot{}, nil
	}
	if err != nil {
		return fileSnapshot{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fileSnapshot{}, fmt.Errorf("%w: %s", ErrRestoreConflict, path)
	}
	if info.Size() > maxArchiveFileSize {
		return fileSnapshot{}, fmt.Errorf("restore target is too large: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fileSnapshot{}, err
	}
	return fileSnapshot{exists: true, mode: info.Mode().Perm(), data: data}, nil
}

func sameSnapshot(a, b fileSnapshot) bool {
	if a.exists != b.exists || a.mode != b.mode {
		return false
	}
	if !a.exists {
		return true
	}
	return string(a.data) == string(b.data)
}

func actionFor(snapshot fileSnapshot, staged string, mode fs.FileMode) string {
	if !snapshot.exists {
		return "create"
	}
	data, err := os.ReadFile(staged)
	if err == nil && mode.Perm() == snapshot.mode.Perm() && string(data) == string(snapshot.data) {
		return "unchanged"
	}
	return "replace"
}

func copyFile(data []byte, mode fs.FileMode, target string) error {
	temporary, err := prepareAtomicFile(data, mode, target)
	if err != nil {
		return err
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func backupPathFor(target, root, backupDir string) (string, error) {
	rel, err := filepath.Rel(root, target)
	if err != nil || !isLocalRelative(rel) {
		return "", errors.New("cannot preserve a restore target outside its root")
	}
	return filepath.Join(backupDir, rel), nil
}

func itemMode(manifest Manifest, archivePath string) uint32 {
	for _, entry := range manifest.Entries {
		if entry.ArchivePath == archivePath {
			return entry.Mode
		}
	}
	return 0o644
}

func hasEntry(manifest Manifest, archivePath string) bool {
	for _, entry := range manifest.Entries {
		if entry.ArchivePath == archivePath {
			return true
		}
	}
	return false
}

func isSidecar(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nfo", ".jpg", ".jpeg", ".png", ".webp", ".tbn":
		return true
	default:
		return false
	}
}

func isPreservationPath(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || !isLocalRelative(rel) {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".mediagrap-sidecar-backup-") ||
			strings.HasPrefix(part, ".mediagrap-restore-backup-") ||
			strings.HasPrefix(part, configPlanPrefix) || strings.HasPrefix(part, sidecarPlanPrefix) {
			return true
		}
	}
	return false
}

func isLocalRelative(path string) bool {
	path = filepath.Clean(path)
	return path != "." && path != ".." && !filepath.IsAbs(path) && !strings.HasPrefix(path, ".."+string(filepath.Separator))
}

func isWithin(path, root string) bool {
	path, pathErr := canonicalPath(path)
	root, rootErr := canonicalPath(root)
	if pathErr != nil || rootErr != nil {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && (rel == "." || isLocalRelative(rel))
}

func canonicalPath(path string) (string, error) {
	absPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	missing := make([]string, 0, 4)
	current := absPath
	for {
		if _, statErr := os.Lstat(current); statErr == nil {
			resolved, evalErr := filepath.EvalSymlinks(current)
			if evalErr != nil {
				return "", evalErr
			}
			resolved, err = filepath.Abs(filepath.Clean(resolved))
			if err != nil {
				return "", err
			}
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		next := filepath.Dir(current)
		if next == current {
			return "", os.ErrNotExist
		}
		missing = append(missing, filepath.Base(current))
		current = next
	}
}

func writePersistedRestorePlan(path string, state persistedRestorePlan) error {
	if strings.TrimSpace(path) == "" {
		return ErrRestorePreview
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".mediagrap-plan-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func readPersistedRestorePlan(path string) (persistedRestorePlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return persistedRestorePlan{}, ErrRestorePreview
		}
		return persistedRestorePlan{}, err
	}
	var state persistedRestorePlan
	if err := json.Unmarshal(data, &state); err != nil {
		return persistedRestorePlan{}, fmt.Errorf("read restore preview: %w", err)
	}
	return state, nil
}

func persistedSnapshots(current map[string]fileSnapshot) []persistedSnapshot {
	paths := make([]string, 0, len(current))
	for path := range current {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	result := make([]persistedSnapshot, 0, len(paths))
	for _, path := range paths {
		snapshot := current[path]
		item := persistedSnapshot{TargetPath: path, Exists: snapshot.exists, Mode: uint32(snapshot.mode.Perm())}
		if snapshot.exists {
			item.Size = int64(len(snapshot.data))
			item.Digest = digestBytes(snapshot.data)
		}
		result = append(result, item)
	}
	return result
}

func baselineMap(snapshots []persistedSnapshot, items []RestoreItem) (map[string]persistedSnapshot, error) {
	if len(snapshots) != len(items) {
		return nil, ErrRestorePreview
	}
	result := make(map[string]persistedSnapshot, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.TargetPath == "" {
			return nil, ErrRestorePreview
		}
		if _, exists := result[snapshot.TargetPath]; exists {
			return nil, ErrRestorePreview
		}
		result[snapshot.TargetPath] = snapshot
	}
	for _, item := range items {
		if _, exists := result[item.TargetPath]; !exists {
			return nil, ErrRestorePreview
		}
	}
	return result, nil
}

func matchesPersistedSnapshot(snapshot fileSnapshot, expected persistedSnapshot) bool {
	if snapshot.exists != expected.Exists || uint32(snapshot.mode.Perm()) != expected.Mode {
		return false
	}
	if !snapshot.exists {
		return true
	}
	return int64(len(snapshot.data)) == expected.Size && digestBytes(snapshot.data) == expected.Digest
}

func digestBytes(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func digestFile(path string) (string, error) {
	input, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer input.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, input); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func absolutePath(path string) string {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return filepath.Clean(path)
	}
	return absolute
}

func randomSuffix() string {
	var bytes [8]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(bytes[:])
}

func textDiff(current, restored string) string {
	if current == restored {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("--- current\n+++ backup\n")
	for _, line := range strings.Split(current, "\n") {
		builder.WriteString("- ")
		builder.WriteString(line)
		builder.WriteByte('\n')
	}
	for _, line := range strings.Split(restored, "\n") {
		builder.WriteString("+ ")
		builder.WriteString(line)
		builder.WriteByte('\n')
	}
	return builder.String()
}
