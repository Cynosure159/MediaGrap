package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/mediagrap/mediagrap/internal/files"
)

type renameStat struct {
	Identity       string
	Size, Modified int64
	Mode           os.FileMode
}

func renameIdentity(info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}

func renameFileStat(info os.FileInfo) renameStat {
	return renameStat{renameIdentity(info), info.Size(), info.ModTime().UnixNano(), info.Mode()}
}

func siblingMove(from, to string) bool {
	return from != "." && to != "." && from != to && filepath.Dir(from) == filepath.Dir(to)
}

// Directory moves are ordered outermost first. Use the original prefix for
// descendants and the final prefix for lookups against the destination.
func movedPath(path string, dirs []RenamePlanItem, reverse bool) string {
	for i := len(dirs) - 1; i >= 0; i-- {
		dir := dirs[i]
		from, to := dir.CurrentPath, dir.PlannedPath
		if reverse {
			from, to = to, from
		}
		if strings.HasPrefix(path, from+string(filepath.Separator)) {
			return to + path[len(from):]
		}
	}
	return path
}

func separateTrees(a, b string) bool {
	return a != "." && b != "." && a != b &&
		!strings.HasPrefix(a, b+string(filepath.Separator)) &&
		!strings.HasPrefix(b, a+string(filepath.Separator))
}

func pathWithin(parent, child string) bool {
	parent = filepath.Clean(parent)
	child = filepath.Clean(child)
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// checkRenameOwnership applies the planned names to each affected directory
// and runs the same longest-video-stem attribution used by file audit. This
// prevents a subtitle or NFO from silently changing owners when another video
// already occupies the new stem.
func (s *Service) checkRenameOwnership(ctx context.Context, root *os.Root, p *RenamePlan) error {
	items := make(map[string]RenamePlanItem, len(p.Items))
	var dirs []RenamePlanItem
	for _, item := range p.Items {
		items[item.CurrentPath] = item
		if item.Operation == "rename_dir" {
			dirs = append(dirs, item)
		}
	}

	currentDirs := make(map[string]struct{})
	for _, item := range p.Items {
		if item.Kind != "video" {
			continue
		}
		currentDirs[filepath.Dir(item.CurrentPath)] = struct{}{}
	}
	if len(currentDirs) == 0 {
		return nil
	}

	type plannedDirectory struct {
		names []string
	}
	planned := make(map[string]*plannedDirectory)
	actual := make(map[string]map[string][]auditSidecar)
	sourceEntries := make(map[string]struct{})
	for dir := range currentDirs {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			names = append(names, entry.Name())
		}
		actual[dir] = auditSidecarNames(names)
		for _, name := range names {
			current := filepath.Join(dir, name)
			sourceEntries[current] = struct{}{}
			target := current
			if item, ok := items[current]; ok {
				target = item.PlannedPath
			} else {
				target = movedPath(current, dirs, false)
			}
			targetDir := filepath.Dir(target)
			if planned[targetDir] == nil {
				planned[targetDir] = &plannedDirectory{}
			}
			planned[targetDir].names = append(planned[targetDir].names, filepath.Base(target))
		}
	}
	// Include files already present in each destination directory. They are part
	// of the post-rename attribution even when they are outside the selection.
	// Entries from a scanned source directory are omitted here because their
	// planned destinations were added above, including files that move away.
	for dir, destination := range planned {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			if _, source := currentDirs[dir]; !source {
				// Target-only paths are validated later with the usual unsafe or
				// read-only reason. They may be absent or behind a symlink ancestor.
				continue
			}
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		names := make(map[string]struct{}, len(destination.names))
		for _, name := range destination.names {
			names[name] = struct{}{}
		}
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			current := filepath.Join(dir, entry.Name())
			if _, ok := sourceEntries[current]; ok {
				continue
			}
			if _, ok := names[entry.Name()]; ok {
				continue
			}
			destination.names = append(destination.names, entry.Name())
			names[entry.Name()] = struct{}{}
		}
	}

	for index := range p.Items {
		item := &p.Items[index]
		if item.Kind != "video" || item.Operation == "conflict" {
			continue
		}
		currentDir := filepath.Dir(item.CurrentPath)
		beforeGroup := actual[currentDir][fileStem(item.CurrentPath)]
		if len(beforeGroup) == 0 {
			continue
		}
		targetDir := filepath.Dir(item.PlannedPath)
		after := planned[targetDir]
		if after == nil {
			p.conflict(item, "scope_changed")
			continue
		}
		afterGroup := auditSidecarNames(after.names)[fileStem(item.PlannedPath)]
		expected := make(map[string]struct{}, len(beforeGroup)+1)
		expected[filepath.Base(item.PlannedPath)] = struct{}{}
		for _, sidecar := range beforeGroup {
			current := filepath.Join(currentDir, sidecar.name)
			target := current
			if plannedItem, ok := items[current]; ok {
				target = plannedItem.PlannedPath
			} else {
				target = movedPath(current, dirs, false)
			}
			if filepath.Dir(target) == targetDir {
				expected[filepath.Base(target)] = struct{}{}
			}
		}
		actualPaths := make(map[string]struct{}, len(afterGroup)+1)
		actualPaths[filepath.Base(item.PlannedPath)] = struct{}{}
		for _, sidecar := range afterGroup {
			actualPaths[sidecar.name] = struct{}{}
			if sidecar.ambiguous {
				p.conflict(item, "ambiguous_owner")
			}
		}
		if len(expected) != len(actualPaths) {
			p.conflict(item, "scope_changed")
			continue
		}
		for name := range expected {
			if _, ok := actualPaths[name]; !ok {
				p.conflict(item, "scope_changed")
				break
			}
		}
	}
	return ctx.Err()
}

