package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/mediagrap/mediagrap/internal/auth"
	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/settings"
)

// LibraryService defines the subset of library methods needed by httpapi handlers.
type LibraryService interface {
	DeleteTVShow(context.Context, int64) error
	DeleteMediaItem(context.Context, int64) error
	MissingPaths(context.Context, int64, int64) (library.PathPage, error)
	QueueRelocation(context.Context, int64, string) (library.Job, error)
	ApplyRelocation(context.Context, int64, int64) (int64, error)
	Relocation(context.Context, int64) (library.Relocation, error)
	Allowed(path string) bool
	OpenTVJobRoot(path string) (*os.Root, error)
	ListSources(ctx context.Context) ([]library.Source, error)
	CreateSource(ctx context.Context, name, rootPath string) (library.Source, error)
	CreateSourceWithOptions(ctx context.Context, name, rootPath string, policy library.SourceDiscoveryPolicy) (library.Source, error)
	UpdateSourceDiscovery(ctx context.Context, sourceID int64, policy library.SourceDiscoveryPolicy) (library.Source, error)
	ListTVDiscovery(ctx context.Context, sourceID int64) ([]library.TVDiscoveryCandidate, error)
	ConfirmTVDiscovery(ctx context.Context, sourceID int64, mediaIDs []int64, assignment library.TVDiscoveryAssignment) error
	RevokeTVDiscovery(ctx context.Context, sourceID int64, mediaIDs []int64) error
	DeleteSource(ctx context.Context, id int64) error
	QueueScan(ctx context.Context, sourceID int64) (library.Job, error)
	ConfirmEmptyScan(ctx context.Context, jobID int64) (library.Job, error)
	UpdateSourcePolicy(ctx context.Context, sourceID int64, policy library.SourcePolicy) (library.Source, error)
	ListJobs(ctx context.Context) ([]library.Job, error)
	ActiveScans(ctx context.Context, after int64) ([]library.Job, error)
	Job(ctx context.Context, id int64) (library.Job, error)
	PreviewRenamePlan(ctx context.Context, mediaID int64, pattern string) (library.RenamePlan, error)
	PreviewTVRenamePlan(ctx context.Context, showID int64, seasonNumber *int, episodeID *int64, pattern string) (library.RenamePlan, error)
	GetRenamePlan(ctx context.Context, planID string) (library.RenamePlan, error)
	RetryRenameIndex(ctx context.Context, planID string) (library.RenamePlan, error)
	QueuePayload(ctx context.Context, kind string, sourceID *int64, payload []byte) (library.Job, error)
	CancelJob(ctx context.Context, id int64) (library.Job, error)
	RetryJob(ctx context.Context, id int64) (library.Job, error)
	JobEventsAfter(ctx context.Context, cursor int64, limit int) ([]library.JobEvent, error)
	LatestJobEventID(ctx context.Context) (int64, error)
	ListScanWorkItems(ctx context.Context, filters library.ScanWorkFilters) (library.ScanWorkPage, error)
	GetScanWorkItem(ctx context.Context, id int64) (library.ScanWorkItem, error)
	ScanWorkSummary(ctx context.Context, filters library.ScanWorkFilters) (library.ScanWorkSummary, error)
	UpdateScanWorkItem(ctx context.Context, id int64, status string) (library.ScanWorkItem, error)
	ListMedia(ctx context.Context, query string, page, pageSize int, options ...library.CatalogOptions) (library.Page, error)
	LocateMedia(ctx context.Context, id int64) (library.MediaLocation, error)
	InspectMedia(ctx context.Context, id int64) (library.MediaInspection, error)
	GetMediaVersionGroup(ctx context.Context, id int64, filter *library.MediaVersionFilter) (library.MediaVersionGroup, error)
	ListMediaVersionFilters(ctx context.Context, userID int64) ([]library.MediaVersionFilter, error)
	GetMediaVersionFilter(ctx context.Context, userID, filterID int64) (library.MediaVersionFilter, error)
	SaveMediaVersionFilter(ctx context.Context, userID int64, filter library.MediaVersionFilter) (library.MediaVersionFilter, error)
	DeleteMediaVersionFilter(ctx context.Context, userID, filterID int64) error
	PreviewNaming(ctx context.Context, id int64, pattern string, values library.NamingValues) (library.NamingPreview, error)
	MetadataSearchHint(item library.MediaItem) (string, *int, string)
	ListTVShows(ctx context.Context, query string) ([]library.TVShow, error)
	TVShow(ctx context.Context, id int64) (library.TVShowDetail, error)
}

