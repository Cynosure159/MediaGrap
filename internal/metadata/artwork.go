package metadata

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/artwork"
	"github.com/mediagrap/mediagrap/internal/files"
	"github.com/mediagrap/mediagrap/internal/jobs"
)

type ArtworkAsset struct {
	Kind            string `json:"kind"`
	CandidateID     string `json:"candidateId,omitempty"`
	Provider        string `json:"provider,omitempty"`
	ProviderAssetID string `json:"providerAssetId,omitempty"`
	SourceURL       string `json:"sourceUrl"`
	PreviewURL      string `json:"previewUrl,omitempty"`
	Language        string `json:"language,omitempty"`
	Likes           int    `json:"likes,omitempty"`
	Width           int    `json:"width,omitempty"`
	Height          int    `json:"height,omitempty"`
	MimeType        string `json:"mimeType,omitempty"`
	TargetPath      string `json:"targetPath"`
	Conflict        bool   `json:"conflict"`
	WillReplace     bool   `json:"willReplace"`
}
type ArtworkPlan struct {
	ID          string         `json:"id"`
	MediaItemID int64          `json:"mediaItemId"`
	State       string         `json:"state"`
	CreatedAt   string         `json:"createdAt"`
	IndexState  string         `json:"indexState,omitempty"`
	IndexError  string         `json:"indexError,omitempty"`
	Assets      []ArtworkAsset `json:"assets"`
}
type ArtworkCandidate struct {
	ID              string `json:"id"`
	MediaItemID     int64  `json:"mediaItemId"`
	Provider        string `json:"provider"`
	ProviderAssetID string `json:"providerAssetId"`
	Kind            string `json:"kind"`
	SourceURL       string `json:"sourceUrl"`
	PreviewURL      string `json:"previewUrl"`
	Language        string `json:"language"`
	Likes           int    `json:"likes"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	MimeType        string `json:"mimeType"`
}
type ArtworkSelection struct {
	Kind        string `json:"kind"`
	CandidateID string `json:"candidateId"`
}

type ArtworkPreview struct {
	Body          io.ReadCloser
	ContentType   string
	ContentLength int64
}

// PreviewArtwork persists a reviewable plan for the selected TMDb poster and
// fanart. It deliberately does not contact the network or write any file.
func (s *Service) PreviewArtwork(ctx context.Context, record Record, mediaPath string, writable bool) (ArtworkPlan, error) {
	if !writable || s.sourceWriteBlocked(ctx, record.MediaItemID) {
		return ArtworkPlan{}, errors.New("the media source is read-only")
	}
	for _, item := range []struct{ kind, source string }{{"poster", record.PosterURL}, {"fanart", record.BackdropURL}} {
		if strings.TrimSpace(item.source) != "" {
			if err := validateTMDbImageURL(item.source); err != nil {
				return ArtworkPlan{}, fmt.Errorf("%s image: %w", item.kind, err)
			}
		}
	}
	if record.PosterURL == "" && record.BackdropURL == "" {
		return ArtworkPlan{}, errors.New("select metadata with artwork before creating download plans")
	}
	directory := filepath.Dir(mediaPath)
	assets := make([]ArtworkAsset, 0, 2)
	if record.PosterURL != "" {
		target := filepath.Join(directory, "poster.jpg")
		willReplace, conflict, err := files.ValidateTarget(target)
		if err != nil {
			return ArtworkPlan{}, err
		}
		assets = append(assets, ArtworkAsset{Kind: "poster", SourceURL: record.PosterURL, TargetPath: target, Conflict: conflict, WillReplace: willReplace})
	}
	if record.BackdropURL != "" {
		target := filepath.Join(directory, "fanart.jpg")
		willReplace, conflict, err := files.ValidateTarget(target)
		if err != nil {
			return ArtworkPlan{}, err
		}
		assets = append(assets, ArtworkAsset{Kind: "fanart", SourceURL: record.BackdropURL, TargetPath: target, Conflict: conflict, WillReplace: willReplace})
	}
	plan := ArtworkPlan{ID: uuid.NewString(), MediaItemID: record.MediaItemID, State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339), Assets: assets}
	if err := s.repo.SaveArtworkPlan(ctx, plan); err != nil {
		return ArtworkPlan{}, err
	}
	_ = s.repo.InsertAuditEntry(ctx, "artwork.preview", plan.MediaItemID, filepath.Dir(mediaPath), "Artwork download plan created")
	s.logger.Info("Artwork download plan created", "media_item_id", plan.MediaItemID, "asset_count", len(plan.Assets))
	return plan, nil
}

func (s *Service) ArtworkPlan(ctx context.Context, id string) (ArtworkPlan, error) {
	return s.repo.GetArtworkPlan(ctx, id)
}

// ArtworkCandidates refreshes the persisted Fanart.tv candidate catalog for a
// matched movie. The HTTP layer only receives normalized candidates, never a
// provider response payload.
func (s *Service) ArtworkCandidates(ctx context.Context, itemID int64) ([]ArtworkCandidate, error) {
	record, err := s.Record(ctx, itemID)
	if err != nil {
		return nil, err
	}
	// NFO hydration stores the explicitly typed TMDb uniqueid in ProviderID,
	// while retaining "nfo" provenance. It does not require a second scrape.
	tmdbID := strings.TrimSpace(record.ProviderID)
	numericID, parseErr := strconv.ParseInt(tmdbID, 10, 64)
	if (record.Provider != "tmdb" && record.Provider != "nfo") || parseErr != nil || numericID <= 0 || strings.ContainsAny(tmdbID, "+-") {
		return nil, errors.New("a valid TMDb movie ID is required; match the movie or import an NFO with a TMDb ID")
	}
	if s.fanart == nil {
		return nil, errors.New("Fanart.tv provider is unavailable")
	}
	assets, err := s.fanart.Movie(ctx, tmdbID)
	if err != nil {
		return nil, err
	}
	candidates := make([]ArtworkCandidate, 0, len(assets))
	for _, asset := range assets {
		if strings.TrimSpace(asset.ID) == "" || strings.TrimSpace(asset.URL) == "" {
			continue
		}
		previewURL, err := artwork.FanartPreviewURL(asset.URL)
		if err != nil {
			continue
		}
		candidates = append(candidates, ArtworkCandidate{
			ID: fmt.Sprintf("fanart:%d:%s:%s", itemID, asset.Kind, asset.ID), MediaItemID: itemID,
			Provider: "fanart.tv", ProviderAssetID: asset.ID, Kind: asset.Kind, SourceURL: asset.URL,
			PreviewURL: previewURL, Language: asset.Lang, Likes: asset.Likes,
			Width: asset.Width, Height: asset.Height, MimeType: imageMIME(asset.URL),
		})
	}
	if err := s.repo.ReplaceArtworkCandidates(ctx, itemID, "fanart.tv", candidates); err != nil {
		return nil, err
	}
	return s.repo.ListArtworkCandidates(ctx, itemID)
}

func (s *Service) CachedArtworkCandidates(ctx context.Context, itemID int64) ([]ArtworkCandidate, error) {
	return s.repo.ListArtworkCandidates(ctx, itemID)
}

// OpenArtworkPreview resolves a persisted candidate and opens its reduced
// preview through the configured server-side HTTP client. Callers must close
// Body; the candidate ID is the only client-controlled lookup value.
func (s *Service) OpenArtworkPreview(ctx context.Context, itemID int64, candidateID string) (ArtworkPreview, error) {
	candidate, err := s.repo.GetArtworkCandidate(ctx, candidateID)
	if err != nil || candidate.MediaItemID != itemID {
		return ArtworkPreview{}, errors.New("artwork candidate not found")
	}
	return s.openArtworkPreview(ctx, candidate.Provider, candidate.PreviewURL)
}

func (s *Service) openArtworkPreview(ctx context.Context, provider, previewURL string) (ArtworkPreview, error) {
	if err := validateArtworkSource(provider, previewURL); err != nil {
		return ArtworkPreview{}, err
	}
	s.artworkMu.RLock()
	client := s.artworkClient
	s.artworkMu.RUnlock()
	if client == nil {
		return ArtworkPreview{}, errors.New("artwork client is unavailable")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, previewURL, nil)
	if err != nil {
		return ArtworkPreview{}, errors.New("create artwork preview request")
	}
	response, err := client.Do(request)
	if err != nil {
		return ArtworkPreview{}, errors.New("download artwork preview request failed")
	}
	if response.Request != nil && response.Request.URL.String() != request.URL.String() {
		response.Body.Close()
		return ArtworkPreview{}, errors.New("artwork preview redirect is not allowed")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		response.Body.Close()
		return ArtworkPreview{}, fmt.Errorf("artwork preview provider returned HTTP %d", response.StatusCode)
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || (contentType != "image/jpeg" && contentType != "image/png") {
		response.Body.Close()
		return ArtworkPreview{}, errors.New("artwork preview provider did not return a JPEG or PNG image")
	}
	if response.ContentLength > artwork.MaxArtworkBytes {
		response.Body.Close()
		return ArtworkPreview{}, errors.New("artwork preview exceeds the 25 MiB safety limit")
	}
	reader := bufio.NewReader(io.LimitReader(response.Body, artwork.MaxArtworkBytes+1))
	header, err := reader.Peek(3)
	validJPEG := err == nil && len(header) == 3 && header[0] == 0xff && header[1] == 0xd8 && header[2] == 0xff
	validPNG := false
	if contentType == "image/png" {
		pngHeader, pngErr := reader.Peek(8)
		validPNG = pngErr == nil && string(pngHeader) == "\x89PNG\r\n\x1a\n"
	}
	if (contentType == "image/jpeg" && !validJPEG) || (contentType == "image/png" && !validPNG) {
		response.Body.Close()
		return ArtworkPreview{}, errors.New("artwork preview provider returned an invalid image")
	}
	return ArtworkPreview{Body: structReadCloser{Reader: reader, closer: response.Body}, ContentType: contentType, ContentLength: response.ContentLength}, nil
}

type structReadCloser struct {
	io.Reader
	closer io.Closer
}

func (r structReadCloser) Close() error { return r.closer.Close() }

func (s *Service) PreviewArtworkSelection(ctx context.Context, itemID int64, selections []ArtworkSelection, mediaPath string, writable bool) (ArtworkPlan, error) {
	if !writable || s.sourceWriteBlocked(ctx, itemID) {
		return ArtworkPlan{}, errors.New("the media source is read-only")
	}
	if len(selections) == 0 {
		return ArtworkPlan{}, errors.New("select at least one artwork candidate")
	}
	assets := make([]ArtworkAsset, 0, len(selections))
	seenKinds := make(map[string]struct{}, len(selections))
	directory := filepath.Dir(mediaPath)
	for _, selection := range selections {
		if !supportedArtworkKind(selection.Kind) {
			return ArtworkPlan{}, fmt.Errorf("unsupported artwork kind %q", selection.Kind)
		}
		if _, ok := seenKinds[selection.Kind]; ok {
			return ArtworkPlan{}, fmt.Errorf("multiple candidates selected for %s", selection.Kind)
		}
		seenKinds[selection.Kind] = struct{}{}
		candidate, err := s.repo.GetArtworkCandidate(ctx, selection.CandidateID)
		if err != nil || candidate.MediaItemID != itemID || candidate.Kind != selection.Kind {
			return ArtworkPlan{}, fmt.Errorf("artwork candidate %q is not available for this movie", selection.CandidateID)
		}
		if err := validateArtworkSource(candidate.Provider, candidate.SourceURL); err != nil {
			return ArtworkPlan{}, fmt.Errorf("%s image: %w", candidate.Kind, err)
		}
		extension := ".jpg"
		if candidate.MimeType == "image/png" {
			extension = ".png"
		}
		target := filepath.Join(directory, candidate.Kind+extension)
		willReplace, conflict, err := files.ValidateTarget(target)
		if err != nil {
			return ArtworkPlan{}, err
		}
		assets = append(assets, ArtworkAsset{Kind: candidate.Kind, CandidateID: candidate.ID, Provider: candidate.Provider, ProviderAssetID: candidate.ProviderAssetID, SourceURL: candidate.SourceURL, PreviewURL: candidate.PreviewURL, Language: candidate.Language, Likes: candidate.Likes, Width: candidate.Width, Height: candidate.Height, MimeType: candidate.MimeType, TargetPath: target, Conflict: conflict, WillReplace: willReplace})
	}
	plan := ArtworkPlan{ID: uuid.NewString(), MediaItemID: itemID, State: "previewed", CreatedAt: time.Now().UTC().Format(time.RFC3339), Assets: assets}
	if err := s.repo.SaveArtworkPlan(ctx, plan); err != nil {
		return ArtworkPlan{}, err
	}
	_ = s.repo.InsertAuditEntry(ctx, "artwork.preview", itemID, directory, "Fanart.tv artwork selection plan created")
	return plan, nil
}

func (s *Service) QueueArtwork(ctx context.Context, id string, allowed func(string) bool) (ArtworkPlan, error) {
	if s.jobQueue == nil {
		return ArtworkPlan{}, errors.New("artwork job service is unavailable")
	}
	plan, err := s.ArtworkPlan(ctx, id)
	if err != nil {
		return ArtworkPlan{}, err
	}
	if plan.State != "previewed" {
		return ArtworkPlan{}, errors.New("artwork plan is no longer pending")
	}
	if s.sourceWriteBlocked(ctx, plan.MediaItemID) {
		return ArtworkPlan{}, errors.New("the media source is read-only")
	}
	for _, asset := range plan.Assets {
		if err := files.CheckAllowed(asset.TargetPath, allowed); err != nil {
			return ArtworkPlan{}, errors.New("artwork target is outside configured media roots")
		}
		if asset.Conflict {
			_ = s.repo.UpdateArtworkPlanState(ctx, id, "conflicted")
			return ArtworkPlan{}, fmt.Errorf("%s target is not a regular file and cannot be replaced", asset.Kind)
		}
	}
	payload, _ := json.Marshal(map[string]string{"planId": id})
	if _, err := s.jobQueue.QueuePayload(ctx, "artwork_download", nil, payload); err != nil {
		return ArtworkPlan{}, err
	}
	if err := s.repo.UpdateArtworkPlanState(ctx, id, "queued"); err != nil {
		return ArtworkPlan{}, err
	}
	return s.ArtworkPlan(ctx, id)
}

func (s *Service) ApplyArtwork(ctx context.Context, id string, allowed func(string) bool) (ArtworkPlan, error) {
	plan, err := s.ArtworkPlan(ctx, id)
	if err != nil {
		return ArtworkPlan{}, err
	}
	if plan.State != "previewed" {
		return ArtworkPlan{}, errors.New("artwork plan is no longer pending")
	}
	if s.sourceWriteBlocked(ctx, plan.MediaItemID) {
		return ArtworkPlan{}, errors.New("the media source is read-only")
	}
	for _, asset := range plan.Assets {
		if err := files.CheckAllowed(asset.TargetPath, allowed); err != nil {
			return ArtworkPlan{}, errors.New("artwork target is outside configured media roots")
		}
		if asset.Conflict {
			_ = s.repo.UpdateArtworkPlanState(ctx, id, "conflicted")
			return ArtworkPlan{}, fmt.Errorf("%s target is not a regular file and cannot be replaced", asset.Kind)
		}
		if err := validateArtworkSource(asset.Provider, asset.SourceURL); err != nil {
			return ArtworkPlan{}, fmt.Errorf("%s image: %w", asset.Kind, err)
		}
	}
	return s.applyArtworkFiles(ctx, plan, func(int, string) {})
}

// RetryArtworkIndex repairs catalog sidecar rows after a successful image
// publication. It never downloads or replaces the image again.
func (s *Service) RetryArtworkIndex(ctx context.Context, id string) (ArtworkPlan, error) {
	plan, err := s.ArtworkPlan(ctx, id)
	if err != nil {
		return ArtworkPlan{}, err
	}
	if plan.State != "applied" {
		return plan, errors.New("the artwork must be written before its index can be retried")
	}
	for _, asset := range plan.Assets {
		if err := s.refreshSidecarIndex(ctx, plan.MediaItemID, asset.TargetPath, "image"); err != nil {
			plan.IndexState, plan.IndexError = "pending", err.Error()
			_ = s.repo.SetArtworkPlanIndexState(ctx, plan.ID, plan.IndexState, plan.IndexError)
			return plan, err
		}
	}
	plan.IndexState, plan.IndexError = "updated", ""
	if err := s.repo.SetArtworkPlanIndexState(ctx, plan.ID, plan.IndexState, ""); err != nil {
		return plan, err
	}
	return plan, nil
}

func (s *Service) handleArtworkDownloadJob(ctx context.Context, job jobs.Job, updateProgress func(int, string)) error {
	var payload struct {
		PlanID string `json:"planId"`
	}
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil || payload.PlanID == "" {
		return errors.New("artwork job payload is invalid")
	}
	plan, err := s.ArtworkPlan(ctx, payload.PlanID)
	if err != nil {
		return err
	}
	if plan.State != "queued" && plan.State != "running" {
		return errors.New("artwork plan is not queued")
	}
	if s.sourceWriteBlocked(ctx, plan.MediaItemID) {
		return errors.New("the media source is read-only")
	}
	if err := s.repo.UpdateArtworkPlanState(ctx, plan.ID, "running"); err != nil {
		return err
	}
	_, err = s.applyArtworkFiles(ctx, plan, updateProgress)
	if err != nil && job.RetryCount < job.MaxRetries && !errors.Is(err, context.Canceled) {
		if current, getErr := s.ArtworkPlan(ctx, plan.ID); getErr == nil && current.State == "failed" {
			_ = s.repo.UpdateArtworkPlanState(ctx, plan.ID, "queued")
		}
	}
	return err
}

func (s *Service) sourceWriteBlocked(ctx context.Context, mediaID int64) bool {
	if s.db == nil {
		return false
	}
	var blocked int
	err := s.db.QueryRowContext(ctx, `SELECT s.write_blocked FROM media_items m JOIN sources s ON s.id=m.source_id WHERE m.id=?`, mediaID).Scan(&blocked)
	return err != nil || blocked != 0
}

func (s *Service) applyArtworkFiles(ctx context.Context, plan ArtworkPlan, updateProgress func(int, string)) (ArtworkPlan, error) {
	if s.sourceWriteBlocked(ctx, plan.MediaItemID) {
		return ArtworkPlan{}, errors.New("the media source is read-only")
	}
	release, lockErr := files.LockMutation(ctx)
	if lockErr != nil {
		return ArtworkPlan{}, lockErr
	}
	defer release()
	lockValue, _ := s.artworkLocks.LoadOrStore(plan.MediaItemID, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	s.logger.Info("Artwork download started", "media_item_id", plan.MediaItemID, "asset_count", len(plan.Assets))
	temps := make([]string, 0, len(plan.Assets))
	defer func() {
		for _, temp := range temps {
			_ = os.Remove(temp)
		}
	}()
	s.artworkMu.RLock()
	client := s.artworkClient
	s.artworkMu.RUnlock()
	indexPending := false
	indexError := ""
	for index, asset := range plan.Assets {
		updateProgress(index, "Downloading "+asset.Kind)
		temp, downloadErr := downloadArtwork(ctx, client, asset)
		if downloadErr != nil {
			_ = s.repo.UpdateArtworkPlanState(ctx, plan.ID, "failed")
			s.logger.Warn("Artwork download failed", "media_item_id", plan.MediaItemID, "asset_kind", asset.Kind, "error", downloadErr)
			return ArtworkPlan{}, downloadErr
		}
		temps = append(temps, temp)
	}
	for index, asset := range plan.Assets {
		willReplace, conflict, inspectErr := files.ValidateTarget(asset.TargetPath)
		if inspectErr != nil || conflict {
			_ = s.repo.UpdateArtworkPlanState(ctx, plan.ID, "conflicted")
			return ArtworkPlan{}, fmt.Errorf("%s target changed and cannot be replaced", asset.Kind)
		}
		if err := os.Rename(temps[index], asset.TargetPath); err != nil {
			_ = s.repo.UpdateArtworkPlanState(ctx, plan.ID, "failed")
			return ArtworkPlan{}, fmt.Errorf("replace %s artwork: %w", asset.Kind, err)
		}
		if err := s.repo.SetArtworkAsset(ctx, asset, plan.MediaItemID); err != nil {
			return ArtworkPlan{}, err
		}
		if err := s.refreshSidecarIndex(ctx, plan.MediaItemID, asset.TargetPath, "image"); err != nil {
			indexPending = true
			indexError = err.Error()
			s.logger.Warn("Artwork index refresh pending", "media_item_id", plan.MediaItemID, "target_path", asset.TargetPath, "error", err)
		}
		_ = willReplace
		updateProgress(index+1, "Saved "+asset.Kind)
	}
	if err := s.repo.UpdateArtworkPlanState(ctx, plan.ID, "applied"); err != nil {
		return ArtworkPlan{}, err
	}
	if indexPending {
		plan.IndexState, plan.IndexError = "pending", indexError
	} else {
		plan.IndexState, plan.IndexError = "updated", ""
	}
	if err := s.repo.SetArtworkPlanIndexState(ctx, plan.ID, plan.IndexState, plan.IndexError); err != nil {
		s.logger.Warn("Artwork index state update failed", "plan_id", plan.ID, "media_item_id", plan.MediaItemID, "error", err)
	}
	for _, asset := range plan.Assets {
		detail := "Artwork created atomically"
		if asset.WillReplace {
			detail = "Existing artwork replaced atomically"
		}
		_ = s.repo.InsertAuditEntry(ctx, "artwork.apply", plan.MediaItemID, asset.TargetPath, detail)
	}
	s.logger.Info("Artwork download completed", "media_item_id", plan.MediaItemID, "asset_count", len(plan.Assets))
	return s.ArtworkPlan(ctx, plan.ID)
}

func downloadArtwork(ctx context.Context, client *http.Client, asset ArtworkAsset) (string, error) {
	return artwork.DownloadImage(ctx, client, asset.SourceURL, filepath.Dir(asset.TargetPath), asset.MimeType)
}

func validateTMDbImageURL(value string) error {
	return artwork.ValidateTMDbImageURL(value)
}

var artworkKinds = map[string]bool{"poster": true, "fanart": true, "clearlogo": true, "clearart": true, "discart": true, "banner": true, "landscape": true}

func supportedArtworkKind(kind string) bool { return artworkKinds[kind] }

func validateArtworkSource(provider, value string) error {
	if provider == "fanart.tv" {
		return artwork.ValidateFanartImageURL(value)
	}
	return artwork.ValidateTMDbImageURL(value)
}

func imageMIME(value string) string {
	if strings.HasSuffix(strings.ToLower(strings.Split(value, "?")[0]), ".png") {
		return "image/png"
	}
	return "image/jpeg"
}
