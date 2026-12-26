package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

func (s *Service) addRenameDirectories(ctx context.Context, root *os.Root, p *RenamePlan) error {
	var dirs []RenamePlanItem
	selected := make(map[string]bool)
	addDir := func(from, to string) {
		if selected[from] {
			for _, dir := range dirs {
				if dir.CurrentPath == from && dir.PlannedPath != to {
					p.conflict(nil, "scope_changed")
				}
			}
			return
		}
		selected[from] = true
		dir := renameItem("directory", from, to)
		dir.Operation = "rename_dir"
		dirs = append(dirs, dir)
	}
	b := p.baseline
	for _, item := range p.Items {
		selected[item.CurrentPath] = true
		if item.Kind == "video" {
			from, to := filepath.Dir(item.CurrentPath), filepath.Dir(item.PlannedPath)
			if siblingMove(movedPath(from, dirs, false), to) {
				addDir(from, to)
			}
		}
	}
	if len(dirs) == 0 {
		return nil
	}

	for i := range dirs {
		dir := &dirs[i]
		if movedPath(dir.CurrentPath, dirs[:i], false) != dir.CurrentPath {
			continue // already covered by the outer directory walk
		}
		err := fs.WalkDir(root.FS(), dir.CurrentPath, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if selected[path] {
				return nil
			}
			name := entry.Name()
			ext := strings.ToLower(filepath.Ext(name))
			kind := auditExtensions[ext]
			if entry.IsDir() {
				kind = "directory"
				if strings.EqualFold(name, "extra") || strings.EqualFold(name, "extras") {
					supplemental, err := s.indexedSupplementalDirectory(ctx, b.SourceID, b.Root, filepath.Join(b.Root, path))
					if err != nil {
						return err
					}
					if supplemental {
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
				var missing bool
				err := s.db.QueryRowContext(ctx, `SELECT id,missing FROM media_items WHERE source_id=? AND relative_path=?`, b.SourceID, path).Scan(&item.MediaItemID, &missing)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				_, _, _, episode := parseEpisodeHint(name)
				if b.ShowID != 0 || episode {
					p.conflict(&item, "scope_changed")
				} else if missing {
					p.conflict(&item, "source_changed")
				}
			}
			p.Items = append(p.Items, item)
			return nil
		})
		if err != nil {
			return errors.New("cannot verify the complete directory rename")
		}
	}
	p.Items = append(dirs, p.Items...)
	return nil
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
		if err != nil || !info.IsDir() {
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
		if renameParent(root, current, false) != nil || renameParent(root, target, false) != nil {
			p.conflict(it, "unsafe_path")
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
		if it.Kind == "video" {
			var occupied bool
			if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE source_id=? AND relative_path=?)`,
				p.baseline.SourceID, target).Scan(&occupied); err != nil {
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
