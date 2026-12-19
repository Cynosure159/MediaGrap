package httpapi_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mediagrap/mediagrap/internal/auth"
)

type eventStream struct {
	cancel context.CancelFunc
	lines  chan string
}

func openEventStream(t *testing.T, server *httptest.Server, path string, headers map[string]string, sessionToken string) (*http.Response, *eventStream) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sessionToken})
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stream := &eventStream{cancel: cancel, lines: make(chan string, 128)}
	go func() {
		defer close(stream.lines)
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			stream.lines <- scanner.Text()
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = resp.Body.Close()
	})
	return resp, stream
}

func (s *eventStream) nextLine(t *testing.T, timeout time.Duration) string {
	t.Helper()
	select {
	case line, ok := <-s.lines:
		if !ok {
			t.Fatal("event stream closed unexpectedly")
		}
		return line
	case <-time.After(timeout):
		t.Fatal("timed out waiting for event stream line")
	}
	return ""
}

func (s *eventStream) expectConnected(t *testing.T) {
	t.Helper()
	if line := s.nextLine(t, 2*time.Second); line != ": connected" {
		t.Fatalf("expected initial connected comment, got %q", line)
	}
	if line := s.nextLine(t, time.Second); line != "" {
		t.Fatalf("expected blank line after connected comment, got %q", line)
	}
}

func (s *eventStream) nextEventID(t *testing.T, timeout time.Duration) string {
	t.Helper()
	deadline := time.After(timeout)
	var id string
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				t.Fatal("event stream closed unexpectedly")
			}
			if strings.HasPrefix(line, "id: ") {
				id = strings.TrimPrefix(line, "id: ")
			}
			if line == "" && id != "" {
				return id
			}
		case <-deadline:
			t.Fatalf("timed out waiting for event id (last id %q)", id)
		}
	}
}

func seedJobEvents(t *testing.T, tc *testContext) {
	t.Helper()
	if _, err := tc.db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(1,'scan','running','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.db.Exec(`INSERT INTO job_events(id,job_id,state,message) VALUES(1,1,'running','one'),(2,1,'running','two')`); err != nil {
		t.Fatal(err)
	}
}

func TestStreamJobEventsDefaultsToLatestCursor(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	seedJobEvents(t, tc)
	server := httptest.NewServer(tc.server)
	t.Cleanup(server.Close)

	resp, stream := openEventStream(t, server, "/api/v1/jobs/events", nil, tc.session.Token)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected stream response: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	stream.expectConnected(t)

	if _, err := tc.db.Exec(`INSERT INTO job_events(id,job_id,state,message) VALUES(3,1,'running','three')`); err != nil {
		t.Fatal(err)
	}
	if id := stream.nextEventID(t, 3*time.Second); id != "3" {
		t.Fatalf("expected only new event id 3, got %q", id)
	}
}

func TestStreamJobEventsHonorsExplicitCursorZero(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	seedJobEvents(t, tc)
	server := httptest.NewServer(tc.server)
	t.Cleanup(server.Close)

	_, stream := openEventStream(t, server, "/api/v1/jobs/events?cursor=0", nil, tc.session.Token)
	stream.expectConnected(t)
	if id := stream.nextEventID(t, 2*time.Second); id != "1" {
		t.Fatalf("expected historical event id 1, got %q", id)
	}
	if id := stream.nextEventID(t, 2*time.Second); id != "2" {
		t.Fatalf("expected historical event id 2, got %q", id)
	}
}

func TestStreamJobEventsHonorsLastEventIDHeader(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	seedJobEvents(t, tc)
	server := httptest.NewServer(tc.server)
	t.Cleanup(server.Close)

	_, stream := openEventStream(t, server, "/api/v1/jobs/events", map[string]string{"Last-Event-ID": "1"}, tc.session.Token)
	stream.expectConnected(t)
	if id := stream.nextEventID(t, 2*time.Second); id != "2" {
		t.Fatalf("expected event id 2 after Last-Event-ID 1, got %q", id)
	}
}

func TestStreamJobEventsFlushesConnectedCommentImmediately(t *testing.T) {
	tc := setupTestContext(t)
	tc.createAdminSession(t)
	server := httptest.NewServer(tc.server)
	t.Cleanup(server.Close)

	// No events exist; headers and the initial comment must still arrive
	// promptly rather than waiting for the 15s keep-alive interval.
	_, stream := openEventStream(t, server, "/api/v1/jobs/events", nil, tc.session.Token)
	stream.expectConnected(t)
}
