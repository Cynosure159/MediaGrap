package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

type RenamePlan struct {
	ID           string           `json:"id"`
	MediaItemID  *int64           `json:"mediaItemId,omitempty"`
	TVShowID     *int64           `json:"tvShowId,omitempty"`
	SeasonNumber *int             `json:"seasonNumber,omitempty"`
	EpisodeID    *int64           `json:"episodeId,omitempty"`
	Pattern      string           `json:"pattern"`
	State        string           `json:"state"`
	Items        []RenamePlanItem `json:"items"`
	Warnings     []string         `json:"warnings"`
	HasConflicts bool             `json:"hasConflicts"`
	CreatedAt    string           `json:"createdAt"`
	AppliedAt    string           `json:"appliedAt,omitempty"`
	IndexState   string           `json:"indexState,omitempty"`
	IndexError   string           `json:"indexError,omitempty"`
	baseline     renameBaseline
}

type RenamePlanItem struct {
	MediaItemID int64  `json:"mediaItemId,omitempty"`
	Kind        string `json:"kind"`
	CurrentPath string `json:"currentPath"`
	PlannedPath string `json:"plannedPath"`
	Operation   string `json:"operation"` // keep, rename, rename_dir, move_with_dir, conflict
	Conflict    bool   `json:"conflict"`
	Reason      string `json:"reason,omitempty"`
	Status      string `json:"status"`
}

var ErrRenameGroupChanged = errors.New("rename file group changed; preview again")

type renameBaseline struct {
	SourceID             int64
	Root, RootIdentity   string
	ShowID               int64
	ShowPath, TargetShow string
	Files                map[string]renameStat
}

func (p *RenamePlan) conflict(item *RenamePlanItem, reason string) {
	p.HasConflicts = true
	if !slices.Contains(p.Warnings, reason) {
		p.Warnings = append(p.Warnings, reason)
	}
	if item != nil && !item.Conflict {
		item.Operation, item.Conflict, item.Reason = "conflict", true, reason
	}
}

func (s *Service) PreviewRenamePlan(ctx context.Context, mediaID int64, pattern string) (RenamePlan, error) {
	return s.previewRename(ctx, RenamePlan{MediaItemID: &mediaID, Pattern: pattern})
}

func (s *Service) PreviewTVRenamePlan(ctx context.Context, showID int64, seasonNumber *int, episodeID *int64, pattern string) (RenamePlan, error) {
	return s.previewRename(ctx, RenamePlan{TVShowID: &showID, SeasonNumber: seasonNumber, EpisodeID: episodeID, Pattern: pattern})
}

// Automation approves individual file operations and owns its own persistence
// and recovery. It must never acquire a browser directory move or its contents.
func (s *Service) AutomationRenameFiles(ctx context.Context, mediaID int64, pattern string) (RenamePlan, error) {
	return s.buildRename(ctx, RenamePlan{MediaItemID: &mediaID, Pattern: pattern}, false)
}

// ValidateRenameGroup rechecks the shared audit attribution for an automation
// plan while its mutation lock is held. A newly added video can claim a dotted
// subtitle from the selected video even when every frozen file stat is intact.
func (s *Service) ValidateRenameGroup(ctx context.Context, mediaID int64, expected []string) error {
	location, err := s.LocateMedia(ctx, mediaID)
	if err != nil {
		return ErrRenameGroupChanged
	}
	entries, err := os.ReadDir(filepath.Dir(location.AbsolutePath))
	if err != nil {
		return ErrRenameGroupChanged
	}
	group := auditSidecars(entries)[fileStem(location.Item.RelativePath)]
	actual := make(map[string]struct{}, len(group)+1)
	actual[location.Item.RelativePath] = struct{}{}
	for _, sidecar := range group {
		relative, relErr := filepath.Rel(s.sourceRoot(ctx, location.Item.SourceID), filepath.Join(filepath.Dir(location.AbsolutePath), sidecar.name))
		if relErr != nil {
			return ErrRenameGroupChanged
		}
		actual[relative] = struct{}{}
	}
	wanted := make(map[string]struct{}, len(expected))
	for _, path := range expected {
		wanted[filepath.Clean(path)] = struct{}{}
	}
	if len(actual) != len(wanted) {
		return ErrRenameGroupChanged
	}
	for path := range actual {
		if _, ok := wanted[path]; !ok {
			return ErrRenameGroupChanged
		}
	}
	return nil
}

