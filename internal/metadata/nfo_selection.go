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
}

func (p WritePlan) Result() NFOResult {
	result := NFOResult{PlanID: p.ID, TargetPath: filepath.Base(p.TargetPath), State: p.State, NFOWritten: p.NFOWritten, Retryable: p.Retryable}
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

func (s *Service) publishSelection(ctx context.Context, plans []WritePlan, allowed func(string) bool) error {
	var failed SelectionWriteError
	for _, p := range plans {
		result, err := s.Apply(ctx, p.ID, allowed)
		if err != nil {
			failed.Cause = errors.Join(failed.Cause, err)
			if result.ID == "" {
				result = p
			}
		}
		failed.Results = append(failed.Results, result.Result())
	}
	if failed.Cause != nil {
		return &failed
	}
	return nil
}

func (s *Service) saveTVSelection(ctx context.Context, record TVRecord, season, episode *int, inputs []TVNFOInput, plans []WritePlan, allowed func(string) bool) (TVRecord, error) {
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
			return TVRecord{}, fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		if len(content) > tvNFOLimit {
			return TVRecord{}, fmt.Errorf("%w: TV NFO exceeds the 1 MiB safety limit", ErrTVNFOConflict)
		}
		plans[i].Content = string(content)
		plans[i].MetadataSaved = true
		plans[i].baseline, err = tvBaseline(record, *plans[i].TVEdit)
		if err != nil {
			return TVRecord{}, err
		}
	}
	if err := s.recheckSelection(ctx, plans, allowed); err != nil {
		return TVRecord{}, err
	}
	saved, err := s.repo.SaveTVSelection(ctx, record, season, episode, plans)
	s.logPlans(plans, err)
	if err != nil {
		return TVRecord{}, err
	}
	return saved, s.publishSelection(ctx, plans, allowed)
}
