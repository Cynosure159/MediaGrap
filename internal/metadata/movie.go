package metadata

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/nfo"
)

type Record struct {
	MediaItemID    int64    `json:"mediaItemId"`
	Provider       string   `json:"provider"`
	ProviderID     string   `json:"providerId"`
	Title          string   `json:"title"`
	OriginalTitle  string   `json:"originalTitle"`
	Year           *int     `json:"year"`
	Overview       string   `json:"overview"`
	RuntimeMinutes *int     `json:"runtimeMinutes"`
	Genres         []string `json:"genres"`
	PosterURL      string   `json:"posterUrl"`
	BackdropURL    string   `json:"backdropUrl"`
	Rating         *float64 `json:"rating"`
	Votes          *int     `json:"votes"`
	ContentRating  string   `json:"contentRating"`
	Directors      []string `json:"directors"`
	Writers        []string `json:"writers"`
	Studios        []string `json:"studios"`
	Cast           []Person `json:"cast"`
	LockedFields   []string `json:"lockedFields"`
	UpdatedAt      string   `json:"updatedAt"`
}

func (s *Service) Search(ctx context.Context, query string, year *int) ([]Candidate, error) {
	return s.provider.SearchMovies(ctx, strings.TrimSpace(query), year)
}

func (s *Service) fetchMovie(ctx context.Context, itemID int64, providerID string) (Record, error) {
	s.logger.Info("TMDb movie selection started", "media_item_id", itemID, "provider_id", providerID)
	details, err := s.provider.Movie(ctx, providerID)
	if err != nil {
		s.logger.Warn("TMDb movie selection failed", "media_item_id", itemID, "provider_id", providerID, "error", err)
		return Record{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	record := Record{MediaItemID: itemID, Provider: "tmdb", ProviderID: details.ID, Title: details.Title, OriginalTitle: details.OriginalTitle, Year: details.Year, Overview: details.Overview, RuntimeMinutes: details.Runtime, Genres: details.Genres, PosterURL: details.PosterURL, BackdropURL: details.BackdropURL, Rating: details.Rating, Votes: details.Votes, ContentRating: details.ContentRating, Directors: details.Directors, Writers: details.Writers, Studios: details.Studios, Cast: details.Cast}
	if strings.TrimSpace(record.Title) == "" {
		return Record{}, errors.New("title is required")
	}
	return record, nil
}

func (s *Service) Select(ctx context.Context, itemID int64, providerID string) (Record, error) {
	record, err := s.fetchMovie(ctx, itemID, providerID)
	if err != nil {
		return Record{}, err
	}
	saved, err := s.repo.ReplaceMovieRecord(ctx, record)
	if err != nil {
		s.logger.Warn("TMDb movie metadata save failed", "media_item_id", itemID, "error", err)
		return Record{}, err
	}
	s.logger.Info("TMDb movie selection completed", "media_item_id", itemID, "cast_count", len(saved.Cast), "director_count", len(saved.Directors), "has_rating", saved.Rating != nil)
	return saved, nil
}

// SelectAndWrite replaces unlocked metadata with the explicitly selected
// provider result and immediately writes its Kodi NFO using the same atomic
// write and audit path as an applied write plan.
func (s *Service) SelectAndWrite(ctx context.Context, itemID int64, providerID, mediaPath string, writable bool, allowed func(string) bool) (MovieSelection, error) {
	if err := files.CheckAllowed(mediaPath, allowed); err != nil {
		return MovieSelection{}, fmt.Errorf("%w: %w", ErrNFOConflict, err)
	}
	plan, err := s.moviePlan(ctx, itemID, mediaPath, writable)
	if err != nil {
		return MovieSelection{}, fmt.Errorf("%w: %w", ErrNFOConflict, err)
	}
	if err := files.CheckAllowed(plan.TargetPath, allowed); err != nil {
		return MovieSelection{}, fmt.Errorf("%w: %w", ErrNFOConflict, err)
	}
	record, err := s.fetchMovie(ctx, itemID, providerID)
	if err != nil {
		return MovieSelection{}, err
	}
	existing, err := s.Record(ctx, itemID)
	if err != nil {
		return MovieSelection{}, err
	}
	plan.baseline, err = snapshotJSON(existing)
	if err != nil {
		return MovieSelection{}, err
	}
	retainMovieLocks(&record, existing)
	plan.Content, err = MovieNFO(record)
	if err != nil {
		return MovieSelection{}, fmt.Errorf("%w: %w", ErrNFOConflict, err)
	}
	plan.MetadataSaved = true
	plans := []WritePlan{plan}
	if err := s.recheckSelection(ctx, plans, allowed); err != nil {
		return MovieSelection{}, err
	}
	saved, err := s.repo.SaveMovieSelection(ctx, record, plans)
	s.logPlans(plans, err)
	if err != nil {
		return MovieSelection{}, err
	}
	results, err := s.publishSelection(ctx, plans, allowed)
	return MovieSelection{Record: saved, Results: results}, err
}

func (s *Service) Record(ctx context.Context, itemID int64) (Record, error) {
	return s.repo.GetRecord(ctx, itemID)
}

// ErrExistingNFO identifies a rejected/unreadable local sidecar, not a database failure.
var ErrExistingNFO = errors.New("existing NFO unavailable")

// ReadExistingNFO loads the sidecar paired with a media file without changing it.
// Symlink sidecars are rejected so an allowlisted media path cannot escape its source.
func (s *Service) ReadExistingNFO(mediaPath string, itemID int64) (record Record, found bool, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w: %w", ErrExistingNFO, err)
		}
	}()
	_, contents, exists, err := s.ReadMovieNFO(mediaPath)
	if err != nil || !exists {
		return Record{}, false, err
	}
	movie, err := nfo.ParseMovie(contents)
	if err != nil {
		return Record{}, false, fmt.Errorf("parse existing NFO: %w", err)
	}
	if movie.Title == "" {
		return Record{}, false, errors.New("existing NFO has no movie title")
	}
	return normalized(Record{MediaItemID: itemID, Provider: "nfo", ProviderID: movie.TMDbID, Title: movie.Title, OriginalTitle: movie.OriginalTitle, Year: movie.Year, Overview: movie.Plot, RuntimeMinutes: movie.Runtime, Genres: movie.Genres, PosterURL: movie.PosterURL, BackdropURL: movie.BackdropURL, Rating: movie.Rating, Votes: movie.Votes, ContentRating: movie.ContentRating, Directors: movie.Directors, Writers: movie.Writers, Studios: movie.Studios, Cast: metadataPeople(movie.Cast), LockedFields: []string{}}), true, nil
}

