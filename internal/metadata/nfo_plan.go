package metadata

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/nfo"
	"golang.org/x/sys/unix"
)

var (
	ErrNFOScopeChanged = errors.New("the file count changed. Refresh and review the selection again")
	ErrNFOStale        = errors.New("NFO plan expired. Preview again")
	ErrNFOAudit        = errors.New("NFO audit failed")
	ErrNFOConflict     = errors.New("movie NFO target unavailable")
	ErrReadOnly        = errors.New("the media source is read-only")
	ErrProvider        = errors.New("metadata provider failed")
)

type planVideo struct {
	root string
	path string
	stat string // device, inode, size and modification time in nanoseconds
}

type WritePlan struct {
	ID            string  `json:"id"`
	MediaItemID   int64   `json:"mediaItemId"`
	TargetPath    string  `json:"targetPath"`
	Original      string  `json:"original"`
	Content       string  `json:"content"`
	State         string  `json:"state"`
	CreatedAt     string  `json:"createdAt"`
	Conflict      bool    `json:"conflict"`
	WillReplace   bool    `json:"willReplace"`
	TVEdit        *TVEdit `json:"tvEdit,omitempty"`
	MetadataSaved bool    `json:"metadataSaved"`
	NFOWritten    bool    `json:"nfoWritten"`
	Retryable     bool    `json:"retryable"`
	IndexState    string  `json:"indexState,omitempty"`
	IndexError    string  `json:"indexError,omitempty"`
	video         planVideo
	baseline      string
	movieEdit     *Record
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

func (s *Service) newPlan(ctx context.Context, mediaID int64, video planVideo, target string) (WritePlan, error) {
	path := target
	if path == "" {
		path = video.path
	}
	dir, err := s.openNFOParent(path)
	if err != nil {
		return WritePlan{}, err
	}
	defer dir.Close()
	if target == "" {
		target, err = s.movieWriteTarget(ctx, dir, mediaID, video.path)
		if err != nil {
			return WritePlan{}, err
		}
	}
	original, exists, err := readNFO(dir, target)
	if err != nil {
		return WritePlan{}, err
	}
	return WritePlan{ID: uuid.NewString(), MediaItemID: mediaID, video: video, TargetPath: target, Original: string(original), WillReplace: exists, State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

func (s *Service) logPlans(plans []WritePlan, err error) {
	if err != nil {
		s.logger.Warn("NFO preview failed", "plan_id", plans[0].ID, "media_item_id", plans[0].MediaItemID, "count", len(plans), "audit_failed", errors.Is(err, ErrNFOAudit))
		return
	}
	s.logger.Info("NFO plans created", "plan_id", plans[0].ID, "media_item_id", plans[0].MediaItemID, "count", len(plans))
}

func (s *Service) storePlans(ctx context.Context, plans []WritePlan) error {
	err := s.repo.SaveWritePlans(ctx, plans)
	s.logPlans(plans, err)
	return err
}

// Resolve the indexed video again even for a shared movie.nfo or season.nfo
// whose target filename would survive a video rename.
func (s *Service) indexedVideo(ctx context.Context, id int64, edit *TVEdit, target string) (planVideo, error) {
	var root, relative, showPath string
	var sourceID, showID int64
	var writeBlocked int
	var season, episode int
	err := s.db.QueryRowContext(ctx, `SELECT s.id,s.root_path,m.relative_path,COALESCE(e.show_id,0),COALESCE(e.season_number,0),
        COALESCE(e.episode_start,0),COALESCE(sh.relative_path,'') FROM media_items m JOIN sources s ON s.id=m.source_id
        LEFT JOIN tv_episodes e ON e.media_item_id=m.id LEFT JOIN tv_shows sh ON sh.id=e.show_id
		WHERE m.id=? AND m.missing=0 AND s.enabled=1`, id).Scan(&sourceID, &root, &relative, &showID, &season, &episode, &showPath)
	if err != nil || !filepath.IsLocal(relative) {
		return planVideo{}, errors.New("indexed media unavailable")
	}
	path := filepath.Join(root, relative)
	if edit == nil {
		if showID != 0 {
			return planVideo{}, errors.New("not a movie")
		}
	} else {
		if showID != edit.ShowID {
			return planVideo{}, errors.New("indexed show changed")
		}
		switch edit.Kind {
		case "show":
			if filepath.Join(root, showPath, "tvshow.nfo") != target {
				return planVideo{}, errors.New("show path changed")
			}
		case "season":
			if season != edit.SeasonNumber || filepath.Join(filepath.Dir(path), "season.nfo") != target {
				return planVideo{}, errors.New("season path changed")
			}
			var first int64
			err := s.db.QueryRowContext(ctx, `SELECT m.id FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
				WHERE e.show_id=? AND e.season_number=? AND m.missing=0 ORDER BY e.episode_start,m.relative_path LIMIT 1`, showID, season).Scan(&first)
			if err != nil || first != id {
				return planVideo{}, errors.New("season target changed")
			}
			if err := checkSeasonNFOOwner(ctx, s.db, tvJobSnapshot{SourceID: sourceID, ShowID: showID, Season: season}, relative); err != nil {
				return planVideo{}, err
			}
		case "episode":
			if season != edit.SeasonNumber || episode != edit.EpisodeNumber || edit.EpisodeID != id || strings.TrimSuffix(path, filepath.Ext(path))+".nfo" != target {
				return planVideo{}, errors.New("episode selection changed")
			}
			var duplicate bool
			err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
				WHERE e.show_id=? AND e.season_number=? AND e.episode_start=? AND m.missing=0 AND m.id<>?)`, showID, season, episode, id).Scan(&duplicate)
			if err != nil {
				return planVideo{}, err
			}
			if duplicate {
				return planVideo{}, errors.New("multiple media files share this episode's metadata")
			}
		default:
			return planVideo{}, errors.New("invalid TV scope")
		}
	}
	dir, err := s.openNFOParent(path)
	if err != nil {
		return planVideo{}, err
	}
	defer dir.Close()
	info, err := dir.Lstat(filepath.Base(path))
	if err != nil || !info.Mode().IsRegular() {
		return planVideo{}, errors.New("media file unavailable")
	}
	if err := s.db.QueryRowContext(ctx, `SELECT write_blocked FROM sources WHERE id=?`, sourceID).Scan(&writeBlocked); err != nil || writeBlocked != 0 {
		return planVideo{}, ErrReadOnly
	}
	if unix.Access(root, unix.W_OK) != nil {
		return planVideo{}, ErrReadOnly
	}
	identity, err := tvIdentity(info)
	if err != nil {
		return planVideo{}, err
	}
	return planVideo{root: root, path: path, stat: fmt.Sprintf("%s:%d:%d", identity, info.Size(), info.ModTime().UnixNano())}, nil
}

func (s *Service) tvPlans(ctx context.Context, showID int64, inputs []TVNFOInput, writable bool, allowed func(string) bool) ([]WritePlan, error) {
	if !writable {
		return nil, ErrReadOnly
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("%w: no indexed TV targets", ErrTVNFOConflict)
	}
	plans := make([]WritePlan, 0, len(inputs))
	seen := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		input.Shared = input.Shared || seen[input.TargetPath]
		if err := input.checkTarget(); err != nil {
			return nil, err
		}
		seen[input.TargetPath] = true
		if err := files.CheckAllowed(input.TargetPath, allowed); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		scope := TVEdit{ShowID: showID, Kind: input.Kind, SeasonNumber: input.SeasonNumber, EpisodeNumber: input.EpisodeNumber}
		if input.Kind == "episode" {
			scope.EpisodeID = input.MediaItemID
		}
		video, err := s.indexedVideo(ctx, input.MediaItemID, &scope, input.TargetPath)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		plan, err := s.newPlan(ctx, input.MediaItemID, video, input.TargetPath)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrTVNFOConflict, err)
		}
		plan.TVEdit = &scope
		plans = append(plans, plan)
	}
	return plans, nil
}

func (s *Service) PreviewTVEdit(ctx context.Context, edit TVEdit, input TVNFOInput) ([]WritePlan, error) {
	if err := input.checkTarget(); err != nil {
		return nil, err
	}
	video, err := s.indexedVideo(ctx, input.MediaItemID, &edit, input.TargetPath)
	if err != nil {
		return nil, err
	}
	plan, err := s.newPlan(ctx, input.MediaItemID, video, input.TargetPath)
	if err != nil {
		return nil, err
	}
	plan.TVEdit = &edit
	plan.baseline, err = savedBaseline(ctx, s.db, plan)
	if err != nil {
		return nil, err
	}
	record, err := s.tvEditRecord(ctx, edit, input, false)
	if err != nil {
		return nil, err
	}
	var content []byte
	if len(plan.Original) > 0 {
		content, err = nfo.EditTVText([]byte(plan.Original), nfo.TVTextEdit{Kind: input.Kind, Season: input.SeasonNumber, Episode: input.EpisodeNumber, Title: edit.Title, Plot: edit.Overview})
	} else {
		content, err = tvNFOContent(record, input)
	}
	if err != nil {
		return nil, err
	}
	if len(content) > tvNFOLimit {
		return nil, errors.New("TV NFO exceeds the 1 MiB safety limit")
	}
	plan.Content = string(content)
	plans := []WritePlan{plan}
	if err := s.storePlans(ctx, plans); err != nil {
		return nil, err
	}
	return plans, nil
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

// MovieNFO produces the Kodi bytes without creating or authorizing a browser plan.
func MovieNFO(record Record) (string, error) {
	record.Title = strings.TrimSpace(record.Title)
	if record.Title == "" {
		return "", errors.New("title is required")
	}
	record.Overview = strings.TrimSpace(record.Overview)
	record.OriginalTitle = strings.TrimSpace(record.OriginalTitle)
	record.ContentRating = strings.TrimSpace(record.ContentRating)
	content, err := nfo.WriteMovie(nfo.Movie{Title: record.Title, OriginalTitle: record.OriginalTitle, Year: record.Year, Plot: record.Overview, Runtime: record.RuntimeMinutes, Genres: record.Genres, TMDbID: record.ProviderID, PosterURL: record.PosterURL, BackdropURL: record.BackdropURL, Rating: record.Rating, Votes: record.Votes, ContentRating: record.ContentRating, Directors: record.Directors, Writers: record.Writers, Studios: record.Studios, Cast: kodiPeople(record.Cast)})
	if err != nil {
		return "", err
	}
	if len(content) > tvNFOLimit {
		return "", errors.New("movie NFO exceeds the 1 MiB safety limit")
	}
	return string(content), nil
}

func (s *Service) moviePlan(ctx context.Context, id int64, mediaPath string, writable bool) (WritePlan, error) {
	if !writable {
		return WritePlan{}, ErrReadOnly
	}
	video, err := s.indexedVideo(ctx, id, nil, "")
	if err != nil {
		return WritePlan{}, err
	}
	if video.path != mediaPath {
		return WritePlan{}, ErrNFOStale
	}
	return s.newPlan(ctx, id, video, "")
}

func (s *Service) Preview(ctx context.Context, record Record, mediaPath string, writable bool) (WritePlan, error) {
	if _, err := validatedMovieLocks(record.LockedFields); err != nil {
		return WritePlan{}, err
	}
	plan, err := s.moviePlan(ctx, record.MediaItemID, mediaPath, writable)
	if err != nil {
		return WritePlan{}, err
	}
	plan.movieEdit = &record
	plan.baseline, err = savedBaseline(ctx, s.db, plan)
	if err != nil {
		return WritePlan{}, err
	}
	plan.Content, err = MovieNFO(record)
	if err != nil {
		return WritePlan{}, err
	}
	if err := s.storePlans(ctx, []WritePlan{plan}); err != nil {
		return WritePlan{}, err
	}
	return plan, nil
}
