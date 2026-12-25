package metadata

import (
	"context"
	"encoding/json"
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
	TVEdit      *TVEdit `json:"tvEdit,omitempty"`
	ID          string  `json:"id"`
	MediaItemID int64   `json:"mediaItemId"`
	TargetPath  string  `json:"targetPath"`
	Content     string  `json:"content"`
	State       string  `json:"state"`
	CreatedAt   string  `json:"createdAt"`
	Conflict    bool    `json:"conflict"`
	WillReplace bool    `json:"willReplace"`
}

type TVNFOInput struct {
	MediaItemID   int64
	Kind          string
	TargetPath    string
	SeasonNumber  int
	EpisodeNumber int
	Shared        bool // Another indexed entry owns the same path, even outside this scrape.
}

var ErrTVNFOConflict = errors.New("TV NFO target conflict")
var ErrSharedSeasonNFO = fmt.Errorf("%w: multiple seasons share season.nfo. Use separate season directories to write it", ErrTVNFOConflict)

func (input TVNFOInput) checkTarget() error {
	if input.MediaItemID < 1 || strings.TrimSpace(input.TargetPath) == "" {
		return fmt.Errorf("%w: invalid TV NFO target", ErrTVNFOConflict)
	}
	if input.Shared {
		if input.Kind == "season" {
			return ErrSharedSeasonNFO
		}
		return fmt.Errorf("%w: multiple TV entries share this NFO target", ErrTVNFOConflict)
	}
	return nil
}