// MetadataService defines the subset of metadata methods needed by httpapi handlers.
type MetadataService interface {
	SetNFODirectory(func(string) (*os.Root, error))
	ReadMovieNFO(string) (string, []byte, bool, error)
	ReadTVNFO(string) ([]byte, bool, error)
	ConfigureTMDb(apiKey, language, proxy string) error
	ConfigureFanart(apiKey, language, proxy string) error
	ConfigureProviders(apiKey, fanartAPIKey, fanartPersonalAPIKey, language, fallbackLanguage, proxy, noProxy string) error
	TestConnection(ctx context.Context, target string) metadata.ConnectionTest
	Search(ctx context.Context, query string, year *int) ([]metadata.Candidate, error)
	Select(ctx context.Context, itemID int64, providerID string) (metadata.Record, error)
	Record(ctx context.Context, itemID int64) (metadata.Record, error)
	Save(ctx context.Context, record metadata.Record) (metadata.Record, error)
	SelectAndWrite(ctx context.Context, itemID int64, providerID, mediaPath string, writable bool, allowed func(string) bool) (metadata.MovieSelection, error)
	Preview(ctx context.Context, record metadata.Record, mediaPath string, writable bool) (metadata.WritePlan, error)
	Plan(ctx context.Context, id string) (metadata.WritePlan, error)
	ApplyBrowserPlan(ctx context.Context, id string, allowed func(string) bool, resolveTV func(context.Context, metadata.TVEdit) (metadata.TVNFOInput, error)) (metadata.WritePlan, error)
	RetryWritePlanIndex(ctx context.Context, id string) (metadata.WritePlan, error)
	PreviewArtwork(ctx context.Context, record metadata.Record, mediaPath string, writable bool) (metadata.ArtworkPlan, error)
	ArtworkPlan(ctx context.Context, id string) (metadata.ArtworkPlan, error)
	ApplyArtwork(ctx context.Context, id string, allowed func(string) bool) (metadata.ArtworkPlan, error)
	RetryArtworkIndex(ctx context.Context, id string) (metadata.ArtworkPlan, error)
	ArtworkCandidates(ctx context.Context, itemID int64) ([]metadata.ArtworkCandidate, error)
	CachedArtworkCandidates(ctx context.Context, itemID int64) ([]metadata.ArtworkCandidate, error)
	OpenArtworkPreview(ctx context.Context, itemID int64, candidateID string) (metadata.ArtworkPreview, error)
	PreviewArtworkSelection(ctx context.Context, itemID int64, selections []metadata.ArtworkSelection, mediaPath string, writable bool) (metadata.ArtworkPlan, error)
	QueueArtwork(ctx context.Context, id string, allowed func(string) bool) (metadata.ArtworkPlan, error)
	TVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int) ([]metadata.TVArtworkCandidate, error)
	CachedTVArtworkCandidates(ctx context.Context, showID int64, scope string, seasonNumber *int) ([]metadata.TVArtworkCandidate, error)
	OpenTVArtworkPreview(ctx context.Context, showID int64, candidateID string) (metadata.ArtworkPreview, error)
	PreviewTVArtworkSelection(ctx context.Context, showID int64, scope string, seasonNumber *int, selections []metadata.TVArtworkSelection, showDirectory string, writable bool) (metadata.TVArtworkPlan, error)
	TVArtworkPlan(ctx context.Context, id string) (metadata.TVArtworkPlan, error)
	QueueTVArtwork(ctx context.Context, id string, allowed func(string) bool) (metadata.TVArtworkPlan, error)
	RetryTVArtworkIndex(ctx context.Context, id string) (metadata.TVArtworkPlan, error)
	SearchTV(ctx context.Context, query string, year *int) ([]metadata.Candidate, error)
	CompareTVCandidates(ctx context.Context, showID int64, query string, year *int) (metadata.TVCandidateComparison, error)
	TVRecord(ctx context.Context, showID int64) (metadata.TVRecord, error)
	TVTracking(ctx context.Context, showID int64) (metadata.TVTrackingSummary, error)
	RefreshTVTracking(ctx context.Context, showID int64) (metadata.TVTrackingSummary, error)
	SaveTVEdit(ctx context.Context, edit metadata.TVEdit, input metadata.TVNFOInput, saveLibraryOnly bool) error
	SaveTV(ctx context.Context, record metadata.TVRecord) (metadata.TVRecord, error)
	SelectTVAndWrite(ctx context.Context, showID int64, providerID string, seasons []int, inputs []metadata.TVNFOInput, writable bool, allowed func(string) bool) (metadata.TVSelection, error)
	ScrapeTVSeasonAndWrite(ctx context.Context, showID int64, seasonNumber int, inputs []metadata.TVNFOInput, writable bool, allowed func(string) bool) (metadata.TVSelection, error)
	ScrapeTVEpisodeAndWrite(ctx context.Context, showID int64, seasonNumber, episodeNumber int, input metadata.TVNFOInput, writable bool, allowed func(string) bool) (metadata.TVSelection, error)
	PreviewTVEdit(ctx context.Context, edit metadata.TVEdit, input metadata.TVNFOInput) ([]metadata.WritePlan, error)
	ReadExistingNFO(mediaPath string, itemID int64) (metadata.Record, bool, error)
	ReadExistingTVNFO(record metadata.TVRecord, inputs []metadata.TVNFOInput) (metadata.TVRecord, bool, []metadata.TVNFOWarning)
	HydrateExistingNFO(ctx context.Context, itemID int64, mediaPath string) error
}

