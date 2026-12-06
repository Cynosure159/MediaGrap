package metadata

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/mediagrap/mediagrap/internal/nfo"
)

type TVRecord struct {
	ShowID        int64              `json:"showId"`
	Provider      string             `json:"provider"`
	ProviderID    string             `json:"providerId"`
	TVDBID        string             `json:"tvdbId"`
	IMDbID        string             `json:"imdbId"`
	Title         string             `json:"title"`
	OriginalTitle string             `json:"originalTitle"`
	Year          *int               `json:"year"`
	Overview      string             `json:"overview"`
	Genres        []string           `json:"genres"`
	PosterURL     string             `json:"posterUrl"`
	BackdropURL   string             `json:"backdropUrl"`
	Rating        *float64           `json:"rating"`
	Votes         *int               `json:"votes"`
	Status        string             `json:"status"`
	Network       string             `json:"network"`
	Cast          []Person           `json:"cast"`
	Episodes      []TVEpisodeDetails `json:"episodes"`
	UpdatedAt     string             `json:"updatedAt"`
}

func (s *Service) SearchTV(ctx context.Context, query string, year *int) ([]Candidate, error) {
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return nil, errors.New("TV metadata provider is unavailable")
	}
	return provider.SearchTV(ctx, strings.TrimSpace(query), year)
}

func (s *Service) SelectTV(ctx context.Context, showID int64, providerID string, seasons []int) (TVRecord, error) {
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return TVRecord{}, errors.New("TV metadata provider is unavailable")
	}
	s.logger.Info("TMDb TV metadata replacement started", "show_id", showID, "provider_id", providerID, "season_count", len(seasons))
	details, err := provider.TV(ctx, providerID)
	if err != nil {
		s.logger.Warn("TMDb TV metadata replacement failed", "show_id", showID, "provider_id", providerID, "error", err)
		return TVRecord{}, err
	}
	existing, _ := s.TVRecord(ctx, showID)
	if details.TVDBID == "" {
		details.TVDBID = existing.TVDBID
	}
	if details.IMDbID == "" {
		details.IMDbID = existing.IMDbID
	}
	episodes := make([]TVEpisodeDetails, 0)
	for _, season := range seasons {
		remote, fetchErr := provider.TVSeason(ctx, providerID, season)
		if fetchErr != nil {
			s.logger.Warn("TMDb TV season lookup failed", "show_id", showID, "season_number", season, "error", fetchErr)
			return TVRecord{}, fetchErr
		}
		episodes = append(episodes, remote...)
	}
	record := TVRecord{ShowID: showID, Provider: "tmdb", ProviderID: details.ID, TVDBID: details.TVDBID, IMDbID: details.IMDbID, Title: details.Title, OriginalTitle: details.OriginalTitle, Year: details.Year, Overview: details.Overview, Genres: details.Genres, PosterURL: details.PosterURL, BackdropURL: details.BackdropURL, Rating: details.Rating, Votes: details.Votes, Status: details.Status, Network: details.Network, Cast: details.Cast, Episodes: episodes}
	saved, err := s.SaveTV(ctx, record)
	if err != nil {
		s.logger.Warn("TMDb TV metadata replacement save failed", "show_id", showID, "error", err)
		return TVRecord{}, err
	}
	s.logger.Info("TMDb TV metadata replacement completed", "show_id", showID, "episode_count", len(saved.Episodes), "cast_count", len(saved.Cast), "has_rating", saved.Rating != nil)
	return saved, nil
}

// SelectTVAndWrite replaces a show's selected metadata and immediately applies
// one atomic Kodi NFO write for every supplied show, season, and episode target.
// Image files are deliberately outside this operation.
func (s *Service) SelectTVAndWrite(ctx context.Context, showID int64, providerID string, seasons []int, inputs []TVNFOInput, writable bool, allowed func(string) bool) (TVRecord, error) {
	record, err := s.SelectTV(ctx, showID, providerID, seasons)
	if err != nil {
		return TVRecord{}, err
	}
	plans, err := s.PreviewTVNFO(ctx, record, inputs, writable)
	if err != nil {
		return TVRecord{}, err
	}
	for _, plan := range plans {
		if _, err := s.Apply(ctx, plan.ID, allowed); err != nil {
			return TVRecord{}, err
		}
	}
	s.logger.Info("TMDb TV selection NFO writes completed", "show_id", showID, "provider_id", providerID, "plan_count", len(plans))
	return record, nil
}

