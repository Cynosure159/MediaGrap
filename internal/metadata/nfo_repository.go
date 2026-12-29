package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Compare only the saved fields for this scope and the owning provider match.
// SQLite timestamps alone cannot distinguish two saves in the same second.
func tvBaseline(record TVRecord, edit TVEdit) (string, error) {
	switch edit.Kind {
	case "show":
		record.Seasons, record.Episodes = nil, nil
		if record.Title == "" {
			record.UpdatedAt = ""
		}
		return snapshotJSON(record)
	case "season":
		for _, season := range record.Seasons {
			if season.SeasonNumber == edit.SeasonNumber {
				return snapshotJSON([]any{record.Provider, record.ProviderID, season})
			}
		}
	case "episode":
		for _, ep := range record.Episodes {
			if ep.SeasonNumber == edit.SeasonNumber && ep.EpisodeNumber == edit.EpisodeNumber {
				return snapshotJSON([]any{record.Provider, record.ProviderID, ep})
			}
		}
	}
	return snapshotJSON([]any{record.Provider, record.ProviderID, nil})
}

func snapshotJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}

func savedBaseline(ctx context.Context, db tvQuerier, p WritePlan) (string, error) {
	if p.TVEdit != nil {
		record, err := getTVRecord(ctx, db, p.TVEdit.ShowID, p.TVEdit)
		if err != nil {
			return "", err
		}
		return tvBaseline(record, *p.TVEdit)
	}
	record, err := getRecord(ctx, db, p.MediaItemID)
	if err != nil {
		return "", err
	}
	return snapshotJSON(record)
}

func (r *sqliteRepository) GetWritePlan(ctx context.Context, id string) (WritePlan, error) {
	var plan WritePlan
	var tv, movie, original sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT id,media_item_id,target_path,content,state,created_at,tv_edit_json,movie_edit_json,
        COALESCE(media_path,''),COALESCE(media_stat,''),original,COALESCE(metadata_base,''),metadata_saved,
        COALESCE(source_root,''),COALESCE(index_state,'pending'),COALESCE(index_error,'')
        FROM write_plans WHERE id=?`, id).
		Scan(&plan.ID, &plan.MediaItemID, &plan.TargetPath, &plan.Content, &plan.State, &plan.CreatedAt, &tv, &movie,
			&plan.video.path, &plan.video.stat, &original, &plan.baseline, &plan.MetadataSaved, &plan.video.root, &plan.IndexState, &plan.IndexError)
	if err != nil {
		return WritePlan{}, err
	}
	if tv.Valid {
		if err := json.Unmarshal([]byte(tv.String), &plan.TVEdit); err != nil {
			return WritePlan{}, err
		}
	}
	if movie.Valid {
		if err := json.Unmarshal([]byte(movie.String), &plan.movieEdit); err != nil {
			return WritePlan{}, err
		}
	}
	plan.Original, plan.WillReplace = original.String, original.Valid
	plan.Conflict = plan.State == "conflicted"
	plan.NFOWritten = plan.State == "applied"
	plan.Retryable = plan.MetadataSaved && (plan.State == "failed" || plan.State == "previewed")
	return plan, nil
}

func auditWrite(ctx context.Context, tx *sql.Tx, plan WritePlan, action, outcome string) error {
	var showID *int64
	if plan.TVEdit != nil {
		showID = &plan.TVEdit.ShowID
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,outcome,detail) VALUES(?,?,?,?,?,?)`,
		action, showID, plan.MediaItemID, plan.TargetPath, outcome, "NFO plan "+plan.ID+" · "+outcome)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNFOAudit, err)
	}
	return nil
}

func (r *sqliteRepository) SaveWritePlans(ctx context.Context, plans []WritePlan) error {
	return r.saveWritePlans(ctx, plans, nil)
}

