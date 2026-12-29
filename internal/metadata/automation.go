package metadata

import (
	"context"
	"os"

	"github.com/mediagrap/mediagrap/internal/artwork"
)

// ScrapeTVMetadata updates only the database draft. File output is deliberately
// a separate, approved plan; automation must never call the AndWrite helpers.
func (s *Service) ScrapeTVMetadata(ctx context.Context, showID int64, season int, episode *int) (TVRecord, error) {
	record, err := s.fetchTVEpisodes(ctx, showID, season, episode)
	if err != nil {
		return TVRecord{}, err
	}
	if err := s.repo.ReplaceTVEpisodes(ctx, record, season, episode, record.Episodes); err != nil {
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
