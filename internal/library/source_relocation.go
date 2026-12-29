package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

type indexedPath struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
}
type PathPage struct {
	Items []indexedPath `json:"items"`
	Next  int64         `json:"next"`
}

func (s *Service) indexedPaths(ctx context.Context, id, after int64, missing bool) (PathPage, error) {
	page := PathPage{Items: []indexedPath{}}
	query := `SELECT id,relative_path FROM media_items WHERE source_id=? AND id>?`
	if missing {
		query += ` AND missing=1`
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY id LIMIT 101`, id, after)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == 100 {
			page.Next = page.Items[99].ID
			break
		}
		var p indexedPath
		if err := rows.Scan(&p.ID, &p.Path); err != nil {
			return page, err
		}
		page.Items = append(page.Items, p)
	}
	return page, rows.Err()
}
func (s *Service) MissingPaths(ctx context.Context, id, after int64) (PathPage, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM sources WHERE id=?`, id).Scan(&exists); err != nil {
		return PathPage{}, err
	}
	return s.indexedPaths(ctx, id, after, true)
}

func directoryIdentity(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("directory identity unavailable")
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}

type Relocation struct {
	identity string
	JobID    int64    `json:"jobId"`
	Old      string   `json:"oldRoot"`
	New      string   `json:"newRoot"`
	Found    int      `json:"found"`
	Absent   int      `json:"absent"`
	Examples []string `json:"missingExamples"`
}

var ErrRelocationConflict = errors.New("source or plan changed; preview again after active jobs finish")
var ErrRelocationPath = errors.New("select a different accessible directory under the configured media roots")

func (s *Service) relocationRoot(path string) (string, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(path) || !s.allowed(path) || !s.allowedResolved(resolved) {
		return "", ErrRelocationPath
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", ErrRelocationPath
	}
	return path, nil
}

