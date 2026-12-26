// Package jellyfin contains the small, user-configured Jellyfin integration.
// It reports successful filesystem changes to Jellyfin so its existing media
// catalog can refresh the affected paths. MediaGrap never uses this client for
// browsing or playback.
package jellyfin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var ErrInvalidConfiguration = errors.New("invalid Jellyfin configuration")

type Config struct {
	Enabled bool
	URL     string
	APIKey  string
}

type View struct {
	Enabled          bool   `json:"jellyfinEnabled"`
	URL              string `json:"jellyfinUrl"`
	APIKeyConfigured bool   `json:"jellyfinApiKeyConfigured"`
}

type mediaUpdate struct {
	Path       string `json:"Path"`
	UpdateType string `json:"UpdateType"`
}

type updateRequest struct {
	Updates []mediaUpdate `json:"Updates"`
}

type Service struct {
	db     *sql.DB
	logger *slog.Logger
	client *http.Client

	mu     sync.RWMutex
	config Config
}

func New(db *sql.DB, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:     db,
		logger: logger,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *Service) Configure(config Config) error {
	config.URL = strings.TrimRight(strings.TrimSpace(config.URL), "/")
	config.APIKey = strings.TrimSpace(config.APIKey)
	if config.Enabled {
		if config.URL == "" || config.APIKey == "" {
			return ErrInvalidConfiguration
		}
		parsed, err := url.Parse(config.URL)
		if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return ErrInvalidConfiguration
		}
	}
	s.mu.Lock()
	s.config = config
	s.mu.Unlock()
	return nil
}

func (s *Service) View() View {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return View{Enabled: s.config.Enabled, URL: s.config.URL, APIKeyConfigured: s.config.APIKey != ""}
}

// RefreshMediaItems reports the indexed video paths for the supplied items.
// A failed request is returned to the caller after bounded retries. Callers
// invoke it only after their local write has been durably recorded, so a
// notification failure cannot replay or roll back that write.
func (s *Service) RefreshMediaItems(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || s.db == nil {
		return nil
	}
	paths, err := s.mediaPaths(ctx, ids)
	if err != nil {
		return err
	}
	return s.RefreshPaths(ctx, paths)
}

// RefreshTVShow reports the show directory after a successful TV write.
func (s *Service) RefreshTVShow(ctx context.Context, showID int64) error {
	if showID < 1 || s.db == nil {
		return nil
	}
	var root, relative string
	if err := s.db.QueryRowContext(ctx, `SELECT src.root_path, sh.relative_path FROM tv_shows sh JOIN sources src ON src.id=sh.source_id WHERE sh.id=?`, showID).Scan(&root, &relative); err != nil {
		return err
	}
	return s.RefreshPaths(ctx, []string{filepath.Join(root, relative)})
}

func (s *Service) mediaPaths(ctx context.Context, ids []int64) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT src.root_path, m.relative_path FROM media_items m JOIN sources src ON src.id=m.source_id WHERE m.id IN (SELECT value FROM json_each(?)) AND m.missing=0 ORDER BY m.id`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for rows.Next() {
		var root, relative string
		if err := rows.Scan(&root, &relative); err != nil {
			return nil, err
		}
		path := filepath.Join(root, relative)
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

// RefreshPaths sends one idempotent path update request. Jellyfin's API treats
// repeated path notifications as refresh hints, and MediaGrap performs no file
// operation while retrying a failed request.
func (s *Service) RefreshPaths(ctx context.Context, paths []string) error {
	s.mu.RLock()
	config := s.config
	client := s.client
	s.mu.RUnlock()
	if !config.Enabled || len(paths) == 0 {
		return nil
	}
	updates := make([]mediaUpdate, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		path := filepath.Clean(strings.TrimSpace(raw))
		if path == "." || path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		updates = append(updates, mediaUpdate{Path: path, UpdateType: "Modified"})
	}
	if len(updates) == 0 {
		return nil
	}
	body, err := json.Marshal(updateRequest{Updates: updates})
	if err != nil {
		return err
	}
	endpoint := config.URL + "/Library/Media/Updated"
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return ErrInvalidConfiguration
		}
		req.Header.Set("Authorization", "MediaBrowser Token="+config.APIKey)
		req.Header.Set("X-MediaBrowser-Token", config.APIKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "MediaGrap-Jellyfin/1")
		started := time.Now()
		response, requestErr := client.Do(req)
		errorCode := ""
		if requestErr != nil {
			lastErr = errors.New("Jellyfin request failed")
			errorCode = "request_failed"
		} else {
			status := response.StatusCode
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
			response.Body.Close()
			if status >= 200 && status < 300 {
				s.logger.Info("Jellyfin media refresh completed", "path_count", len(updates), "http_status", status, "duration_ms", time.Since(started).Milliseconds())
				return nil
			}
			lastErr = fmt.Errorf("Jellyfin returned HTTP %d", status)
			errorCode = fmt.Sprintf("http_%d", status)
			if status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests {
				break
			}
		}
		s.logger.Warn("Jellyfin media refresh failed", "attempt", attempt, "path_count", len(updates), "error_code", errorCode)
		if attempt < 3 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
			}
		}
	}
	return lastErr
}

// SetHTTPClient is kept for local integration tests and does not affect the
// user-facing configuration.
func (s *Service) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	s.mu.Lock()
	s.client = client
	s.mu.Unlock()
}
