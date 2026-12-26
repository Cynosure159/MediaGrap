package metadata

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/providers/fanart"
)

type Service struct {
	db             *sql.DB
	repo           Repository
	openNFODir     func(string) (*os.Root, error)
	provider       Provider
	artworkMu      sync.RWMutex
	artworkClient  *http.Client
	artworkLocks   sync.Map
	fanart         *fanart.Client
	jobQueue       artworkJobQueue
	logger         *slog.Logger
	mediaRefresher interface {
		RefreshMediaItems(context.Context, []int64) error
		RefreshTVShow(context.Context, int64) error
	}
}

// SetMediaRefresher connects successful local writes to the user's optional
// media server. The refresher is deliberately best-effort and is called only
// after the local write result is persisted.
func (s *Service) SetMediaRefresher(refresher interface {
	RefreshMediaItems(context.Context, []int64) error
	RefreshTVShow(context.Context, int64) error
}) {
	s.mediaRefresher = refresher
}

func (s *Service) refreshMediaItem(ctx context.Context, id int64) {
	if s.mediaRefresher == nil || id < 1 {
		return
	}
	if err := s.mediaRefresher.RefreshMediaItems(ctx, []int64{id}); err != nil {
		s.logger.Warn("media server refresh failed after metadata write", "media_item_id", id, "error", err)
	}
}

func (s *Service) refreshTVShow(ctx context.Context, id int64) {
	if s.mediaRefresher == nil || id < 1 {
		return
	}
	if err := s.mediaRefresher.RefreshTVShow(ctx, id); err != nil {
		s.logger.Warn("media server refresh failed after TV write", "show_id", id, "error", err)
	}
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

// refreshSidecarIndex records a file that was just published without rescanning
// its directory. It uses the configured source root from the indexed item, so
// the refresh cannot create an out-of-root catalog path.
func (s *Service) refreshSidecarIndex(ctx context.Context, mediaID int64, targetPath, kind string) error {
	info, err := os.Lstat(targetPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("index target is not a regular file")
	}
	var root string
	if err := s.db.QueryRowContext(ctx, `SELECT s.root_path FROM media_items m JOIN sources s ON s.id=m.source_id WHERE m.id=?`, mediaID).Scan(&root); err != nil {
		return err
	}
	relative, err := filepath.Rel(root, targetPath)
	if err != nil || !filepath.IsLocal(relative) {
		return errors.New("index target is outside the media source")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO sidecar_assets(media_item_id,relative_path,kind,valid) VALUES(?,?,?,1)
		ON CONFLICT(media_item_id,relative_path) DO UPDATE SET kind=excluded.kind,valid=excluded.valid`, mediaID, filepath.ToSlash(relative), kind)
	return err
}

func (s *Service) setWritePlanIndexState(ctx context.Context, plan *WritePlan, state, detail string) {
	plan.IndexState, plan.IndexError = state, detail
	if err := s.repo.SetWritePlanIndexState(ctx, plan.ID, state, detail); err != nil {
		s.logger.Warn("NFO index state update failed", "plan_id", plan.ID, "media_item_id", plan.MediaItemID, "index_state", state, "error", err)
	}
}

// RetryWritePlanIndex repairs only the catalog row. The already-published NFO
// is never opened for writing again.
func (s *Service) RetryWritePlanIndex(ctx context.Context, id string) (WritePlan, error) {
	plan, err := s.Plan(ctx, id)
	if err != nil {
		return WritePlan{}, err
	}
	if plan.State != "applied" || !plan.NFOWritten {
		return plan, errors.New("the NFO must be written before its index can be retried")
	}
	if err := s.refreshSidecarIndex(ctx, plan.MediaItemID, plan.TargetPath, "nfo"); err != nil {
		s.setWritePlanIndexState(ctx, &plan, "pending", err.Error())
		return plan, err
	}
	s.setWritePlanIndexState(ctx, &plan, "updated", "")
	return plan, nil
}