// The selection, its retryable file plans and their preview audits commit together.
// The provider request, file reads and XML serialization have already finished.
func (r *sqliteRepository) saveWritePlans(ctx context.Context, plans []WritePlan, saveSelection func(*sql.Tx) error) error {
	type draft struct{ tv, movie, original *string }
	drafts := make([]draft, len(plans))
	for i, p := range plans {
		if p.WillReplace {
			drafts[i].original = &p.Original
		}
		if p.TVEdit != nil {
			data, err := snapshotJSON(p.TVEdit)
			if err != nil {
				return err
			}
			drafts[i].tv = &data
		}
		if p.movieEdit != nil {
			data, err := snapshotJSON(p.movieEdit)
			if err != nil {
				return err
			}
			drafts[i].movie = &data
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if saveSelection != nil {
		if err := saveSelection(tx); err != nil {
			return err
		}
	}
	for i, p := range plans {
		d := drafts[i]
		_, err := tx.ExecContext(ctx, `INSERT INTO write_plans(id,media_item_id,target_path,content,state,tv_edit_json,movie_edit_json,media_path,media_stat,original,metadata_base,metadata_saved,source_root)
            VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, p.ID, p.MediaItemID, p.TargetPath, p.Content, p.State, d.tv, d.movie, p.video.path, p.video.stat, d.original, p.baseline, p.MetadataSaved, p.video.root)
		if err != nil {
			return err
		}
		action := "nfo.preview"
		if p.TVEdit != nil {
			action = "tv.nfo.preview"
		}
		if err := auditWrite(ctx, tx, p, action, p.State); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *sqliteRepository) SaveMovieSelection(ctx context.Context, record Record, plans []WritePlan) (Record, error) {
	var saved Record
	err := r.saveWritePlans(ctx, plans, func(tx *sql.Tx) error {
		p := &plans[0]
		// The NFO was rendered with the latest locks after the provider returned.
		current, err := savedBaseline(ctx, tx, *p)
		if err != nil {
			return err
		}
		if current != p.baseline {
			return ErrNFOStale
		}
		if _, err := saveRecord(ctx, tx, record, movieSaveProvider); err != nil {
			return err
		}
		saved, err = getRecord(ctx, tx, record.MediaItemID)
		if err != nil {
			return err
		}
		p.baseline, err = snapshotJSON(saved)
		return err
	})
	if err != nil {
		return Record{}, err
	}
	return saved, nil
}

// The catalog can change while the provider is fetching a season. Count the
// current files in the same transaction that replaces their saved metadata.
func checkTVScope(ctx context.Context, tx *sql.Tx, showID int64, season *int, plans []WritePlan) error {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT count(*) + count(DISTINCT e.season_number) + (? IS NULL)
        FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
        WHERE m.missing=0 AND e.show_id=? AND (? IS NULL OR e.season_number=?)`, season, showID, season, season).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(plans) {
		return ErrNFOScopeChanged
	}
	return nil
}

func (r *sqliteRepository) SaveTVSelection(ctx context.Context, record TVRecord, season, episode *int, plans []WritePlan) (TVRecord, error) {
	var saved TVRecord
	err := r.saveWritePlans(ctx, plans, func(tx *sql.Tx) error {
		if episode == nil {
			if err := checkTVScope(ctx, tx, record.ShowID, season, plans); err != nil {
				return err
			}
		}
		var err error
		if season == nil {
			err = saveTVRecord(ctx, tx, record)
		} else {
			err = replaceTVEpisodes(ctx, tx, record, *season, episode, record.Episodes)
		}
		if err != nil {
			return err
		}
		saved, err = getTVRecord(ctx, tx, record.ShowID, nil)
		if err != nil {
			return err
		}
		for i := range plans {
			p := &plans[i]
			switch p.TVEdit.Kind {
			case "show":
				// The show's baseline includes the timestamp assigned by SQLite.
				p.baseline, err = tvBaseline(saved, *p.TVEdit)
				if err != nil {
					return err
				}
			case "season":
				// Season text is user-owned and is never replaced by the provider.
				current, err := tvBaseline(saved, *p.TVEdit)
				if err != nil {
					return err
				}
				if current != p.baseline {
					return ErrNFOStale
				}
			}
		}
		return nil
	})
	if err != nil {
		return TVRecord{}, err
	}
	return saved, nil
}

// Claim and save together. If publication or its final audit is interrupted,
// the durable intent prevents another request from replaying the write.
func (r *sqliteRepository) BeginWrite(ctx context.Context, p WritePlan, tv TVRecord) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE write_plans SET state='needs_review',metadata_saved=1 WHERE id=? AND state=?`, p.ID, p.State)
	if err != nil {
		return err
	}
	if count, err := res.RowsAffected(); err != nil || count != 1 {
		return ErrNFOStale
	}
	current, err := savedBaseline(ctx, tx, p)
	if err != nil {
		return err
	}
	if current != p.baseline {
		return ErrNFOStale
	}
	if !p.MetadataSaved {
		switch {
		case p.movieEdit != nil:
			_, err = saveRecord(ctx, tx, *p.movieEdit, movieSaveManual)
		case p.TVEdit != nil:
			err = saveTVEdit(ctx, tx, *p.TVEdit, tv)
		default:
			return ErrNFOStale
		}
		if err != nil {
			return err
		}
		saved, err := savedBaseline(ctx, tx, p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE write_plans SET metadata_base=? WHERE id=?`, saved, p.ID); err != nil {
			return err
		}
	}
	if err := auditWrite(ctx, tx, p, "nfo.publish", "started"); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *sqliteRepository) FinishWrite(ctx context.Context, p WritePlan, state string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE write_plans SET state=?,applied_at=CASE WHEN ?='applied' THEN datetime('now') END WHERE id=?`, state, state, p.ID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("NFO plan unavailable")
	}
	if err := auditWrite(ctx, tx, p, "nfo.apply", state); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *sqliteRepository) SetWritePlanIndexState(ctx context.Context, id, state, detail string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE write_plans SET index_state=?,index_error=? WHERE id=?`, state, detail, id)
	return err
}