// Check the complete write set before a provider replacement can change the library.
func checkTVScrapeTargets(inputs []TVNFOInput, writable bool, allowed func(string) bool) error {
	if !writable {
		return errors.New("the media source is read-only")
	}
	if len(inputs) == 0 {
		return fmt.Errorf("%w: no indexed TV targets", ErrTVNFOConflict)
	}
	seen := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		input.Shared = input.Shared || seen[input.TargetPath]
		if err := input.checkTarget(); err != nil {
			return err
		}
		seen[input.TargetPath] = true
		if err := files.CheckAllowed(input.TargetPath, allowed); err != nil {
			return fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		if _, err := inspectNFOReplacement(input.TargetPath); err != nil {
			return fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
	}
	return nil
}

func (s *Service) PreviewTVEdit(ctx context.Context, edit TVEdit, input TVNFOInput) ([]WritePlan, error) {
	if err := input.checkTarget(); err != nil {
		return nil, err
	}
	record, err := s.tvEditRecord(ctx, edit, input, false)
	if err != nil {
		return nil, err
	}
	return s.previewTVNFO(ctx, record, []TVNFOInput{input}, &edit)
}

func (s *Service) previewTVNFO(ctx context.Context, record TVRecord, inputs []TVNFOInput, edit *TVEdit) ([]WritePlan, error) {
	var draft *string
	if edit != nil {
		encoded, err := json.Marshal(edit)
		if err != nil {
			return nil, err
		}
		draft = new(string(encoded))
	} else if strings.TrimSpace(record.Title) == "" {
		return nil, errors.New("select TV metadata before creating NFO plans")
	}
	plans := make([]WritePlan, 0, len(inputs))
	for _, input := range inputs {
		content, willReplace, err := tvPlanContent(record, input, edit)
		if err != nil {
			return nil, err
		}
		if len(content) > tvNFOLimit {
			return nil, errors.New("TV NFO exceeds the 1 MiB safety limit")
		}
		plan := WritePlan{TVEdit: edit, ID: uuid.NewString(), MediaItemID: input.MediaItemID, TargetPath: input.TargetPath, Content: string(content), State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339), WillReplace: willReplace}
		plans = append(plans, plan)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, plan := range plans {
		if _, err := tx.ExecContext(ctx, `INSERT INTO write_plans(id,media_item_id,target_path,content,state,tv_edit_json) VALUES(?,?,?,?,?,?)`, plan.ID, plan.MediaItemID, plan.TargetPath, plan.Content, plan.State, draft); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_entries(action,show_id,media_item_id,target_path,detail) VALUES('tv.nfo.preview',?,?,?,?)`, record.ShowID, plan.MediaItemID, plan.TargetPath, "TV NFO save plan created"); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.logger.Info("TV NFO plans created", "show_id", record.ShowID, "plan_count", len(plans))
	return plans, nil
}

func tvPlanContent(record TVRecord, input TVNFOInput, edit *TVEdit) ([]byte, bool, error) {
	var exists bool
	var err error
	if edit != nil {
		var original []byte
		original, exists, err = readRegularNFO(input.TargetPath)
		if err == nil && len(original) != 0 {
			content, err := nfo.EditTVText(original, nfo.TVTextEdit{Kind: input.Kind, Season: input.SeasonNumber, Episode: input.EpisodeNumber, Title: edit.Title, Plot: edit.Overview})
			return content, true, err
		}
	} else {
		exists, err = inspectNFOReplacement(input.TargetPath)
	}
	if err != nil {
		return nil, false, err
	}
	content, err := tvNFOContent(record, input)
	return content, exists, err
}

func tvNFOContent(record TVRecord, input TVNFOInput) ([]byte, error) {
	switch input.Kind {
	case "show":
		return nfo.WriteTVShow(nfo.TVShow{Title: record.Title, OriginalTitle: record.OriginalTitle, Year: record.Year, Plot: record.Overview, Genres: record.Genres, TMDbID: record.ProviderID, TVDBID: record.TVDBID, PosterURL: record.PosterURL, BackdropURL: record.BackdropURL, Rating: record.Rating, Votes: record.Votes, Status: record.Status, Network: record.Network, Cast: kodiPeople(record.Cast)})
	case "season":
		season := nfo.Season{Title: fmt.Sprintf("Season %d", input.SeasonNumber), Season: input.SeasonNumber}
		for _, saved := range record.Seasons {
			if saved.SeasonNumber == input.SeasonNumber {
				season.Title, season.Plot = saved.Title, saved.Overview
				break
			}
		}
		return nfo.WriteSeason(season)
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
	return s.ApplyBrowserPlan(ctx, id, allowed, nil)
}

func (s *Service) ApplyBrowserPlan(ctx context.Context, id string, allowed func(string) bool, resolveTV func(context.Context, TVEdit) (TVNFOInput, error)) (WritePlan, error) {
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
	if plan.TVEdit != nil {
		if resolveTV == nil {
			return WritePlan{}, errors.New("TV edit confirmation required")
		}
		input, err := resolveTV(ctx, *plan.TVEdit)
		if err != nil {
			return WritePlan{}, err
		}
		if input.MediaItemID != plan.MediaItemID || input.TargetPath != plan.TargetPath || input.EpisodeNumber != plan.TVEdit.EpisodeNumber {
			return WritePlan{}, errors.New("TV selection changed. Preview again")
		}
		if err := s.SaveTVEdit(ctx, *plan.TVEdit, input); err != nil {
			return WritePlan{}, err
		}
	}
	if err := files.AtomicWriteFile(plan.TargetPath, []byte(plan.Content)); err != nil {
		if plan.TVEdit != nil {
			return WritePlan{}, fmt.Errorf("TV metadata saved, NFO write failed: %w", err)
		}
		return WritePlan{}, fmt.Errorf("write NFO: %w", err)
	}
	if err = s.repo.UpdateWritePlanState(ctx, id, "applied"); err != nil {
		return WritePlan{}, err
	}
	detail := "NFO created atomically"
	if plan.WillReplace {
		detail = "Existing NFO replaced atomically"
	}
	if err = s.repo.InsertAuditEntry(ctx, "nfo.apply", plan.MediaItemID, plan.TargetPath, detail); err != nil {
		return WritePlan{}, fmt.Errorf("NFO written but audit failed: %w", err)
	}
	s.logger.Info("NFO applied", "plan_id", id, "media_item_id", plan.MediaItemID, "replaced", plan.WillReplace)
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