func (p *RenamePlan) checkSharedAssets(root *os.Root, dir string) error {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return err
	}
	leaving := dir != p.baseline.ShowPath || (dir == "." && p.baseline.TargetShow != ".")
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		sharedImage := auditExtensions[filepath.Ext(name)] == "image" && (isStandardDirectorySidecar(name) || strings.HasPrefix(name, "season"))
		if name == "season.nfo" || (leaving && (name == "tvshow.nfo" || sharedImage)) {
			p.conflict(nil, "ambiguous_owner")
			break
		}
	}
	return nil
}

func (s *Service) checkNestedSourceRoots(ctx context.Context, p *RenamePlan, dir RenamePlanItem) error {
	moving := filepath.Clean(filepath.Join(p.baseline.Root, dir.CurrentPath))
	rows, err := s.db.QueryContext(ctx, `SELECT id,root_path FROM sources WHERE enabled=1 AND id<>?`, p.baseline.SourceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var root string
		if err := rows.Scan(&id, &root); err != nil {
			return err
		}
		if pathWithin(moving, filepath.Clean(root)) {
			p.conflict(nil, "source_root_conflict")
			return nil
		}
	}
	return rows.Err()
}

func directExtraDirectories(entries []fs.DirEntry) bool {
	for _, entry := range entries {
		if entry.IsDir() && entry.Type()&os.ModeSymlink == 0 && (strings.EqualFold(entry.Name(), "extra") || strings.EqualFold(entry.Name(), "extras")) {
			return true
		}
	}
	return false
}

func directMainVideoCount(entries []fs.DirEntry) int {
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !videoExtensions[strings.ToLower(filepath.Ext(entry.Name()))] || isSampleVideo(entry.Name()) {
			continue
		}
		count++
	}
	return count
}

// checkExtraReclassification blocks a move that changes whether a direct
// Extra(s) directory belongs to the media catalog. The scanner uses the
// direct-main-video count as that boundary, so the preview must account for
// every planned video move before publishing.
func (s *Service) checkExtraReclassification(ctx context.Context, root *os.Root, p *RenamePlan) error {
	delta := make(map[string]int)
	for _, item := range p.Items {
		if item.Kind != "video" || item.CurrentPath == item.PlannedPath {
			continue
		}
		if isSampleVideo(filepath.Base(item.CurrentPath)) {
			continue
		}
		from, to := filepath.Dir(item.CurrentPath), filepath.Dir(item.PlannedPath)
		if from == to {
			continue
		}
		delta[from]--
		delta[to]++
	}
	for dir, change := range delta {
		if change == 0 {
			continue
		}
		entries, err := fs.ReadDir(root.FS(), dir)
		if errors.Is(err, os.ErrNotExist) {
			entries = nil
		} else if err != nil {
			p.conflict(nil, "unsafe_path")
			continue
		}
		if !directExtraDirectories(entries) {
			continue
		}
		before := directMainVideoCount(entries)
		after := before + change
		if (before == 0) != (after == 0) {
			p.conflict(nil, "scope_changed")
		}
	}
	return ctx.Err()
}

