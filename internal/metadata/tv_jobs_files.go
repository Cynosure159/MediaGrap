package metadata

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

const tvNFOLimit = 1 << 20

type tvFingerprint struct {
	Exists   bool
	Identity string
	Size     int64
	Modified int64
	Mode     uint32
	Hash     string
}

// Unsupported inode/device identity fails closed; stat-only fallback could let
// a replacement root or media file inherit a frozen write authorization.
func tvIdentity(info os.FileInfo) (string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", ErrTVJobConflict
	}
	return strconv.FormatUint(uint64(st.Dev), 10) + ":" + strconv.FormatUint(uint64(st.Ino), 10), nil
}
func tvDirectory(root *os.Root, path string) (string, error) {
	if path != "." && (!filepath.IsLocal(path) || filepath.Clean(path) != path) {
		return "", ErrTVJobConflict
	}
	prefix := "."
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0500 != 0500 {
			return "", ErrTVJobConflict
		}
	}
	info, err := root.Lstat(path)
	if err != nil {
		return "", ErrTVJobConflict
	}
	return tvIdentity(info)
}
func tvInspect(root *os.Root, path string, sidecar bool) (tvFingerprint, error) {
	var fp tvFingerprint
	if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path {
		return fp, ErrTVJobConflict
	}
	if _, err := tvDirectory(root, filepath.Dir(path)); err != nil {
		return fp, err
	}
	info, err := root.Lstat(path)
	if sidecar && errors.Is(err, os.ErrNotExist) {
		return fp, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0400 == 0 {
		return fp, ErrTVJobConflict
	}
	id, err := tvIdentity(info)
	if err != nil {
		return fp, err
	}
	fp = tvFingerprint{Exists: true, Identity: id, Size: info.Size(), Modified: info.ModTime().UnixNano(), Mode: uint32(info.Mode())}
	if !sidecar {
		return fp, nil
	}
	if info.Size() > tvNFOLimit {
		return fp, ErrTVJobConflict
	}
	f, err := root.Open(path)
	if err != nil {
		return fp, ErrTVJobConflict
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return fp, ErrTVJobConflict
	}
	data, err := io.ReadAll(io.LimitReader(f, tvNFOLimit+1))
	if err != nil || len(data) > tvNFOLimit {
		return fp, ErrTVJobConflict
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size() || after.ModTime() != info.ModTime() {
		return fp, ErrTVJobConflict
	}
	fp.Hash = tvHash(data)
	return fp, nil
}

func (s *TVJobService) openRoot(b tvJobSnapshot) (*os.Root, error) {
	root, err := s.runner.OpenTVJobRoot(b.RootPath)
	if err != nil {
		return nil, ErrTVJobConflict
	}
	info, err := root.Stat(".")
	if err != nil || !info.IsDir() || info.Mode().Perm()&0500 != 0500 {
		root.Close()
		return nil, ErrTVJobConflict
	}
	id, err := tvIdentity(info)
	if err != nil || (b.RootIdentity != "" && id != b.RootIdentity) {
		root.Close()
		return nil, ErrTVJobConflict
	}
	return root, nil
}
func (s *TVJobService) freeze(ctx context.Context, conn *sql.Conn, b *tvJobSnapshot) ([]tvTargetSnapshot, error) {
	rows, err := conn.QueryContext(ctx, `SELECT m.id,e.episode_start,m.relative_path,m.discovered_at FROM media_items m JOIN tv_episodes e ON e.media_item_id=m.id WHERE e.show_id=? AND e.season_number=? AND m.source_id=? AND m.missing=0 ORDER BY e.episode_start,m.relative_path LIMIT 1001`, b.ShowID, b.Season, b.SourceID)
	if err != nil {
		return nil, err
	}
	targets := []tvTargetSnapshot{}
	for rows.Next() {
		var t tvTargetSnapshot
		t.Kind = "episode"
		if err = rows.Scan(&t.MediaID, &t.Episode, &t.MediaPath, &t.MediaCreated); err != nil {
			rows.Close()
			return nil, err
		}
		t.TargetPath = strings.TrimSuffix(t.MediaPath, filepath.Ext(t.MediaPath)) + ".nfo"
		targets = append(targets, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(targets) > TVSeasonTargetLimit {
		return nil, ErrTVJobLimit
	}
	if len(targets) == 0 {
		return nil, ErrTVJobConflict
	}
	first := targets[0]
	first.Kind = "season"
	first.TargetPath = filepath.Join(filepath.Dir(first.MediaPath), "season.nfo")
	targets = append([]tvTargetSnapshot{first}, targets...)
	root, err := s.openRoot(*b)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return nil, ErrTVJobConflict
	}
	b.RootIdentity, err = tvIdentity(info)
	if err != nil {
		return nil, err
	}
	b.ShowIdentity, err = tvDirectory(root, b.ShowPath)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range targets {
		t := &targets[i]
		if seen[t.TargetPath] {
			return nil, ErrTVJobConflict
		}
		seen[t.TargetPath] = true
		rel, e := filepath.Rel(b.ShowPath, t.MediaPath)
		if e != nil || !filepath.IsLocal(rel) {
			return nil, ErrTVJobConflict
		}
		t.MediaBefore, err = tvInspect(root, t.MediaPath, false)
		if err != nil {
			return nil, err
		}
		t.Before, err = tvInspect(root, t.TargetPath, true)
		if err != nil {
			return nil, err
		}
		t.Directories = map[string]string{}
		for path := filepath.Dir(t.TargetPath); ; path = filepath.Dir(path) {
			id, e := tvDirectory(root, path)
			if e != nil {
				return nil, e
			}
			t.Directories[path] = id
			if path == "." {
				break
			}
		}
		if err = tvWritable(root, t.TargetPath, t.Before); err != nil {
			return nil, err
		}
	}
	return targets, nil
}
func tvWritable(root *os.Root, path string, before tvFingerprint) error {
	dir, err := root.Stat(filepath.Dir(path))
	if err != nil || dir.Mode().Perm()&0200 == 0 {
		return ErrTVJobConflict
	}
	if before.Exists && os.FileMode(before.Mode).Perm()&0200 == 0 {
		return ErrTVJobConflict
	}
	return nil
}
func (s *TVJobService) validateTarget(ctx context.Context, b tvJobSnapshot, t tvTargetSnapshot, root *os.Root) error {
	if err := s.checkDatabase(ctx, s.db, b, &t); err != nil {
		return err
	}
	current, err := s.openRoot(b)
	if err != nil {
		return err
	}
	current.Close()
	id, err := tvDirectory(root, b.ShowPath)
	if err != nil || id != b.ShowIdentity {
		return ErrTVJobConflict
	}
	for path, want := range t.Directories {
		id, err := tvDirectory(root, path)
		if err != nil || id != want {
			return ErrTVJobConflict
		}
	}
	fp, err := tvInspect(root, t.MediaPath, false)
	if err != nil || fp != t.MediaBefore {
		return ErrTVJobConflict
	}
	fp, err = tvInspect(root, t.TargetPath, true)
	if err != nil || fp != t.Before {
		return ErrTVJobConflict
	}
	return tvWritable(root, t.TargetPath, t.Before)
}
func (s *TVJobService) targetStatus(jobID int64, targetID int, status, code string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := s.db.ExecContext(ctx, `UPDATE tv_season_job_targets SET status=?,error_code=? WHERE job_id=? AND target_id=? AND status IN ('pending','running')`, status, code, jobID, targetID)
	if err != nil {
		return errors.New("TV target outcome persistence failed")
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("TV target outcome changed")
	}
	s.logger.Info("TV target outcome", "job_id", jobID, "target_id", targetID, "status", status, "code", code)
	return nil
}

func (s *TVJobService) executeTarget(ctx context.Context, job jobs.Job, b tvJobSnapshot, t tvStoredTarget, episodes map[int]TVEpisodeDetails) error {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err = s.canRun(ctx, job.ID); err != nil {
		return err
	}
	intentSaved := false
	fail := func(code string) error {
		// Cancellation during preflight leaves untouched targets pending.
		if !intentSaved {
			if err := s.canRun(ctx, job.ID); err != nil {
				return err
			}
		}
		return s.targetStatus(job.ID, t.ID, "failed", code)
	}
	root, err := s.openRoot(b)
	if err != nil {
		return fail("root_changed")
	}
	defer root.Close()
	if err = s.validateTarget(ctx, b, t.snapshot, root); err != nil {
		if errors.Is(err, ErrSharedSeasonNFO) {
			return fail("shared_season_nfo")
		}
		return fail("target_changed")
	}
	ep, found := episodes[t.EpisodeNumber]
	if t.Kind == "episode" && !found {
		return fail("episode_unavailable")
	}
	if t.Kind == "episode" && tvFieldLocked(b.LockedFields, "episodes") {
		var current TVEpisodeDetails
		var runtime sql.NullInt64
		err = s.db.QueryRowContext(ctx, `SELECT season_number,episode_number,title,overview,air_date,runtime_minutes,still_url FROM tv_episode_metadata WHERE show_id=? AND season_number=? AND episode_number=?`, b.ShowID, b.Season, t.EpisodeNumber).Scan(&current.SeasonNumber, &current.EpisodeNumber, &current.Title, &current.Overview, &current.AirDate, &runtime, &current.StillURL)
		if errors.Is(err, sql.ErrNoRows) {
			return fail("episode_locked_unavailable")
		}
		if err != nil {
			return fail("episode_locked_unavailable")
		}
		if runtime.Valid {
			value := int(runtime.Int64)
			current.RuntimeMinutes = &value
		}
		ep, found = current, true
	}
	record := TVRecord{Episodes: []TVEpisodeDetails{ep}}
	if t.Kind == "season" {
		season := TVSeasonDetails{SeasonNumber: b.Season}
		if err := s.db.QueryRowContext(ctx, `SELECT title,overview FROM tv_seasons WHERE show_id=? AND season_number=?`, b.ShowID, b.Season).Scan(&season.Title, &season.Overview); err != nil {
			return fail("season_unavailable")
		}
		if season.Title != "" {
			record.Seasons = []TVSeasonDetails{season}
		}
	}
	content, err := tvNFOContent(record, TVNFOInput{Kind: t.Kind, SeasonNumber: b.Season, EpisodeNumber: t.EpisodeNumber})
	if err != nil || len(content) > tvNFOLimit {
		return fail("nfo_invalid")
	}
	if err = s.persistIntent(ctx, job, b, t, ep, content); err != nil {
		if s.canRun(ctx, job.ID) != nil {
			return context.Canceled
		}
		if errors.Is(err, ErrSharedSeasonNFO) {
			return fail("shared_season_nfo")
		}
		// A failed commit is not evidence that the metadata transaction rolled back.
		return s.targetStatus(job.ID, t.ID, "needs_review", "intent_commit_failed")
	}
	intentSaved = true
	s.logger.Info("TV target plan persisted", "job_id", job.ID, "target_id", t.ID, "kind", t.Kind)
	parent, err := root.OpenRoot(filepath.Dir(t.TargetPath))
	if err != nil {
		return fail("nfo_parent_unavailable")
	}
	defer parent.Close()
	temporary := ".mediagrap-" + uuid.NewString() + ".tmp"
	f, err := parent.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fail("nfo_stage_failed")
	}
	defer parent.Remove(temporary)
	if err = files.StageFile(f, content, filepath.Base(t.TargetPath), parent.Lstat); err != nil {
		return fail("nfo_stage_failed")
	}
	if err = s.validateTarget(ctx, b, t.snapshot, root); err != nil {
		if errors.Is(err, ErrSharedSeasonNFO) {
			return fail("shared_season_nfo")
		}
		return fail("target_changed_after_save")
	}
	info, err := parent.Stat(".")
	if err != nil {
		return fail("nfo_parent_unavailable")
	}
	id, err := tvIdentity(info)
	if err != nil || id != t.snapshot.Directories[filepath.Dir(t.TargetPath)] {
		return fail("target_changed_after_save")
	}
	if err = s.canRun(ctx, job.ID); err != nil {
		if e := fail("cancelled_before_publication"); e != nil {
			return e
		}
		return err
	}
	// Intent and exact output digest are already durable. From this point even a
	// syscall error is ambiguous (notably remote filesystems): never blindly retry.
	if t.snapshot.Before.Exists {
		err = parent.Rename(temporary, filepath.Base(t.TargetPath))
	} else {
		err = parent.Link(temporary, filepath.Base(t.TargetPath))
	}
	if err != nil {
		return s.targetStatus(job.ID, t.ID, "needs_review", "publication_uncertain")
	}
	dir, err := parent.Open(".")
	if err == nil {
		err = dir.Sync()
		dir.Close()
	}
	if err != nil && !errors.Is(err, syscall.EINVAL) {
		return s.targetStatus(job.ID, t.ID, "needs_review", "publication_sync_uncertain")
	}
	// Verify both the pinned parent and the current rooted pathname. An external
	// directory replacement cannot turn a detached write into claimed success.
	fp, err := tvInspect(root, t.TargetPath, true)
	if err != nil || fp.Hash != tvHash(content) {
		return s.targetStatus(job.ID, t.ID, "needs_review", "publication_verification_failed")
	}
	current, err := s.openRoot(b)
	if err != nil {
		return s.targetStatus(job.ID, t.ID, "needs_review", "root_changed_after_publication")
	}
	current.Close()
	if err = s.commitTarget(job, b.ShowID, t, content); err != nil {
		return errors.New("TV publication result requires review")
	}
	s.logger.Info("TV NFO publication completed", "job_id", job.ID, "target_id", t.ID)
	return nil
}
func (s *TVJobService) persistIntent(ctx context.Context, job jobs.Job, b tvJobSnapshot, t tvStoredTarget, ep TVEpisodeDetails, content []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE tv_season_job_targets SET status='running',content=?,content_hash=?,error_code='' WHERE job_id=? AND target_id=? AND status='pending' AND attempt=? AND EXISTS(SELECT 1 FROM jobs WHERE id=? AND state='running')`, string(content), tvHash(content), job.ID, t.ID, job.RetryCount, job.ID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrTVJobConflict
	}
	if err = s.checkDatabase(ctx, tx, b, &t.snapshot); err != nil {
		return err
	}
	if t.Kind == "episode" && !tvFieldLocked(b.LockedFields, "episodes") {
		_, err = tx.ExecContext(ctx, `INSERT INTO tv_episode_metadata(show_id,season_number,episode_number,title,overview,air_date,runtime_minutes,still_url) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(show_id,season_number,episode_number) DO UPDATE SET title=excluded.title,overview=excluded.overview,air_date=excluded.air_date,runtime_minutes=excluded.runtime_minutes,still_url=excluded.still_url`, b.ShowID, b.Season, t.EpisodeNumber, ep.Title, ep.Overview, ep.AirDate, ep.RuntimeMinutes, ep.StillURL)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE tv_season_job_targets SET metadata_saved=1 WHERE job_id=? AND target_id=?`, job.ID, t.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,detail) VALUES('tv.season_job.plan',?,?,?,?)`, b.ShowID, t.MediaItemID, t.TargetPath, "job="+strconv.FormatInt(job.ID, 10)+" target="+strconv.Itoa(t.ID)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *TVJobService) commitTarget(job jobs.Job, showID int64, t tvStoredTarget, content []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE tv_season_job_targets SET status='succeeded',nfo_written=1,error_code='' WHERE job_id=? AND target_id=? AND status='running' AND content_hash=?`, job.ID, t.ID, tvHash(content))
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrTVJobConflict
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,detail,outcome,recoverability) VALUES('tv.season_job.apply',?,?,?,?,'applied','atomic_replace_only')`, showID, t.MediaItemID, t.TargetPath, "job="+strconv.FormatInt(job.ID, 10)+" target="+strconv.Itoa(t.ID)+" verified atomic NFO publication"); err != nil {
		return err
	}
	return tx.Commit()
}
