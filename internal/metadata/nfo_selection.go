package metadata

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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

func (s *Service) publishSelection(ctx context.Context, plans []WritePlan, allowed func(string) bool) error {
	if err := s.storePlans(ctx, plans); err != nil {
		return &SelectionWriteError{Cause: err}
	}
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

func (s *Service) publishTVSelection(ctx context.Context, record TVRecord, inputs []TVNFOInput, plans []WritePlan, allowed func(string) bool) error {
	for i, input := range inputs {
		content, err := tvNFOContent(record, input)
		if err != nil {
			return &SelectionWriteError{Cause: err}
		}
		if len(content) > tvNFOLimit {
			return &SelectionWriteError{Cause: errors.New("TV NFO exceeds the 1 MiB safety limit")}
		}
		plans[i].Content = string(content)
		plans[i].MetadataSaved = true
		plans[i].baseline, err = tvBaseline(record, *plans[i].TVEdit)
		if err != nil {
			return &SelectionWriteError{Cause: err}
		}
	}
	return s.publishSelection(ctx, plans, allowed)
}
