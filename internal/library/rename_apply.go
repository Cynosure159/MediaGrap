package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

func (s *Service) ApplyRenamePlan(ctx context.Context, planID string, progressFn func(int, string)) error {
	return s.applyRename(ctx, planID, 0, func(current, total int, message string) {
		if progressFn != nil {
			progressFn(current, message)
		}
	})
}

// RetryRenameIndex rebuilds sidecar rows for an already moved plan. It does
// not rename or rewrite any file.
func (s *Service) RetryRenameIndex(ctx context.Context, planID string) (RenamePlan, error) {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return RenamePlan{}, err
	}
	defer release()
	p, err := s.GetRenamePlan(ctx, planID)
	if err != nil {
		return RenamePlan{}, err
	}
	if p.State != "applied" {
		return p, errors.New("rename files must be moved before their index can be retried")
	}
	snapshots := make(map[string]directorySnapshot)
	for _, item := range p.Items {
		if item.Kind != "video" || item.MediaItemID == 0 || item.Status != "success" {
			continue
		}
		if !filepath.IsLocal(item.PlannedPath) {
			p.IndexState, p.IndexError = "pending", "rename target is outside the source"
			_ = s.setRenameIndexState(ctx, p.ID, p.IndexState, p.IndexError)
			return p, errors.New(p.IndexError)
		}
		targetInfo, statErr := os.Lstat(filepath.Join(p.baseline.Root, item.PlannedPath))
		if statErr != nil || !targetInfo.Mode().IsRegular() {
			p.IndexState = "pending"
			if statErr != nil {
				p.IndexError = statErr.Error()
			} else {
				p.IndexError = fmt.Sprintf("rename target video %q is not a regular file", item.PlannedPath)
			}
			_ = s.setRenameIndexState(ctx, p.ID, p.IndexState, p.IndexError)
			return p, errors.New(p.IndexError)
		}
		directory := filepath.Dir(item.PlannedPath)
		snapshot, ok := snapshots[directory]
		if !ok {
			entries, readErr := s.readDirectory(filepath.Join(p.baseline.Root, directory))
			if readErr != nil {
				p.IndexState, p.IndexError = "pending", readErr.Error()
				_ = s.setRenameIndexState(ctx, p.ID, p.IndexState, p.IndexError)
				return p, readErr
			}
			snapshot = newDirectorySnapshot(entries)
			snapshots[directory] = snapshot
		}
		if err := s.recordSidecarAssets(ctx, item.MediaItemID, snapshot.sidecars(p.baseline.Root, item.PlannedPath)); err != nil {
			p.IndexState, p.IndexError = "pending", err.Error()
			_ = s.setRenameIndexState(ctx, p.ID, p.IndexState, p.IndexError)
			return p, err
		}
	}
	p.IndexState, p.IndexError = "updated", ""
	if err := s.setRenameIndexState(ctx, p.ID, p.IndexState, ""); err != nil {
		return p, err
	}
	return p, nil
}

func (s *Service) setRenameIndexState(ctx context.Context, planID, state, detail string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE rename_plans SET index_state=?,index_error=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, state, detail, planID)
	return err
}

func (s *Service) applyRename(ctx context.Context, planID string, jobID int64, progress jobs.ProgressFunc) (err error) {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer release()
	p, err := s.GetRenamePlan(ctx, planID)
	if err != nil {
		return err
	}
	s.logger.Info("rename application started", "plan_id", planID, "job_id", jobID, "source_id", p.baseline.SourceID)
	defer func() {
		s.logger.Info("rename application finished", "plan_id", planID, "job_id", jobID, "state", p.State, "success", err == nil)
	}()
	if p.State != "previewed" || p.HasConflicts {
		return errors.New("rename plan requires a new preview")
	}

	// Resolve targets again under the shared mutation lock. This includes new
	// siblings, metadata used by the template, and any incoming directory tree.
	live, err := s.buildRename(ctx, p, true)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || live.HasConflicts || !slices.Equal(p.Items, live.Items) || !reflect.DeepEqual(p.baseline, live.baseline) {
		reason := "source_changed"
		if len(live.Warnings) > 0 {
			reason = live.Warnings[0]
		}
		for i := range p.Items {
			item := &p.Items[i]
			item.Status = "skipped"
			if p.baseline.Files[item.CurrentPath] != live.baseline.Files[item.CurrentPath] ||
				(i < len(live.Items) && live.Items[i].Conflict) {
				item.Status = "failed"
				p.conflict(item, reason)
			}
		}
		p.conflict(nil, reason)
		if err := s.saveRenameState(ctx, &p, "conflicted", "rename_apply", jobID); err != nil {
			return err
		}
		return fmt.Errorf("rename preview expired (%s); preview again", reason)
	}
	root, err := s.OpenTVJobRoot(p.baseline.Root)
	if err != nil {
		return err
	}
	defer root.Close()

	// A crash after this commit must never make the preview executable again.
	// Each completed publication has its own audit row, even before finalization.
	intent := p
	intent.Items = slices.Clone(p.Items)
	intent.Warnings = []string{"needs_review"}
	for i := range intent.Items {
		intent.Items[i].Status = "needs_review"
	}
	if err := s.saveRenameState(ctx, &intent, "needs_review", "rename_intent", jobID); err != nil {
		return err
	}
	p.State = intent.State
	result := s.executeRename(ctx, root, &p, progress)
	if err := s.saveRenameState(context.WithoutCancel(ctx), &p, result, "rename_apply", jobID); err != nil {
		return fmt.Errorf("rename result requires review: %w", err)
	}
	switch result {
	case "needs_review":
		return errors.New("rename partially completed; review the files and audit before continuing")
	case "failed":
		return errors.New("rename failed; check the files and preview again")
	}
	return nil
}

