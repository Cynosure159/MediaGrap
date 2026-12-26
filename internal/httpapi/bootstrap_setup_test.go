package httpapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/auth"
	"github.com/mediagrap/mediagrap/internal/httpapi"
	"github.com/mediagrap/mediagrap/internal/library"
	"github.com/mediagrap/mediagrap/internal/metadata"
	"github.com/mediagrap/mediagrap/internal/settings"
)

func TestSetupRequiresAndConsumesOneTimeCredential(t *testing.T) {
	db := testDatabase(t)
	root := t.TempDir()
	tokenPath := filepath.Join(t.TempDir(), "setup-token")
	authService := auth.NewService(db, tokenPath)
	if _, err := authService.EnsureSetupToken(t.Context()); err != nil {
		t.Fatal(err)
	}
	token, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	server := httpapi.NewServer(slog.Default(), db, httpapi.BuildInfo{Version: "test"}, authService, library.NewService(db, []string{root}), metadata.NewService(db, nil), settings.NewService(db, settings.Defaults{MediaRoots: []string{root}}))
	statusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/setup/status", nil)
	statusResponse := httptest.NewRecorder()
	server.ServeHTTP(statusResponse, statusRequest)
	var status struct {
		NeedsSetup        bool `json:"needsSetup"`
		BootstrapRequired bool `json:"bootstrapRequired"`
	}
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &status); err != nil || !status.NeedsSetup || !status.BootstrapRequired {
		t.Fatalf("unexpected setup status: %s %v", statusResponse.Body.String(), err)
	}
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "adminpassword123"})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("setup without token status=%d body=%s", response.Code, response.Body.String())
	}
	body, _ = json.Marshal(map[string]string{"username": "admin", "password": "adminpassword123", "bootstrapToken": string(token)})
	request = httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("setup with token status=%d body=%s", response.Code, response.Body.String())
	}
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("setup token still exists: %v", err)
	}
}