func (s *Service) allowedResolved(path string) bool {
	for _, root := range s.roots {
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		relative, err := filepath.Rel(resolvedRoot, path)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
func (s *Service) QueueRelocation(ctx context.Context, id int64, path string) (Job, error) {
	var old string
	if err := s.db.QueryRowContext(ctx, `SELECT root_path FROM sources WHERE id=?`, id).Scan(&old); err != nil {
		return Job{}, err
	}
	path, err := s.relocationRoot(path)
	if err != nil || path == old {
		return Job{}, ErrRelocationPath
	}
	payload, err := json.Marshal(Relocation{Old: old, New: path})
	if err != nil {
		return Job{}, err
	}
	return s.jobs.QueuePayload(ctx, "source_relocation_preview", &id, payload)
}
func (s *Service) previewRelocation(ctx context.Context, job jobs.Job, progress func(int, string)) error {
	var p Relocation
	if err := json.Unmarshal([]byte(job.Payload), &p); err != nil {
		return err
	}
	if _, err := s.relocationRoot(p.New); err != nil {
		return err
	}
	if job.SourceID == nil {
		return errors.New("source was removed")
	}
	id := *job.SourceID
	identity, err := directoryIdentity(p.New)
	if err != nil {
		return err
	}
	p.Examples = []string{}
	var after int64
	for {
		page, err := s.indexedPaths(ctx, id, after, false)
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			if err := ctx.Err(); err != nil {
				return err
			}
			path := filepath.Join(p.New, item.Path)
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			found := false
			if err == nil && s.allowedResolved(resolved) && filepath.IsLocal(item.Path) {
				info, err := os.Stat(path)
				if err != nil {
					return err
				}
				found = info.Mode().IsRegular()
			}
			if found {
				p.Found++
			} else {
				p.Absent++
				if len(p.Examples) < 20 {
					p.Examples = append(p.Examples, item.Path)
				}
			}
		}
		progress(p.Found+p.Absent, "Checked indexed paths")
		if page.Next == 0 {
			break
		}
		after = page.Next
	}
	examples, err := json.Marshal(p.Examples)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO source_relocations(source_id,job_id,old_root,new_root,root_identity,found,absent,examples) VALUES(?,?,?,?,?,?,?,?)`, id, job.ID, p.Old, p.New, identity, p.Found, p.Absent, string(examples))
	return err
}
func (s *Service) Relocation(ctx context.Context, id int64) (Relocation, error) {
	var p Relocation
	var examples string
	err := s.db.QueryRowContext(ctx, `SELECT r.job_id,r.old_root,r.new_root,r.root_identity,r.found,r.absent,r.examples FROM source_relocations r JOIN jobs j ON j.id=r.job_id WHERE r.source_id=? AND j.state='succeeded'`, id).Scan(&p.JobID, &p.Old, &p.New, &p.identity, &p.Found, &p.Absent, &examples)
	if err == nil {
		err = json.Unmarshal([]byte(examples), &p.Examples)
	}
	return p, err
}
func (s *Service) ApplyRelocation(ctx context.Context, id, planID int64) (int64, error) {
	lockValue, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	if !lock.TryLock() {
		return 0, ErrRelocationConflict
	}
	defer lock.Unlock()
	release, err := files.LockMutation(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	p, err := s.Relocation(ctx, id)
	if err != nil {
		return 0, err
	}
	if p.JobID != planID {
		return 0, ErrRelocationConflict
	}
	if _, err := s.relocationRoot(p.New); err != nil {
		return 0, err
	}
	identity, err := directoryIdentity(p.New)
	if err != nil {
		return 0, err
	}
	if identity != p.identity {
		return 0, ErrRelocationConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE sources SET root_path=?,updated_at=CURRENT_TIMESTAMP
WHERE id=? AND root_path=?
AND NOT EXISTS (SELECT 1 FROM sources WHERE root_path=?)
AND EXISTS (SELECT 1 FROM source_relocations WHERE source_id=sources.id AND job_id=?)
AND NOT EXISTS (
 SELECT 1 FROM jobs j WHERE j.state IN ('queued','running') AND (
 j.source_id=sources.id OR
 (j.kind='artwork_download' AND EXISTS (SELECT 1 FROM artwork_plans p JOIN media_items m ON m.id=p.media_item_id WHERE p.id=json_extract(j.payload,'$.planId') AND m.source_id=sources.id)) OR
 (j.kind='tv_artwork_download' AND EXISTS (SELECT 1 FROM tv_artwork_plans p JOIN tv_shows t ON t.id=p.show_id WHERE p.id=json_extract(j.payload,'$.planId') AND t.source_id=sources.id)) OR
 (j.kind='rename_execute' AND EXISTS (SELECT 1 FROM rename_plans p LEFT JOIN media_items m ON m.id=p.media_item_id LEFT JOIN tv_shows t ON t.id=p.tv_show_id WHERE p.id=json_extract(j.payload,'$.planId') AND (m.source_id=sources.id OR t.source_id=sources.id)))
 ))`, p.New, id, p.Old, p.New, p.JobID)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, ErrRelocationConflict
	}
	const media = `SELECT id FROM media_items WHERE source_id=?`
	const shows = `SELECT id FROM tv_shows WHERE source_id=?`
	for _, q := range []string{
		`UPDATE automation_plans SET state='expired' WHERE source_id=? AND state IN ('previewed','approved')`,
		`UPDATE write_plans SET state='conflicted' WHERE state IN ('previewed','failed') AND media_item_id IN (` + media + `)`,
		`UPDATE artwork_plans SET state='conflicted' WHERE state IN ('previewed','queued','running') AND media_item_id IN (` + media + `)`,
		`UPDATE tv_artwork_plans SET state='conflicted' WHERE state IN ('previewed','queued','running') AND show_id IN (` + shows + `)`,
		`UPDATE rename_plans SET state='conflicted' WHERE state='previewed' AND media_item_id IN (` + media + `)`,
		`UPDATE rename_plans SET state='conflicted' WHERE state='previewed' AND tv_show_id IN (` + shows + `)`,
		`DELETE FROM media_probe_cache WHERE media_item_id IN (` + media + `)`,
		`DELETE FROM source_relocations WHERE source_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return 0, err
		}
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO jobs(kind,source_id,state,payload,max_retries) VALUES('scan',?,'queued','{"mode":"full"}',2)`, id)
	if err != nil {
		return 0, err
	}
	scanID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO job_events(job_id,state,message) VALUES(?,'queued','Job queued')`, scanID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,target_path,detail) VALUES('source_relocation',?,?)`, p.New, fmt.Sprintf("Source %d moved from %s; scan #%d", id, p.Old, scanID)); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	s.logger.Info("source relocated", "source_id", id, "preview_job_id", planID, "scan_job_id", scanID)
	return scanID, nil
}