func (s *Service) saveRenameState(ctx context.Context, p *RenamePlan, state, action string, jobID int64) error {
	items, _ := json.Marshal(p.Items)
	warnings, _ := json.Marshal(p.Warnings)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE rename_plans SET state=?,items_json=?,warnings_json=?,has_conflicts=?,index_state=?,index_error=?,
		applied_at=CASE WHEN ?='applied' THEN CURRENT_TIMESTAMP ELSE applied_at END,updated_at=CURRENT_TIMESTAMP
		WHERE id=? AND state=?`, state, string(items), string(warnings), p.HasConflicts, p.IndexState, p.IndexError, state, p.ID, p.State)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("rename plan state changed")
	}
	if err = p.audit(ctx, tx, action, state, jobID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	p.State = state
	return nil
}

func (s *Service) executeRename(ctx context.Context, root *os.Root, p *RenamePlan, progress jobs.ProgressFunc) string {
	// Once an operation publishes, cancellation must still record its outcome.
	recordCtx := context.WithoutCancel(ctx)
	var movedDirs []RenamePlanItem
	b := p.baseline
	movedShow := false
	changed := false
	failed := false
	for i := range p.Items {
		item := &p.Items[i]
		current := movedPath(item.CurrentPath, movedDirs, false)
		if current == item.PlannedPath {
			item.Status = "success"
		} else {
			moved, err := moveRenameItem(ctx, root, current, item.PlannedPath, p.baseline.Files[item.CurrentPath])
			if moved {
				changed = true
				if item.Operation == "rename_dir" {
					movedDirs = append(movedDirs, *item)
					if item.CurrentPath == b.ShowPath {
						movedShow = true
					}
				}
				if recordErr := s.recordRename(recordCtx, p, item, current); recordErr != nil {
					err = recordErr
				}
			}
			if err != nil {
				item.Status, item.Reason = "failed", "source_changed"
				if errors.Is(err, files.ErrTargetConflict) {
					item.Reason = "target_conflict"
				} else if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
					item.Reason = "read_only"
				}
				if moved || current != item.CurrentPath {
					item.Status, item.Reason = "needs_review", "needs_review"
				}
				p.Warnings = append(p.Warnings, item.Reason)
				failed = true
				break
			}
			item.Status = "success"
		}
		progress(i+1, len(p.Items), "Renamed "+item.Kind)
	}
	if !failed && !movedShow && b.ShowID != 0 && b.ShowPath != b.TargetShow {
		if err := s.updateRenameShow(recordCtx, b); err != nil {
			failed = true
		}
	}
	snapshots := make(map[string]directorySnapshot)
	indexPending := false
	indexError := ""
	for i := range p.Items {
		item := &p.Items[i]
		path := movedPath(item.CurrentPath, movedDirs, false)
		if item.Status == "success" {
			path = item.PlannedPath
		} else if item.Status == "pending" {
			switch {
			case path == item.PlannedPath:
				item.Status = "success"
			case path != item.CurrentPath:
				item.Status, item.Reason = "needs_review", "needs_review"
			default:
				item.Status = "skipped"
			}
		}
		if item.MediaItemID != 0 && item.Kind == "video" && path != item.CurrentPath {
			dir := filepath.Dir(path)
			snapshot, ok := snapshots[dir]
			if !ok {
				entries, err := s.readDirectory(filepath.Join(b.Root, dir))
				if err != nil {
					indexPending = true
					indexError = err.Error()
					s.logger.Warn("rename index directory refresh pending", "plan_id", p.ID, "media_item_id", item.MediaItemID, "error", err)
					continue
				}
				snapshot = newDirectorySnapshot(entries)
				snapshots[dir] = snapshot
			}
			if err := s.recordSidecarAssets(recordCtx, item.MediaItemID, snapshot.sidecars(b.Root, path)); err != nil {
				indexPending = true
				indexError = err.Error()
				s.logger.Warn("rename index refresh pending", "plan_id", p.ID, "media_item_id", item.MediaItemID, "error", err)
			}
		}
	}
	if indexPending {
		p.IndexState, p.IndexError = "pending", indexError
	} else {
		p.IndexState, p.IndexError = "updated", ""
	}
	if !failed {
		return "applied"
	}
	if changed {
		if !slices.Contains(p.Warnings, "needs_review") {
			p.Warnings = append(p.Warnings, "needs_review")
		}
		return "needs_review"
	}
	return "failed"
}

// Keep catalog identity in step with each physical move, including an
// intermediate directory path if a later basename operation cannot finish.
func (s *Service) recordRename(ctx context.Context, p *RenamePlan, item *RenamePlanItem, current string) error {
	b := p.baseline
	var mediaID any = p.MediaItemID
	switch item.Kind {
	case "directory":
		prefix := current + string(filepath.Separator)
		_, err := s.db.ExecContext(ctx, `UPDATE media_items SET relative_path=? || substr(relative_path,length(?)+1),scan_fingerprint=''
			WHERE source_id=? AND missing=0 AND substr(relative_path,1,length(?))=?`,
			item.PlannedPath, current, b.SourceID, prefix, prefix)
		if err != nil {
			return err
		}
		if item.CurrentPath == b.ShowPath {
			if err := s.updateRenameShow(ctx, b); err != nil {
				return err
			}
		}
	case "video":
		mediaID = item.MediaItemID
		result, err := s.db.ExecContext(ctx, `UPDATE media_items SET relative_path=?,scan_fingerprint=''
			WHERE id=? AND source_id=? AND relative_path=? AND missing=0`, item.PlannedPath, item.MediaItemID, b.SourceID, current)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.New("renamed media no longer indexed at its previous path")
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_entries(action,media_item_id,show_id,target_path,detail,outcome,recoverability)
		VALUES('file_rename',?,?,?,?,'success','none')`, mediaID, p.TVShowID, item.PlannedPath, fmt.Sprintf("Plan %s, moved from %s", p.ID, current))
	return err
}

