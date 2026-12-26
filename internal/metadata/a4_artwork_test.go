package metadata

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestMovieArtworkRefreshesSidecarIndex(t *testing.T) {
	ctx := t.Context()
	image := []byte{0xff, 0xd8, 0xff, 'j', 'p', 'e', 'g'}
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "image.tmdb.org" {
			t.Fatalf("unexpected image host %s", req.URL.Host)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader(image))}, nil
	})}
	s, media := movieLocksFixture(t, NewTMDb(nil, client, "test"))
	p, err := s.PreviewArtwork(ctx, Record{MediaItemID: 1, Title: "Movie", Provider: "tmdb", PosterURL: "https://image.tmdb.org/t/p/w500/poster.jpg"}, media, true)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(filepath.Dir(media), "poster.jpg")
	if _, err = os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("preview touched target: %v", err)
	}
	done, err := s.ApplyArtwork(ctx, p.ID, func(path string) bool { return path == name })
	if err != nil || done.State != "applied" {
		t.Fatalf("apply: %s %v", done.State, err)
	}
	data, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(data, image) {
		t.Fatalf("missing image on disk: %q %v", data, err)
	}
	if _, err := s.RetryArtworkIndex(ctx, p.ID); err != nil {
		t.Fatalf("retry index: %v", err)
	}
	after, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(after, image) {
		t.Fatalf("index retry changed image: %q %v", after, err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sidecar_assets WHERE media_item_id=1 AND kind='image' AND relative_path='poster.jpg'").Scan(&n); err != nil || n != 1 {
		t.Errorf("poster.jpg index rows immediately after writing = %d, err=%v", n, err)
	}
}
