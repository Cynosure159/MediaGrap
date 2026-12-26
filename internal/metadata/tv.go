package metadata

import (
	"context"
	"errors"
	"fmt"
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
	Seasons       []TVSeasonDetails  `json:"seasons"`
	Episodes      []TVEpisodeDetails `json:"episodes"`
	LockedFields  []string           `json:"lockedFields"`
	UpdatedAt     string             `json:"updatedAt"`
}

type TVSeasonDetails struct {
	SeasonNumber int    `json:"seasonNumber"`
	Title        string `json:"title"`
	Overview     string `json:"overview"`
}

func (s *Service) SearchTV(ctx context.Context, query string, year *int) ([]Candidate, error) {
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return nil, errors.New("TV metadata provider is unavailable")
	}
	return provider.SearchTV(ctx, strings.TrimSpace(query), year)
}

// SelectTV replaces matched metadata without writing files. The normal
// candidate click path calls SelectTVAndWrite and keeps its immediate NFO
// publication behavior.
func (s *Service) SelectTV(ctx context.Context, showID int64, providerID string, seasons []int) (TVRecord, error) {
	record, err := s.fetchTVShow(ctx, showID, providerID, seasons)
	if err != nil {
		return TVRecord{}, err
	}
	saved, err := s.repo.ReplaceTVRecord(ctx, record)
	if err != nil {
		return TVRecord{}, err
	}
	return saved, nil
}