// ScrapeTVSeasonAndWrite refreshes only one indexed season. It retains show and
// other-season metadata, then writes only that season's NFO and episode NFOs.
func (s *Service) ScrapeTVSeasonAndWrite(ctx context.Context, showID int64, seasonNumber int, inputs []TVNFOInput, writable bool, allowed func(string) bool) (TVRecord, error) {
	s.logger.Info("TMDb TV season scrape started", "show_id", showID, "season_number", seasonNumber)
	saved, err := s.ScrapeTVMetadata(ctx, showID, seasonNumber, nil)
	if err != nil {
		return TVRecord{}, err
	}
	plans, err := s.PreviewTVNFO(ctx, saved, inputs, writable)
	if err != nil {
		return TVRecord{}, err
	}
	for _, plan := range plans {
		if _, err := s.Apply(ctx, plan.ID, allowed); err != nil {
			return TVRecord{}, err
		}
	}
	s.logger.Info("TMDb TV season scrape completed", "show_id", showID, "season_number", seasonNumber, "plan_count", len(plans))
	return saved, nil
}

// ScrapeTVEpisodeAndWrite refreshes a single indexed episode without changing
// the rest of the show. The owning show must already be matched to TMDb.
func (s *Service) ScrapeTVEpisodeAndWrite(ctx context.Context, showID int64, seasonNumber int, episodeNumber int, input TVNFOInput, writable bool, allowed func(string) bool) (TVRecord, error) {
	saved, err := s.ScrapeTVMetadata(ctx, showID, seasonNumber, &episodeNumber)
	if err != nil {
		return TVRecord{}, err
	}
	plans, err := s.PreviewTVNFO(ctx, saved, []TVNFOInput{input}, writable)
	if err != nil {
		return TVRecord{}, err
	}
	if _, err := s.Apply(ctx, plans[0].ID, allowed); err != nil {
		return TVRecord{}, err
	}
	s.logger.Info("TMDb TV episode scrape completed", "show_id", showID, "season_number", seasonNumber, "episode_number", episodeNumber)
	return saved, nil
}

func (s *Service) TVRecord(ctx context.Context, showID int64) (TVRecord, error) {
	return s.repo.GetTVRecord(ctx, showID)
}

// ReadExistingTVNFO reads existing Kodi show and episode NFOs without
// persisting or changing them. It is used only when no selected draft exists.
func (s *Service) ReadExistingTVNFO(showID int64, inputs []TVNFOInput) (TVRecord, bool, error) {
	record := normalizedTV(TVRecord{ShowID: showID, Provider: "nfo"})
	seenEpisodes := make(map[[2]int]bool)
	found := false
	for _, input := range inputs {
		contents, exists, err := readRegularNFO(input.TargetPath)
		if err != nil {
			return TVRecord{}, false, err
		}
		if !exists {
			continue
		}
		switch input.Kind {
		case "show":
			show, err := nfo.ParseTVShow(contents)
			if err != nil {
				return TVRecord{}, false, fmt.Errorf("parse existing TV show NFO: %w", err)
			}
			if strings.TrimSpace(show.Title) == "" {
				continue
			}
			record.Title, record.OriginalTitle, record.Year, record.Overview = show.Title, show.OriginalTitle, show.Year, show.Plot
			record.ProviderID, record.TVDBID, record.Genres, record.PosterURL, record.BackdropURL = show.TMDbID, show.TVDBID, show.Genres, show.PosterURL, show.BackdropURL
			record.Rating, record.Votes, record.Status, record.Network, record.Cast = show.Rating, show.Votes, show.Status, show.Network, metadataPeople(show.Cast)
			found = true
		case "episode":
			episode, err := nfo.ParseEpisode(contents)
			if err != nil {
				return TVRecord{}, false, fmt.Errorf("parse existing episode NFO: %w", err)
			}
			key := [2]int{episode.Season, episode.Episode}
			if seenEpisodes[key] {
				continue
			}
			seenEpisodes[key] = true
			record.Episodes = append(record.Episodes, TVEpisodeDetails{SeasonNumber: episode.Season, EpisodeNumber: episode.Episode, Title: episode.Title, Overview: episode.Plot, AirDate: episode.AirDate, RuntimeMinutes: episode.Runtime, StillURL: episode.StillURL})
			found = true
		}
	}
	return record, found, nil
}

func readRegularNFO(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("inspect existing NFO: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, false, errors.New("existing NFO must be a regular file")
	}
	if info.Size() > 1<<20 {
		return nil, false, errors.New("existing NFO exceeds the 1 MiB safety limit")
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("read existing NFO: %w", err)
	}
	return contents, true, nil
}

func (s *Service) SaveTV(ctx context.Context, record TVRecord) (TVRecord, error) {
	if record.ShowID < 1 || strings.TrimSpace(record.Title) == "" {
		return TVRecord{}, errors.New("TV show title is required")
	}
	if err := s.repo.SaveTVRecord(ctx, record); err != nil {
		return TVRecord{}, err
	}
	return s.TVRecord(ctx, record.ShowID)
}

func normalizedTV(record TVRecord) TVRecord {
	if record.Genres == nil {
		record.Genres = []string{}
	}
	if record.Cast == nil {
		record.Cast = []Person{}
	}
	if record.Episodes == nil {
		record.Episodes = []TVEpisodeDetails{}
	}
	return record
}