func (s *Service) addRenameDirectories(ctx context.Context, root *os.Root, p *RenamePlan) error {
	b := p.baseline
	var dirs []RenamePlanItem
	selected := make(map[string]bool)
	moves := make(map[string]string)
	addDir := func(from, to string) {
		if previous, ok := moves[from]; ok {
			if previous != to {
				p.conflict(nil, "scope_changed")
			}
			return
		}
		selected[from] = true
		moves[from] = to
		dir := renameItem("directory", from, to)
		dir.Operation = "rename_dir"
		dirs = append(dirs, dir)
	}
	shared := make(map[string]bool)
	if b.ShowID != 0 && b.ShowPath != b.TargetShow {
		if b.ShowPath == "." {
			shared["."] = true
		} else if !separateTrees(b.ShowPath, b.TargetShow) {
			p.conflict(nil, "scope_changed")
		} else {
			// The parent moves first, including tvshow.nfo and artwork. A
			// nested season move still uses its original path in the preview.
			addDir(b.ShowPath, b.TargetShow)
		}
	}
	for _, item := range p.Items {
		selected[item.CurrentPath] = true
		if item.Kind != "video" {
			continue
		}
		from, to := filepath.Dir(item.CurrentPath), filepath.Dir(item.PlannedPath)
		if b.ShowID == 0 {
			if siblingMove(from, to) {
				addDir(from, to)
			}
			continue
		}
		mapped := movedPath(from, dirs, false)
		if from == b.ShowPath {
			mapped = b.TargetShow
		}
		if mapped == to {
			continue
		}
		if from != b.ShowPath && separateTrees(mapped, to) {
			addDir(from, to)
			continue
		}
		// The source root cannot move, nor can a season directory be
		// renamed over its parent. Leave no known shared asset behind.
		shared[from] = true
	}
	for dir := range shared {
		if err := p.checkSharedAssets(root, dir); err != nil {
			return err
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool {
		return strings.Count(dirs[i].CurrentPath, "/") < strings.Count(dirs[j].CurrentPath, "/")
	})

	if len(dirs) == 0 {
		return nil
	}
	for _, dir := range dirs {
		if err := s.checkNestedSourceRoots(ctx, p, dir); err != nil {
			return err
		}
	}

	for i := range dirs {
		dir := &dirs[i]
		if movedPath(dir.CurrentPath, dirs[:i], false) != dir.CurrentPath {
			continue // already covered by the outer directory walk
		}
		indexed, err := s.renameDirectoryVideos(ctx, p, dir)
		if err != nil {
			return err
		}
		err = fs.WalkDir(root.FS(), dir.CurrentPath, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			id := indexed[path]
			delete(indexed, path)
			if selected[path] {
				return nil
			}
			name := entry.Name()
			ext := strings.ToLower(filepath.Ext(name))
			kind := auditExtensions[ext]
			if entry.IsDir() {
				kind = "directory"
				if strings.EqualFold(name, "extra") || strings.EqualFold(name, "extras") {
					parentEntries, parentErr := fs.ReadDir(root.FS(), filepath.Dir(path))
					if parentErr != nil {
						return parentErr
					}
					supplemental, err := s.indexedSupplementalDirectory(ctx, b.SourceID, b.Root, filepath.Join(b.Root, path))
					if err != nil {
						return err
					}
					if supplemental || entriesHaveMainVideo(parentEntries) {
						p.conflict(dir, "scope_changed")
						return fs.SkipDir
					}
				}
			} else if videoExtensions[ext] {
				if isSampleVideo(name) {
					p.conflict(dir, "scope_changed")
					return nil
				}
				kind = "video"
			} else if kind == "" {
				kind = "other"
			}
			item := renameItem(kind, path, movedPath(path, dirs, false))
			item.Operation = "move_with_dir"
			if kind == "video" {
				item.MediaItemID = id
				_, _, _, episode := parseEpisodeHint(name)
				if b.ShowID != 0 || episode {
					p.conflict(&item, "scope_changed")
				}
			}
			p.Items = append(p.Items, item)
			return nil
		})
		if err != nil {
			return errors.New("cannot verify the complete directory rename")
		}
		if len(indexed) > 0 {
			p.conflict(dir, "source_changed")
		}
	}
	p.Items = append(dirs, p.Items...)
	return nil
}