func (s *Service) previewRename(ctx context.Context, selection RenamePlan) (RenamePlan, error) {
	p, err := s.buildRename(ctx, selection, true)
	if err != nil {
		s.logger.Warn("rename preview rejected", "media_item_id", selection.MediaItemID, "show_id", selection.TVShowID, "error", err)
		return RenamePlan{}, err
	}
	p.ID, p.State = uuid.NewString(), "previewed"
	items, _ := json.Marshal(p.Items)
	warnings, _ := json.Marshal(p.Warnings)
	baseline, _ := json.Marshal(p.baseline)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RenamePlan{}, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `INSERT INTO rename_plans
		(id,media_item_id,tv_show_id,season_number,episode_id,pattern,state,items_json,warnings_json,has_conflicts,baseline_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?) RETURNING created_at`,
		p.ID, p.MediaItemID, p.TVShowID, p.SeasonNumber, p.EpisodeID, p.Pattern, p.State, string(items), string(warnings), p.HasConflicts, string(baseline)).Scan(&p.CreatedAt); err != nil {
		return RenamePlan{}, err
	}
	if err = p.audit(ctx, tx, "rename_preview", p.State, 0); err != nil {
		return RenamePlan{}, err
	}
	if err = tx.Commit(); err != nil {
		return RenamePlan{}, err
	}
	s.logger.Info("rename plan previewed", "plan_id", p.ID, "source_id", p.baseline.SourceID, "item_count", len(p.Items), "conflicts", p.HasConflicts)
	return p, nil
}

func (p *RenamePlan) audit(ctx context.Context, tx *sql.Tx, action, outcome string, jobID int64) error {
	detail := fmt.Sprintf("Plan %s, %d entries", p.ID, len(p.Items))
	if jobID != 0 {
		detail += fmt.Sprintf(", job %d", jobID)
	}
	if len(p.Warnings) > 0 {
		detail += ": " + strings.Join(p.Warnings, ", ")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,media_item_id,show_id,detail,outcome,recoverability)
		VALUES(?,?,?,?,?,'none')`, action, p.MediaItemID, p.TVShowID, detail, outcome)
	return err
}

func (s *Service) GetRenamePlan(ctx context.Context, planID string) (RenamePlan, error) {
	var p RenamePlan
	var items, warnings, baseline string
	err := s.db.QueryRowContext(ctx, `SELECT id,media_item_id,tv_show_id,season_number,episode_id,pattern,state,
		items_json,warnings_json,has_conflicts,created_at,COALESCE(applied_at,''),baseline_json,
		COALESCE(index_state,'pending'),COALESCE(index_error,'') FROM rename_plans WHERE id=?`, planID).
		Scan(&p.ID, &p.MediaItemID, &p.TVShowID, &p.SeasonNumber, &p.EpisodeID, &p.Pattern, &p.State, &items, &warnings, &p.HasConflicts, &p.CreatedAt, &p.AppliedAt, &baseline, &p.IndexState, &p.IndexError)
	if err != nil {
		return RenamePlan{}, err
	}
	if json.Unmarshal([]byte(items), &p.Items) != nil || json.Unmarshal([]byte(warnings), &p.Warnings) != nil || json.Unmarshal([]byte(baseline), &p.baseline) != nil {
		return RenamePlan{}, errors.New("invalid stored rename plan")
	}
	return p, nil
}

func (s *Service) registerRenameJobHandler() {
	s.jobs.RegisterHandlerWithProgress("rename_execute", func(ctx context.Context, job jobs.Job, progress jobs.ProgressFunc) error {
		var payload struct {
			PlanID string `json:"planId"`
		}
		if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
			return err
		}
		return s.applyRename(ctx, payload.PlanID, job.ID, progress)
	})
}
