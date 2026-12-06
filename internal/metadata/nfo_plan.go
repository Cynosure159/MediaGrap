package metadata

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/nfo"
)

type WritePlan struct {
	ID          string `json:"id"`
	MediaItemID int64  `json:"mediaItemId"`
	TargetPath  string `json:"targetPath"`
	Content     string `json:"content"`
	State       string `json:"state"`
	CreatedAt   string `json:"createdAt"`
	Conflict    bool   `json:"conflict"`
	WillReplace bool   `json:"willReplace"`
}

type TVNFOInput struct {
	MediaItemID   int64
	Kind          string
	TargetPath    string
	SeasonNumber  int
	EpisodeNumber int
}

// PreviewTVNFO creates reviewable, independent write plans for a selected TV
// show. It does not write any media-side file; callers must apply each plan.
func (s *Service) PreviewTVNFO(ctx context.Context, record TVRecord, inputs []TVNFOInput, writable bool) ([]WritePlan, error) {
	if !writable {
		return nil, errors.New("the media source is read-only")
	}
	if strings.TrimSpace(record.Title) == "" {
		return nil, errors.New("select TV metadata before creating NFO plans")
	}
	plans := make([]WritePlan, 0, len(inputs))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, input := range inputs {
		if input.MediaItemID < 1 || strings.TrimSpace(input.TargetPath) == "" {
			return nil, errors.New("TV NFO target is invalid")
		}
		content, buildErr := tvNFOContent(record, input)
		if buildErr != nil {
			return nil, buildErr
		}
		willReplace, inspectErr := inspectNFOReplacement(input.TargetPath)
		if inspectErr != nil {
			return nil, inspectErr
		}
		plan := WritePlan{ID: uuid.NewString(), MediaItemID: input.MediaItemID, TargetPath: input.TargetPath, Content: string(content), State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339), WillReplace: willReplace}
		if _, err := tx.ExecContext(ctx, `INSERT INTO write_plans(id,media_item_id,target_path,content,state) VALUES(?,?,?,?,?)`, plan.ID, plan.MediaItemID, plan.TargetPath, plan.Content, plan.State); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,media_item_id,target_path,detail) VALUES('tv.nfo.preview',?,?,?)`, plan.MediaItemID, plan.TargetPath, "TV NFO save plan created"); err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.logger.Info("TV NFO plans created", "show_id", record.ShowID, "plan_count", len(plans))
	return plans, nil
}

func tvNFOContent(record TVRecord, input TVNFOInput) ([]byte, error) {
	switch input.Kind {
	case "show":
		return nfo.WriteTVShow(nfo.TVShow{Title: record.Title, OriginalTitle: record.OriginalTitle, Year: record.Year, Plot: record.Overview, Genres: record.Genres, TMDbID: record.ProviderID, TVDBID: record.TVDBID, PosterURL: record.PosterURL, BackdropURL: record.BackdropURL, Rating: record.Rating, Votes: record.Votes, Status: record.Status, Network: record.Network, Cast: kodiPeople(record.Cast)})
	case "season":
		return nfo.WriteSeason(fmt.Sprintf("Season %d", input.SeasonNumber), input.SeasonNumber)
	case "episode":
		for _, episode := range record.Episodes {
			if episode.SeasonNumber == input.SeasonNumber && episode.EpisodeNumber == input.EpisodeNumber {
				return nfo.WriteEpisode(nfo.Episode{Title: episode.Title, Plot: episode.Overview, Season: episode.SeasonNumber, Episode: episode.EpisodeNumber, AirDate: episode.AirDate, Runtime: episode.RuntimeMinutes, StillURL: episode.StillURL})
			}
		}
		return nil, fmt.Errorf("remote metadata for S%02dE%02d is unavailable", input.SeasonNumber, input.EpisodeNumber)
	default:
		return nil, errors.New("unknown TV NFO kind")
	}
}

func inspectNFOReplacement(target string) (bool, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect NFO target: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return true, errors.New("target NFO is not a regular file and cannot be replaced")
	}
	return true, nil
}

func (s *Service) Preview(ctx context.Context, record Record, mediaPath string, writable bool) (WritePlan, error) {
	if !writable {
		return WritePlan{}, errors.New("the media source is read-only")
	}
	record, err := s.Save(ctx, record)
	if err != nil {
		return WritePlan{}, err
	}
	return s.previewMovieRecord(ctx, record, mediaPath, writable)
}

// previewMovieRecord plans an already-persisted snapshot without saving again.
// Provider selection must not undo a manual save racing after its atomic merge.
func (s *Service) previewMovieRecord(ctx context.Context, record Record, mediaPath string, writable bool) (WritePlan, error) {
	if !writable {
		return WritePlan{}, errors.New("the media source is read-only")
	}
	content, err := nfo.WriteMovie(nfo.Movie{Title: record.Title, OriginalTitle: record.OriginalTitle, Year: record.Year, Plot: record.Overview, Runtime: record.RuntimeMinutes, Genres: record.Genres, TMDbID: record.ProviderID, PosterURL: record.PosterURL, BackdropURL: record.BackdropURL, Rating: record.Rating, Votes: record.Votes, ContentRating: record.ContentRating, Directors: record.Directors, Writers: record.Writers, Studios: record.Studios, Cast: kodiPeople(record.Cast)})
	if err != nil {
		return WritePlan{}, err
	}
	target, willReplace, err := nfoTarget(mediaPath)
	if err != nil {
		return WritePlan{}, err
	}
	plan := WritePlan{ID: uuid.NewString(), MediaItemID: record.MediaItemID, TargetPath: target, Content: string(content), State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339), WillReplace: willReplace}
	if err = s.repo.SaveWritePlan(ctx, plan); err != nil {
		return WritePlan{}, err
	}
	_ = s.repo.InsertAuditEntry(ctx, "nfo.preview", plan.MediaItemID, plan.TargetPath, "NFO save plan created")
	return plan, nil
}
func (s *Service) Plan(ctx context.Context, id string) (WritePlan, error) {
	return s.repo.GetWritePlan(ctx, id)
}
func (s *Service) Apply(ctx context.Context, id string, allowed func(string) bool) (WritePlan, error) {
	release, lockErr := files.LockMutation(ctx)
	if lockErr != nil {
		return WritePlan{}, lockErr
	}
	defer release()
	plan, err := s.Plan(ctx, id)
	if err != nil {
		return WritePlan{}, err
	}
	if plan.State != "previewed" {
		return WritePlan{}, errors.New("write plan is no longer pending")
	}
	if err := files.CheckAllowed(plan.TargetPath, allowed); err != nil {
		return WritePlan{}, err
	}
	if plan.Conflict {
		_ = s.repo.UpdateWritePlanState(ctx, id, "conflicted")
		return WritePlan{}, errors.New("target NFO is not a regular file and cannot be replaced")
	}
	if err := files.AtomicWriteFile(plan.TargetPath, []byte(plan.Content)); err != nil {
		return WritePlan{}, fmt.Errorf("write NFO: %w", err)
	}
	if err = s.repo.UpdateWritePlanState(ctx, id, "applied"); err != nil {
		return WritePlan{}, err
	}
	detail := "NFO created atomically"
	if plan.WillReplace {
		detail = "Existing NFO replaced atomically"
	}
	_ = s.repo.InsertAuditEntry(ctx, "nfo.apply", plan.MediaItemID, plan.TargetPath, detail)
	return s.Plan(ctx, id)
}

func nfoTarget(mediaPath string) (string, bool, error) {
	candidates := []string{strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + ".nfo", filepath.Join(filepath.Dir(mediaPath), "movie.nfo")}
	for _, candidate := range candidates {
		willReplace, _, err := files.ValidateTarget(candidate)
		if err == nil && willReplace {
			return candidate, true, nil
		} else if err != nil {
			return "", false, fmt.Errorf("inspect NFO target: %w", err)
		}
	}
	return candidates[0], false, nil
}
