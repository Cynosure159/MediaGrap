package metadata

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/providers/fanart"
)

type Service struct {
	db            *sql.DB
	repo          Repository
	openNFODir    func(string) (*os.Root, error)
	provider      Provider
	artworkMu     sync.RWMutex
	artworkClient *http.Client
	artworkLocks  sync.Map
	fanart        *fanart.Client
	jobQueue      artworkJobQueue
	logger        *slog.Logger
}

type ConnectionTest struct {
	Target     string `json:"target"`
	Status     string `json:"status"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	DurationMS int64  `json:"durationMs"`
	Message    string `json:"message"`
}

type artworkJobQueue interface {
	QueuePayload(context.Context, string, *int64, []byte) (jobs.Job, error)
	RegisterJobHandler(string, func(context.Context, jobs.Job, func(int, string)) error)
}

func NewService(db *sql.DB, provider Provider) *Service {
	service := &Service{db: db, openNFODir: os.OpenRoot, repo: NewRepository(db), provider: provider, artworkClient: http.DefaultClient, logger: slog.Default()}
	if tmdb, ok := provider.(*TMDb); ok {
		service.artworkClient = tmdb.HTTPClient()
		service.logger = tmdb.Logger()
	}
	return service
}

func (s *Service) ConfigureTMDb(apiKey, language, proxy string) error {
	provider, ok := s.provider.(*TMDb)
	if !ok {
		return errors.New("TMDb provider is unavailable")
	}
	client, err := NewOutboundClient(proxy)
	if err != nil {
		return err
	}
	provider.Configure(client, apiKey, language)
	s.artworkMu.Lock()
	s.artworkClient = client
	s.artworkMu.Unlock()
	return nil
}

func (s *Service) SetFanartProvider(provider *fanart.Client) {
	s.fanart = provider
}

func (s *Service) ConfigureFanart(apiKey, language, proxy string) error {
	if s.fanart == nil {
		if strings.TrimSpace(apiKey) == "" {
			return nil
		}
		return errors.New("Fanart.tv provider is unavailable")
	}
	client, err := NewOutboundClient(proxy)
	if err != nil {
		return err
	}
	s.fanart.Configure(client, apiKey, language)
	s.artworkMu.Lock()
	s.artworkClient = client
	s.artworkMu.Unlock()
	return nil
}

func (s *Service) ConfigureProviders(apiKey, fanartAPIKey, fanartPersonalAPIKey, language, fallbackLanguage, proxy, noProxy string) error {
	client, err := NewOutboundClient(proxy, noProxy)
	if err != nil {
		return err
	}
	provider, ok := s.provider.(*TMDb)
	if !ok {
		return errors.New("TMDb provider is unavailable")
	}
	provider.ConfigureAdvanced(client, apiKey, language, fallbackLanguage)
	s.artworkMu.Lock()
	s.artworkClient = client
	s.artworkMu.Unlock()
	if s.fanart != nil {
		s.fanart.ConfigureKeys(client, fanartAPIKey, fanartPersonalAPIKey, language)
	} else if strings.TrimSpace(fanartAPIKey) != "" || strings.TrimSpace(fanartPersonalAPIKey) != "" {
		return errors.New("Fanart.tv provider is unavailable")
	}
	return nil
}

func (s *Service) TestConnection(ctx context.Context, target string) ConnectionTest {
	started := time.Now()
	result := ConnectionTest{Target: target, Status: "failed"}
	var err error
	switch target {
	case "tmdb", "proxy":
		provider, ok := s.provider.(*TMDb)
		if !ok {
			err = errors.New("TMDb provider is unavailable")
		} else {
			result.HTTPStatus, err = provider.Ping(ctx)
		}
	case "fanart_tv":
		if s.fanart == nil {
			err = errors.New("Fanart.tv provider is unavailable")
		} else {
			result.HTTPStatus, err = s.fanart.Ping(ctx)
		}
	default:
		err = errors.New("unsupported connection test target")
	}
	result.DurationMS = time.Since(started).Milliseconds()
	if err == nil {
		result.Status, result.Message = "reachable", "Connection succeeded"
	} else {
		result.Message = err.Error()
	}
	return result
}

func (s *Service) SetJobService(queue artworkJobQueue) {
	s.jobQueue = queue
	if queue != nil {
		queue.RegisterJobHandler("artwork_download", s.handleArtworkDownloadJob)
		queue.RegisterJobHandler("tv_artwork_download", s.handleTVArtworkDownloadJob)
	}
}