// Every catalog path advanced by the directory UPDATE must be present in the
// preview. A sibling can disappear on disk before a scan marks it missing.
func (s *Service) renameDirectoryVideos(ctx context.Context, p *RenamePlan, dir *RenamePlanItem) (map[string]int64, error) {
	prefix := dir.CurrentPath + string(filepath.Separator)
	rows, err := s.db.QueryContext(ctx, `SELECT id,relative_path,missing FROM media_items
		WHERE source_id=? AND substr(relative_path,1,length(?))=?`, p.baseline.SourceID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	indexed := map[string]int64{}
	for rows.Next() {
		var id int64
		var path string
		var missing bool
		if err = rows.Scan(&id, &path, &missing); err != nil {
			return nil, err
		}
		if missing {
			p.conflict(dir, "source_changed")
		}
		indexed[path] = id
	}
	return indexed, rows.Err()
}

// A preview checks up to the nearest existing ancestor. Only execution may
// create the remaining directories, each relative to the trusted source.
func renameParent(root *os.Root, path string, create bool) error {
	if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path {
		return files.ErrOutsideMediaRoot
	}
	parent := "."
	for _, part := range strings.Split(filepath.Dir(path), string(filepath.Separator)) {
		child := filepath.Join(parent, part)
		info, err := root.Lstat(child)
		if errors.Is(err, os.ErrNotExist) {
			if !create {
				break
			}
			if err = root.Mkdir(child, 0755); err != nil {
				return err
			}
			info, err = root.Lstat(child)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return files.ErrOutsideMediaRoot
		}
		parent = child
	}
	if !isWritable(filepath.Join(root.Name(), parent)) {
		return os.ErrPermission
	}
	return nil
}

func (s *Service) checkRenamePaths(ctx context.Context, root *os.Root, p *RenamePlan) error {
	var dirs []RenamePlanItem
	targets := make(map[string]*RenamePlanItem)
	for i := range p.Items {
		it := &p.Items[i]
		if it.Operation == "rename_dir" {
			dirs = append(dirs, *it)
		}
		key := strings.ToLower(it.PlannedPath)
		if other := targets[key]; other != nil {
			p.conflict(other, "target_conflict")
			p.conflict(it, "target_conflict")
		}
		targets[key] = it
	}
	for i := range p.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		it := &p.Items[i]
		current, target := it.CurrentPath, it.PlannedPath
		parentErr := renameParent(root, current, false)
		if parentErr == nil {
			parentErr = renameParent(root, target, false)
		}
		if parentErr != nil {
			if errors.Is(parentErr, os.ErrPermission) {
				p.conflict(it, "read_only")
			} else {
				p.conflict(it, "unsafe_path")
			}
			continue
		}
		info, err := root.Lstat(current)
		if err != nil {
			p.conflict(it, "source_changed")
			continue
		}
		if (it.Kind == "directory" && !info.IsDir()) || (it.Kind != "directory" && !info.Mode().IsRegular()) {
			p.conflict(it, "unsafe_path")
			continue
		}
		p.baseline.Files[current] = renameFileStat(info)
		for dir := filepath.Dir(target); dir != "."; dir = filepath.Dir(dir) {
			if parent := targets[strings.ToLower(dir)]; parent != nil && parent.Kind != "directory" {
				p.conflict(it, "target_conflict")
			}
		}
		if current == target {
			if movedPath(current, dirs, false) != current {
				p.conflict(it, "scope_changed")
			}
			continue
		}
		if _, err := root.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			p.conflict(it, "target_conflict")
		}
		// A currently absent target can be occupied as soon as its parent
		// moves, before the first basename operation.
		if old := movedPath(target, dirs, true); old != target && old != current {
			if _, err := root.Lstat(old); !errors.Is(err, os.ErrNotExist) {
				p.conflict(it, "target_conflict")
			}
		}
		if it.Operation == "rename_dir" {
			// Even an empty destination on disk can have indexed paths.
			// Check each intermediate tree before moving the outer directory.
			prefix := target + string(filepath.Separator)
			var occupied bool
			if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE source_id=? AND substr(relative_path,1,length(?))=?)`, p.baseline.SourceID, prefix, prefix).Scan(&occupied); err != nil {
				return err
			}
			if occupied {
				p.conflict(it, "target_conflict")
			}
		}
		if it.Kind == "video" {
			var occupied bool
			if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE source_id=? AND relative_path=?)`, p.baseline.SourceID, target).Scan(&occupied); err != nil {
				return err
			}
			if occupied {
				p.conflict(it, "target_conflict")
			}
			if err := s.checkExtraTarget(ctx, root, p, it); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) checkExtraTarget(ctx context.Context, root *os.Root, p *RenamePlan, item *RenamePlanItem) error {
	for dir := filepath.Dir(item.PlannedPath); dir != "."; dir = filepath.Dir(dir) {
		name := filepath.Base(dir)
		if !strings.EqualFold(name, "extra") && !strings.EqualFold(name, "extras") {
			continue
		}
		b := p.baseline
		indexed, err := s.indexedSupplementalDirectory(ctx, b.SourceID, b.Root, filepath.Join(b.Root, dir))
		if err != nil {
			return err
		}
		entries, err := fs.ReadDir(root.FS(), filepath.Dir(dir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if indexed || entriesHaveMainVideo(entries) {
			p.conflict(item, "scope_changed")
		}
	}
	return nil
}