// HydrateExistingNFO persists local Kodi metadata only when the item has no
// selected or manually saved SQLite metadata. Scans remain read-only for media
// files; this only repopulates the application index after a source is readded.
func (s *Service) HydrateExistingNFO(ctx context.Context, itemID int64, mediaPath string) error {
	record, found, err := s.PrepareExistingNFO(ctx, itemID, mediaPath)
	if err != nil || !found {
		return err
	}
	return s.HydratePreparedNFO(ctx, record)
}

// PrepareExistingNFO performs read/parse work without a write transaction.
func (s *Service) PrepareExistingNFO(ctx context.Context, itemID int64, mediaPath string) (Record, bool, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, false, err
	}
	existing, err := s.Record(ctx, itemID)
	if err != nil || existing.Title != "" {
		return Record{}, false, err
	}
	return s.ReadExistingNFO(mediaPath, itemID)
}

// HydratePreparedNFO is called by the ordered scan writer, never its readers.
func (s *Service) HydratePreparedNFO(ctx context.Context, record Record) error {
	if record.MediaItemID <= 0 || strings.TrimSpace(record.Title) == "" {
		return errors.New("invalid prepared NFO metadata")
	}
	changed, err := s.repo.HydrateRecord(ctx, record)
	if err == nil && changed {
		s.logger.Info("existing movie NFO hydrated", "media_item_id", record.MediaItemID)
	}
	return err
}

func normalized(record Record) Record {
	if record.Genres == nil {
		record.Genres = []string{}
	}
	if record.LockedFields == nil {
		record.LockedFields = []string{}
	}
	if record.Directors == nil {
		record.Directors = []string{}
	}
	if record.Writers == nil {
		record.Writers = []string{}
	}
	if record.Studios == nil {
		record.Studios = []string{}
	}
	if record.Cast == nil {
		record.Cast = []Person{}
	}
	return record
}
func kodiPeople(people []Person) []nfo.Person {
	result := make([]nfo.Person, 0, len(people))
	for _, person := range people {
		result = append(result, nfo.Person{Name: person.Name, Role: person.Role, Thumb: person.ProfileURL})
	}
	return result
}
func metadataPeople(people []nfo.Person) []Person {
	result := make([]Person, 0, len(people))
	for _, person := range people {
		result = append(result, Person{Name: person.Name, Role: person.Role, ProfileURL: person.Thumb})
	}
	return result
}
func (s *Service) Save(ctx context.Context, record Record) (Record, error) {
	if strings.TrimSpace(record.Title) == "" {
		return Record{}, errors.New("title is required")
	}
	if err := s.repo.SaveRecord(ctx, record); err != nil {
		return Record{}, err
	}
	return s.Record(ctx, record.MediaItemID)
}