func (s *Service) updateRenameShow(ctx context.Context, b renameBaseline) error {
	result, err := s.db.ExecContext(ctx, `UPDATE tv_shows SET relative_path=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND source_id=? AND relative_path=?`, b.TargetShow, b.ShowID, b.SourceID, b.ShowPath)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("renamed show no longer indexed at its previous path")
	}
	return nil
}

func moveRenameItem(ctx context.Context, root *os.Root, from, to string, expected renameStat) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := renameParent(root, from, false); err != nil {
		return false, err
	}
	info, err := root.Lstat(from)
	if err != nil || renameFileStat(info) != expected {
		return false, errors.New("rename source changed")
	}
	if err := renameParent(root, to, true); err != nil {
		return false, err
	}
	if _, err := root.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		return false, files.ErrTargetConflict
	}
	err = root.Rename(from, to)
	if !errors.Is(err, syscall.EXDEV) || !info.Mode().IsRegular() {
		return err == nil, err
	}
	return copyAcrossDevices(ctx, root, from, to, expected)
}

func copyAcrossDevices(ctx context.Context, root *os.Root, from, to string, expected renameStat) (bool, error) {
	src, err := root.Open(from)
	if err != nil {
		return false, err
	}
	defer src.Close()
	temp := filepath.Join(filepath.Dir(to), ".mediagrap-"+uuid.NewString()+".tmp")
	dst, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return false, err
	}
	defer root.Remove(temp)
	for remaining := expected.Size; remaining > 0 && err == nil; {
		if err = ctx.Err(); err != nil {
			break
		}
		var n int64
		n, err = io.CopyN(dst, src, min(remaining, 1<<20))
		remaining -= n
	}
	if err == nil {
		err = dst.Chmod(expected.Mode.Perm())
	}
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	if info, err := root.Lstat(from); err != nil || renameFileStat(info) != expected {
		return false, errors.New("rename source changed during copy")
	}
	if _, err := root.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		return false, files.ErrTargetConflict
	}
	if err := root.Rename(temp, to); err != nil {
		return false, err
	}
	return true, root.Remove(from)
}
