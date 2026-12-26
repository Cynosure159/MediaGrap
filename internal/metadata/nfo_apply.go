package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/mediagrap/mediagrap/internal/files"
)

var ErrNFOWrite = errors.New("NFO write failed")
var ErrNFOReview = errors.New("check the file and audit log before continuing")

func (s *Service) Plan(ctx context.Context, id string) (WritePlan, error) {
	return s.repo.GetWritePlan(ctx, id)
}

func (s *Service) Apply(ctx context.Context, id string, allowed func(string) bool) (WritePlan, error) {
	return s.ApplyBrowserPlan(ctx, id, allowed, nil)
}

func (s *Service) ApplyBrowserPlan(ctx context.Context, id string, allowed func(string) bool, resolveTV func(context.Context, TVEdit) (TVNFOInput, error)) (result WritePlan, err error) {
	return s.applyBrowserPlan(ctx, id, allowed, resolveTV, true)
}

func (s *Service) applyBrowserPlan(ctx context.Context, id string, allowed func(string) bool, resolveTV func(context.Context, TVEdit) (TVNFOInput, error), notify bool) (result WritePlan, err error) {
	release, err := files.LockMutation(ctx)
	if err != nil {
		return WritePlan{}, err
	}
	defer release()
	p, err := s.Plan(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return WritePlan{}, ErrNFOStale
	}
	if err != nil {
		return WritePlan{}, err
	}
	defer func() {
		s.logger.Info("NFO apply result", "plan_id", id, "media_item_id", p.MediaItemID, "state", result.State, "metadata_saved", result.MetadataSaved, "nfo_written", result.NFOWritten, "audit_failed", errors.Is(err, ErrNFOAudit))
	}()
	if p.State == "needs_review" {
		return p, ErrNFOReview
	}
	if p.State != "previewed" && !p.Retryable {
		return p, ErrNFOStale
	}
	p.Retryable = false
	dir, err := s.openWriteDir(p, allowed)
	if err != nil {
		return s.rejectPlan(ctx, p, err)
	}
	defer dir.Close()
	input, err := s.validateNFO(ctx, p, dir, resolveTV)
	if err != nil {
		return s.rejectPlan(ctx, p, err)
	}
	var tv TVRecord
	if !p.MetadataSaved && p.TVEdit != nil {
		tv, err = s.tvEditRecord(ctx, *p.TVEdit, input, true)
		if err != nil {
			return p, err
		}
	}
	err = s.repo.BeginWrite(ctx, p, tv)
	if errors.Is(err, ErrNFOStale) {
		return s.rejectPlan(ctx, p, err)
	}
	if err != nil {
		// A candidate can already be saved when the publication intent rolls back.
		// Offer a file-only retry only if the original state is still durable.
		if p.MetadataSaved {
			if saved, readErr := s.Plan(ctx, id); readErr == nil && saved.State == p.State {
				p.Retryable = saved.Retryable
			}
		}
		return p, err
	}
	p.MetadataSaved = true
	p.State = "needs_review"
	// Finish recording the local result even if the browser disconnects.
	ctx = context.WithoutCancel(ctx)
	writeErr := writeNFO(dir, p.TargetPath, []byte(p.Content))
	state := "applied"
	if writeErr != nil {
		var renameErr *os.LinkError
		if errors.As(writeErr, &renameErr) && !originalMatches(dir, p) {
			return p, fmt.Errorf("%w: %w", ErrNFOReview, writeErr)
		}
		state = "failed"
	} else {
		p.NFOWritten = true
	}
	if err := s.repo.FinishWrite(ctx, p, state); err != nil {
		if writeErr == nil && notify {
			s.refreshWritePlan(ctx, p)
		}
		return p, fmt.Errorf("%w: %w", ErrNFOReview, err)
	}
	p.State = state
	if writeErr != nil {
		p.Retryable = true
		return p, fmt.Errorf("%w: %w", ErrNFOWrite, writeErr)
	}
	if indexErr := s.refreshSidecarIndex(ctx, p.MediaItemID, p.TargetPath, "nfo"); indexErr != nil {
		s.setWritePlanIndexState(ctx, &p, "pending", indexErr.Error())
		s.logger.Warn("NFO index refresh pending", "plan_id", p.ID, "media_item_id", p.MediaItemID, "error", indexErr)
	} else {
		s.setWritePlanIndexState(ctx, &p, "updated", "")
	}
	if notify {
		s.refreshWritePlan(ctx, p)
	}
	return p, nil
}

func (s *Service) refreshWritePlan(ctx context.Context, plan WritePlan) {
	if plan.TVEdit != nil {
		s.refreshTVShow(ctx, plan.TVEdit.ShowID)
		return
	}
	s.refreshMediaItem(ctx, plan.MediaItemID)
}

func (s *Service) rejectPlan(ctx context.Context, p WritePlan, cause error) (WritePlan, error) {
	p.State, p.Conflict = "conflicted", true
	if err := s.repo.FinishWrite(ctx, p, p.State); err != nil {
		return p, err
	}
	if errors.Is(cause, ErrNFOStale) {
		return p, cause
	}
	return p, fmt.Errorf("%w: %w", ErrNFOStale, cause)
}

func (s *Service) openWriteDir(p WritePlan, allowed func(string) bool) (*os.Root, error) {
	if err := files.CheckAllowed(p.TargetPath, allowed); err != nil {
		return nil, err
	}
	return s.openNFOParent(p.TargetPath)
}

func originalMatches(dir *os.Root, p WritePlan) bool {
	data, exists, err := readNFO(dir, p.TargetPath)
	return err == nil && exists == p.WillReplace && string(data) == p.Original
}

func (s *Service) validateNFO(ctx context.Context, p WritePlan, dir *os.Root, resolveTV func(context.Context, TVEdit) (TVNFOInput, error)) (TVNFOInput, error) {
	var input TVNFOInput
	if p.baseline == "" || p.video.path == "" || p.video.stat == "" {
		return input, errors.New("missing preview baseline")
	}
	video, err := s.indexedVideo(ctx, p.MediaItemID, p.TVEdit, p.TargetPath)
	if err != nil {
		return input, err
	}
	if video != p.video {
		return input, errors.New("media file changed")
	}
	if p.TVEdit == nil {
		target, err := s.movieWriteTarget(ctx, dir, p.MediaItemID, video.path)
		if err != nil || target != p.TargetPath {
			return input, errors.New("movie NFO target changed")
		}
	} else if resolveTV != nil {
		input, err = resolveTV(ctx, *p.TVEdit)
		if err != nil {
			return input, err
		}
		if input.MediaItemID != p.MediaItemID || input.TargetPath != p.TargetPath || input.EpisodeNumber != p.TVEdit.EpisodeNumber {
			return input, errors.New("TV selection changed")
		}
	} else if !p.MetadataSaved {
		return input, errors.New("TV edit confirmation required")
	}
	if !originalMatches(dir, p) {
		return input, errors.New("NFO changed or is no longer available")
	}
	return input, nil
}