// SettingsService defines the subset of settings methods needed by httpapi handlers.
type SettingsService interface {
	View(ctx context.Context, userID ...int64) (settings.View, error)
	Update(ctx context.Context, update settings.Update, userID ...int64) (settings.Snapshot, error)
	Current(ctx context.Context) (settings.Snapshot, error)
}

// AuthService defines the subset of authentication methods needed by httpapi handlers.
type AuthService interface {
	NeedsSetup(ctx context.Context) (bool, error)
	BootstrapRequired(ctx context.Context) (bool, error)
	Setup(ctx context.Context, username, password string, bootstrapToken ...string) (*auth.Session, error)
	Login(ctx context.Context, username, password string) (*auth.Session, error)
	Logout(ctx context.Context, token string) error
	ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword, currentSessionID string) error
	Authenticate(ctx context.Context, token string) (*auth.Session, error)
}

// Context keys
type contextKey string

const sessionContextKey contextKey = "mediagrap.session"

// sessionFromContext retrieves the authenticated session from the request context.
func sessionFromContext(ctx context.Context) (*auth.Session, bool) {
	session, ok := ctx.Value(sessionContextKey).(*auth.Session)
	return session, ok && session != nil
}

// requireAuth wraps a handler ensuring a valid session cookie exists.
func (s *server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := s.requireSession(w, r, false)
		if !ok {
			return
		}
		ctx := context.WithValue(r.Context(), sessionContextKey, session)
		next(w, r.WithContext(ctx))
	}
}

// requireAuthCSRF wraps a handler ensuring a valid session and valid X-CSRF-Token header.
func (s *server) requireAuthCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := s.requireSession(w, r, true)
		if !ok {
			return
		}
		ctx := context.WithValue(r.Context(), sessionContextKey, session)
		next(w, r.WithContext(ctx))
	}
}

// loggingMiddleware provides structured HTTP access logging.
func loggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &statusResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(wrapped, r)
		duration := time.Since(start)

		if !isStaticAssetPath(r.URL.Path) {
			logger.Debug("HTTP request completed",
				"method", r.Method,
				"path", r.URL.Path,
				"status", wrapped.statusCode,
				"duration_ms", duration.Milliseconds(),
			)
		}
	})
}

type statusResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *statusResponseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func isStaticAssetPath(path string) bool {
	return path == "/" ||
		path == "/favicon.ico" ||
		len(path) > 8 && path[:8] == "/assets/"
}
