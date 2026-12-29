package metadata

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// A direct match has already committed its library changes. Report each file
// separately so a retry never repeats the provider selection or sibling writes.
type NFOResult struct {
	SeasonNumber *int   `json:"seasonNumber,omitempty"`
	PlanID       string `json:"planId,omitempty"`
	TargetPath   string `json:"targetPath"`
	State        string `json:"state"`
	NFOWritten   bool   `json:"nfoWritten"`
	Retryable    bool   `json:"retryable"`
	IndexState   string `json:"indexState,omitempty"`
	IndexError   string `json:"indexError,omitempty"`
}

type MovieSelection struct {
	Record
	Results []NFOResult `json:"results"`
}

type TVSelection struct {
	TVRecord
	Results []NFOResult `json:"results"`
}

func (p WritePlan) Result() NFOResult {
	relative, err := filepath.Rel(p.video.root, p.TargetPath)
	if err != nil || !filepath.IsLocal(relative) {
		relative = filepath.Base(p.TargetPath)
	}
	result := NFOResult{PlanID: p.ID, TargetPath: filepath.ToSlash(relative), State: p.State, NFOWritten: p.NFOWritten, Retryable: p.Retryable, IndexState: p.IndexState, IndexError: p.IndexError}
	if p.TVEdit != nil && p.TVEdit.Kind == "season" {
		result.SeasonNumber = &p.TVEdit.SeasonNumber
	}
	return result
}

type SelectionWriteError struct {
	Cause   error
	Results []NFOResult
}

func (e *SelectionWriteError) Error() string { return fmt.Sprintf("Metadata saved. %v", e.Cause) }
func (e *SelectionWriteError) Unwrap() error { return e.Cause }

// The provider request can take long enough for a video or sidecar to change.
// Reject the selection before replacing any library data in that case.
func (s *Service) recheckSelection(ctx context.Context, plans []WritePlan, allowed func(string) bool) error {
	for _, p := range plans {
		dir, err := s.openWriteDir(p, allowed)
		if err == nil {
			_, err = s.validateNFO(ctx, p, dir, nil)
			dir.Close()
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrNFOStale, err)
		}
	}
	return nil
}

func (s *Service) publishSelection(ctx context.Context, plans []WritePlan, allowed func(string) bool) ([]NFOResult, error) {
	results := make([]NFOResult, 0, len(plans))
	var failures error
	var mediaIDs, showIDs []int64
	for _, p := range plans {
		result, err := s.applyBrowserPlan(ctx, p.ID, allowed, nil, false)
		if err != nil {
			failures = errors.Join(failures, err)
			if result.ID == "" {
				result = p
			}
		}
		if result.NFOWritten {
			if result.TVEdit != nil {
				showIDs = appendUniqueRefreshID(showIDs, result.TVEdit.ShowID)
			} else {
				mediaIDs = appendUniqueRefreshID(mediaIDs, result.MediaItemID)
			}
		}
		results = append(results, result.Result())
	}
	refreshCtx := context.WithoutCancel(ctx)
	for _, id := range mediaIDs {
		s.refreshMediaItem(refreshCtx, id)
	}
	for _, id := range showIDs {
		s.refreshTVShow(refreshCtx, id)
	}
	if failures != nil {
		return results, &SelectionWriteError{Cause: failures, Results: results}
	}
	return results, nil
}

func appendUniqueRefreshID(values []int64, id int64) []int64 {
	if id < 1 {
		return values
	}
	for _, value := range values {
		if value == id {
			return values
		}
	}
	return append(values, id)
}

func (s *Service) saveTVSelection(ctx context.Context, record TVRecord, season, episode *int, inputs []TVNFOInput, plans []WritePlan, allowed func(string) bool) (TVSelection, error) {
	record.Title = strings.TrimSpace(record.Title)
	record.OriginalTitle = strings.TrimSpace(record.OriginalTitle)
	record.Overview = strings.TrimSpace(record.Overview)
	record.TVDBID = strings.TrimSpace(record.TVDBID)
	record.Status = strings.TrimSpace(record.Status)
	record.Network = strings.TrimSpace(record.Network)
	for i := range record.Episodes {
		ep := &record.Episodes[i]
		ep.Title = strings.TrimSpace(ep.Title)
		ep.Overview = strings.TrimSpace(ep.Overview)
		ep.AirDate = strings.TrimSpace(ep.AirDate)
	}
	for i, input := range inputs {
		content, err := tvNFOContent(record, input)
		if err != nil {
			return TVSelection{}, fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		if len(content) > tvNFOLimit {
			return TVSelection{}, fmt.Errorf("%w: TV NFO exceeds the 1 MiB safety limit", ErrTVNFOConflict)
		}
		plans[i].Content = string(content)
		plans[i].MetadataSaved = true
		plans[i].baseline, err = tvBaseline(record, *plans[i].TVEdit)
		if err != nil {
			return TVSelection{}, err
		}
	}
	if err := s.recheckSelection(ctx, plans, allowed); err != nil {
		return TVSelection{}, err
	}
	saved, err := s.repo.SaveTVSelection(ctx, record, season, episode, plans)
	s.logPlans(plans, err)
	if err != nil {
		return TVSelection{}, err
	}
	results, err := s.publishSelection(ctx, plans, allowed)
	return TVSelection{TVRecord: saved, Results: results}, err
}
