package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mediagrap/mediagrap/internal/files"
)

// Automation plans retain numeric catalog IDs for history. Stop pending execution
// and automatic recovery before SQLite can reuse a removed media ID.
const invalidateAutomationPlans = `UPDATE automation_plans SET state=CASE
	WHEN state IN ('previewed','approved','queued') THEN 'conflicted' ELSE 'needs_review' END
	WHERE state IN ('previewed','approved','queued','running','partial','failed','cancelled') AND `

var ErrCatalogItemNotFound = errors.New("catalog item not found")

func (s *Service) DeleteMediaItem(ctx context.Context, id int64) error {
	return s.removeCatalog(ctx, func(tx *sql.Tx) error {
		var path string
		var showID sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT m.relative_path,e.show_id FROM media_items m
			LEFT JOIN tv_episodes e ON e.media_item_id=m.id WHERE m.id=?`, id).Scan(&path, &showID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, invalidateAutomationPlans+`media_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE id=?`, id); err != nil {
			return err
		}
		if showID.Valid {
			// A show rename preview may contain paths belonging to the removed episode.
			if _, err := tx.ExecContext(ctx, `UPDATE rename_plans SET state='conflicted' WHERE tv_show_id=? AND state='previewed'`, showID.Int64); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM tv_shows WHERE id=? AND NOT EXISTS (SELECT 1 FROM tv_episodes WHERE show_id=?)`, showID.Int64, showID.Int64); err != nil {
				return err
			}
		}
		return auditCatalogRemoval(ctx, tx, "media item", id, path)
	})
}

func (s *Service) DeleteTVShow(ctx context.Context, id int64) error {
	return s.removeCatalog(ctx, func(tx *sql.Tx) error {
		var path string
		if err := tx.QueryRowContext(ctx, `SELECT relative_path FROM tv_shows WHERE id=?`, id).Scan(&path); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, invalidateAutomationPlans+`media_id IN (SELECT media_item_id FROM tv_episodes WHERE show_id=?)`, id); err != nil {
			return err
		}
		// Delete the media first while episode membership is still available.
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE id IN (SELECT media_item_id FROM tv_episodes WHERE show_id=?)`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tv_shows WHERE id=?`, id); err != nil {
			return err
		}
		return auditCatalogRemoval(ctx, tx, "TV show", id, path)
	})
}

func (s *Service) removeCatalog(ctx context.Context, remove func(*sql.Tx) error) error {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return err
	}
	defer release()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := remove(tx); errors.Is(err, sql.ErrNoRows) {
		return ErrCatalogItemNotFound
	} else if err != nil {
		return err
	}
	return tx.Commit()
}

func auditCatalogRemoval(ctx context.Context, tx *sql.Tx, kind string, id int64, path string) error {
	detail := fmt.Sprintf("Removed %s %d from database catalog only. Files on disk untouched.", kind, id)
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,target_path,detail,outcome,recoverability) VALUES('catalog.remove',?,?,'success','none')`, path, detail)
	return err
}