func (s *Service) fetchTVShow(ctx context.Context, showID int64, providerID string, seasons []int) (TVRecord, error) {
	provider, ok := s.provider.(TVProvider)
	if !ok {
		return TVRecord{}, errors.New("TV metadata provider is unavailable")
	}
	s.logger.Info("TMDb TV metadata replacement started", "show_id", showID, "provider_id", providerID, "season_count", len(seasons))
	details, err := provider.TV(ctx, providerID)
	if err != nil {
		s.logger.Warn("TMDb TV metadata replacement failed", "show_id", showID, "provider_id", providerID, "error", err)
		return TVRecord{}, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	episodes := make([]TVEpisodeDetails, 0)
	for _, season := range seasons {
		remote, fetchErr := provider.TVSeason(ctx, providerID, season)
		if fetchErr != nil {
			s.logger.Warn("TMDb TV season lookup failed", "show_id", showID, "season_number", season, "error", fetchErr)
			return TVRecord{}, fmt.Errorf("%w: %w", ErrProvider, fetchErr)
		}
		episodes = append(episodes, remote...)
	}
	existing, err := s.TVRecord(ctx, showID)
	if err != nil {
		return TVRecord{}, err
	}
	if details.TVDBID == "" {
		details.TVDBID = existing.TVDBID
	}
	if details.IMDbID == "" {
		details.IMDbID = existing.IMDbID
	}
	record := TVRecord{ShowID: showID, Provider: "tmdb", ProviderID: details.ID, TVDBID: details.TVDBID, IMDbID: details.IMDbID, Title: details.Title, OriginalTitle: details.OriginalTitle, Year: details.Year, Overview: details.Overview, Genres: details.Genres, PosterURL: details.PosterURL, BackdropURL: details.BackdropURL, Rating: details.Rating, Votes: details.Votes, Status: details.Status, Network: details.Network, Cast: details.Cast, Seasons: existing.Seasons, Episodes: episodes}
	if showID < 1 || strings.TrimSpace(record.Title) == "" {
		return TVRecord{}, errors.New("TV show title is required")
	}
	return record, nil
}

func (s *Service) fetchTVEpisodes(ctx context.Context, showID int64, season int, episode *int) (TVRecord, error) {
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
	record.Episodes = selected
	return record, nil
}

// SelectTVAndWrite replaces a show's selected metadata and immediately applies
// one atomic Kodi NFO write for every supplied show, season, and episode target.
// Image files are deliberately outside this operation.
func (s *Service) SelectTVAndWrite(ctx context.Context, showID int64, providerID string, seasons []int, inputs []TVNFOInput, writable bool, allowed func(string) bool) (TVSelection, error) {
	plans, err := s.tvPlans(ctx, showID, inputs, writable, allowed)
	if err != nil {
		return TVSelection{}, err
	}
	record, err := s.fetchTVShow(ctx, showID, providerID, seasons)
	if err != nil {
		return TVSelection{}, err
	}
	return s.saveTVSelection(ctx, record, nil, nil, inputs, plans, allowed)
}

// ScrapeTVSeasonAndWrite refreshes only one indexed season. It retains show and
// other-season metadata, then writes only that season's NFO and episode NFOs.
func (s *Service) ScrapeTVSeasonAndWrite(ctx context.Context, showID int64, seasonNumber int, inputs []TVNFOInput, writable bool, allowed func(string) bool) (TVSelection, error) {
	return s.scrapeTVAndWrite(ctx, showID, seasonNumber, nil, inputs, writable, allowed)
}

// ScrapeTVEpisodeAndWrite refreshes a single indexed episode without changing
// the rest of the show. The owning show must already be matched to TMDb.
func (s *Service) ScrapeTVEpisodeAndWrite(ctx context.Context, showID int64, seasonNumber int, episodeNumber int, input TVNFOInput, writable bool, allowed func(string) bool) (TVSelection, error) {
	return s.scrapeTVAndWrite(ctx, showID, seasonNumber, &episodeNumber, []TVNFOInput{input}, writable, allowed)
}

func (s *Service) scrapeTVAndWrite(ctx context.Context, showID int64, season int, episode *int, inputs []TVNFOInput, writable bool, allowed func(string) bool) (TVSelection, error) {
	plans, err := s.tvPlans(ctx, showID, inputs, writable, allowed)
	if err != nil {
		return TVSelection{}, err
	}
	record, err := s.fetchTVEpisodes(ctx, showID, season, episode)
	if err != nil {
		return TVSelection{}, err
	}
	return s.saveTVSelection(ctx, record, &season, episode, inputs, plans, allowed)
}

func (s *Service) TVRecord(ctx context.Context, showID int64) (TVRecord, error) {
	return s.repo.GetTVRecord(ctx, showID)
}

type TVNFOWarning struct {
	Kind         string `json:"kind"`
	SeasonNumber int    `json:"seasonNumber"`
	MediaItemID  int64  `json:"mediaItemId"`
}

// ReadExistingTVNFO fills unsaved scopes independently. A broken sidecar must
// not prevent opening the rest of the show.
func (s *Service) ReadExistingTVNFO(record TVRecord, inputs []TVNFOInput) (TVRecord, bool, []TVNFOWarning) {
	seenSeasons := make(map[int]bool)
	for _, season := range record.Seasons {
		seenSeasons[season.SeasonNumber] = true
	}
	seenEpisodes := make(map[[2]int]bool)
	for _, episode := range record.Episodes {
		seenEpisodes[[2]int{episode.SeasonNumber, episode.EpisodeNumber}] = true
	}
	var warnings []TVNFOWarning
	found := false
	for _, input := range inputs {
		key := [2]int{input.SeasonNumber, input.EpisodeNumber}
		if input.Kind == "show" && record.Title != "" ||
			input.Kind == "season" && seenSeasons[input.SeasonNumber] ||
			input.Kind == "episode" && seenEpisodes[key] {
			continue
		}
		loaded, err := s.readTVSidecar(&record, input)
		if err != nil {
			s.logger.Warn("TV NFO unavailable", "show_id", record.ShowID, "kind", input.Kind, "media_item_id", input.MediaItemID, "error", err)
			warnings = append(warnings, TVNFOWarning{Kind: input.Kind, SeasonNumber: input.SeasonNumber, MediaItemID: input.MediaItemID})
			continue
		}
		if loaded {
			found = true
			switch input.Kind {
			case "season":
				seenSeasons[input.SeasonNumber] = true
			case "episode":
				seenEpisodes[key] = true
			}
		}
	}
	return normalizedTV(record), found, warnings
}

func (s *Service) readTVSidecar(record *TVRecord, input TVNFOInput) (bool, error) {
	contents, exists, err := s.ReadTVNFO(input.TargetPath)
	if err != nil || !exists || len(contents) == 0 {
		return false, err
	}
	switch input.Kind {
	case "show":
		show, err := nfo.ParseTVShow(contents)
		if err != nil {
			return false, fmt.Errorf("parse existing TV show NFO: %w", err)
		}
		record.Title, record.OriginalTitle, record.Year, record.Overview = show.Title, show.OriginalTitle, show.Year, show.Plot
		record.Provider = "nfo"
		record.ProviderID, record.TVDBID, record.Genres, record.PosterURL, record.BackdropURL = show.TMDbID, show.TVDBID, show.Genres, show.PosterURL, show.BackdropURL
		record.Rating, record.Votes, record.Status, record.Network, record.Cast = show.Rating, show.Votes, show.Status, show.Network, metadataPeople(show.Cast)
	case "season":
		season, err := nfo.ParseSeason(contents)
		if err != nil {
			return false, fmt.Errorf("parse existing season NFO: %w", err)
		}
		if season.Season != input.SeasonNumber {
			if input.Shared {
				// A flat directory's season.nfo can supply only its named season.
				return false, nil
			}
			return false, errors.New("existing NFO belongs to another season")
		}
		record.Seasons = append(record.Seasons, TVSeasonDetails{SeasonNumber: season.Season, Title: season.Title, Overview: season.Plot})
	case "episode":
		episode, err := nfo.ParseEpisode(contents)
		if err != nil {
			return false, fmt.Errorf("parse existing episode NFO: %w", err)
		}
		if episode.Season != input.SeasonNumber || episode.Episode != input.EpisodeNumber {
			return false, errors.New("existing NFO belongs to another episode")
		}
		record.Episodes = append(record.Episodes, TVEpisodeDetails{SeasonNumber: episode.Season, EpisodeNumber: episode.Episode, Title: episode.Title, Overview: episode.Plot, AirDate: episode.AirDate, RuntimeMinutes: episode.Runtime, StillURL: episode.StillURL})
	default:
		return false, errors.New("unknown TV NFO kind")
	}
	return true, nil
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
	if record.Seasons == nil {
		record.Seasons = []TVSeasonDetails{}
	}
	if record.Genres == nil {
		record.Genres = []string{}
	}
	if record.Cast == nil {
		record.Cast = []Person{}
	}
	if record.Episodes == nil {
		record.Episodes = []TVEpisodeDetails{}
	}
	if record.LockedFields == nil {
		record.LockedFields = []string{}
	}
	return record
}

// TVCandidateComparison is a read-only view of the current local draft and
// provider search results. Selecting a candidate continues to use the normal
// immediate replacement and NFO write path.
type TVCandidateComparison struct {
	Local        TVRecord    `json:"local"`
	LockedFields []string    `json:"lockedFields"`
	Items        []Candidate `json:"items"`
}

func (s *Service) CompareTVCandidates(ctx context.Context, showID int64, query string, year *int) (TVCandidateComparison, error) {
	local, err := s.TVRecord(ctx, showID)
	if err != nil {
		return TVCandidateComparison{}, err
	}
	items, err := s.SearchTV(ctx, query, year)
	if err != nil {
		return TVCandidateComparison{}, err
	}
	if items == nil {
		items = []Candidate{}
	}
	return TVCandidateComparison{Local: local, LockedFields: append([]string(nil), local.LockedFields...), Items: items}, nil
}
