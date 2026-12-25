package metadata

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/mediagrap/mediagrap/internal/artwork"
)

// ScrapeTVMetadata updates only the database draft. File output is deliberately
// a separate, approved plan; automation must never call the AndWrite helpers.
func (s *Service) ScrapeTVMetadata(ctx context.Context, showID int64, season int, episode *int) (TVRecord, error) {
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return TVRecord{}, errors.New("TV provider unavailable")
	}
	record, err := s.TVRecord(ctx, showID)
	if err != nil {
		return TVRecord{}, err
	}
	if record.Title == "" || record.ProviderID == "" {
		return TVRecord{}, errors.New("match TV show first")
	}
	remote, err := provider.TVSeason(ctx, record.ProviderID, season)
	if err != nil {
		return TVRecord{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	var selected []TVEpisodeDetails
	for _, item := range remote {
		if item.SeasonNumber == season && (episode == nil || item.EpisodeNumber == *episode) {
			selected = append(selected, item)
		}
	}
	if episode != nil && len(selected) == 0 {
		return TVRecord{}, fmt.Errorf("%w: TMDb episode S%02dE%02d is unavailable", ErrProvider, season, *episode)
	}
	if err := s.repo.ReplaceTVEpisodes(ctx, record, season, episode, selected); err != nil {
		return TVRecord{}, err
	}
	return s.TVRecord(ctx, showID)
}

// AutomationArtwork stages validated provider content outside the media tree.
// The safe plan engine owns publication under its rooted filesystem handle.
func (s *Service) AutomationArtwork(ctx context.Context, provider, url, mime string) ([]byte, error) {
	if err := validateArtworkSource(provider, url); err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp("", "mediagrap-artwork-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	s.artworkMu.RLock()
	client := s.artworkClient
	s.artworkMu.RUnlock()
	path, err := artwork.DownloadImage(ctx, client, url, directory, mime)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
