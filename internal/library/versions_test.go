package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type versionTestProber struct {
	mu    sync.Mutex
	items map[string]MediaInspection
	calls map[string]int
}

func (p *versionTestProber) Probe(_ context.Context, path string) (MediaInspection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls[path]++
	inspection, ok := p.items[path]
	if !ok {
		return MediaInspection{}, errors.New("no synthetic probe fixture")
	}
	return inspection, nil
}

func TestMediaVersionGroupKeepsIndependentFilesAndUsesProbeCache(t *testing.T) {
	s, db, root, ids, prober := mediaVersionFixture(t)
	first, err := s.GetMediaVersionGroup(t.Context(), ids[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.ProviderID != "42" || len(first.Versions) != 3 {
		t.Fatalf("unexpected group: %+v", first)
	}
	byPath := make(map[string]MediaVersion)
	for _, version := range first.Versions {
		byPath[version.RelativePath] = version
	}
	fourK := byPath["Film/Film.4K.mkv"]
	if fourK.SourceID != 1 || fourK.SourceName != "Versions" || fourK.SourceRootPath != root {
		t.Fatalf("source context lost: %+v", fourK)
	}
	if fourK.Technical.Resolution != "2160p" || fourK.Technical.HDR != "HDR10" {
		t.Fatalf("4K technical summary lost: %+v", fourK.Technical)
	}
	if !hasChineseTrack(fourK.Technical.Audio) || !hasChineseTrack(fourK.Technical.Subtitles) {
		t.Fatalf("4K embedded tracks were not normalized: %+v", fourK.Technical)
	}
	if len(fourK.Sidecars) != 2 || fourK.Sidecars[0].RelativePath != "Film/Film.4K.zh-Hans.srt" {
		t.Fatalf("4K attached files were not retained: %+v", fourK.Sidecars)
	}
	fullHD := byPath["Film/Film.1080p.mkv"]
	if fullHD.Technical.Resolution != "1080p" || fullHD.Technical.HDR != "SDR" {
		t.Fatalf("1080p technical summary lost: %+v", fullHD.Technical)
	}
	if !hasChineseTrack(fullHD.Technical.Audio) || hasChineseTrack(fullHD.Technical.Subtitles) {
		t.Fatalf("external audio/subtitle languages were not classified: %+v", fullHD.Technical)
	}
	if len(first.DuplicateReports) != 1 || len(first.Versions[0].DuplicateWith) != 1 {
		t.Fatalf("expected one duplicate report, got reports=%+v versions=%+v", first.DuplicateReports, first.Versions)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE source_id=1`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("version comparison changed indexed files: count=%d err=%v", count, err)
	}

	second, err := s.GetMediaVersionGroup(t.Context(), ids[1], nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Versions) != 3 || !second.Versions[0].Inspection.Cached {
		t.Fatalf("expected cached probe results on second comparison: %+v", second.Versions[0].Inspection)
	}
	prober.mu.Lock()
	defer prober.mu.Unlock()
	for path, calls := range prober.calls {
		if calls != 1 {
			t.Fatalf("probe was not reused for %s: %d calls", path, calls)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Film", "Film.4K.mkv")); err != nil {
		t.Fatal(err)
	}
}

func TestMediaVersionGroupClosesRowsBeforeInspectionAtPoolLimits(t *testing.T) {
	s, db, _, ids, _ := mediaVersionFixture(t)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := s.GetMediaVersionGroup(ctx, ids[0], nil); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatalf("single-connection version comparison exhausted its pool: %v", ctx.Err())
	}

	db.SetMaxOpenConns(database.MaxOpenConns)
	db.SetMaxIdleConns(database.MaxOpenConns)
	errs := make(chan error, database.MaxOpenConns)
	for range database.MaxOpenConns {
		go func() {
			_, err := s.GetMediaVersionGroup(t.Context(), ids[0], nil)
			errs <- err
		}()
	}
	for range database.MaxOpenConns {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestMediaVersionGroupKeepsSourceContextForSameRelativePath(t *testing.T) {
	s, db, root, ids, prober := mediaVersionFixture(t)
	secondRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(secondRoot, "Film"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.roots = append(s.roots, secondRoot)
	secondPath := filepath.Join(secondRoot, "Film", "Film.4K.mkv")
	if err := os.WriteFile(secondPath, []byte("second source video"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondSource, err := s.CreateSource(t.Context(), "Archive", secondRoot)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, secondSource.ID, "Film/Film.4K.mkv", "Film", info.Size(), info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_metadata(media_item_id,provider,provider_id,title,year) VALUES(?,?,?,?,?)`, secondID, "tmdb", "42", "Film", 2024); err != nil {
		t.Fatal(err)
	}
	prober.mu.Lock()
	prober.items[secondPath] = MediaInspection{ProbeStatus: "ready", Format: ProbeFormat{DurationSeconds: 121}, Video: []VideoStream{{Width: 3840, Height: 2160}}}
	prober.mu.Unlock()

	group, err := s.GetMediaVersionGroup(t.Context(), ids[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	var foundFirst, foundSecond bool
	for _, version := range group.Versions {
		if version.RelativePath != "Film/Film.4K.mkv" {
			continue
		}
		switch version.SourceID {
		case secondSource.ID:
			foundSecond = version.SourceName == "Archive" && version.SourceRootPath == secondRoot
		case 1:
			foundFirst = version.SourceName == "Versions" && version.SourceRootPath == root
		}
	}
	if !foundFirst || !foundSecond {
		t.Fatalf("same relative path lost source context: %+v", group.Versions)
	}
}

func TestMediaVersionFiltersTreatUnknownAsUnknownAndPersistCriteria(t *testing.T) {
	s, db, _, ids, _ := mediaVersionFixture(t)
	group, err := s.GetMediaVersionGroup(t.Context(), ids[0], &MediaVersionFilter{HasChineseAudio: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(group.MatchingVersionIDs) != 2 {
		t.Fatalf("expected embedded and external Chinese audio, got %v", group.MatchingVersionIDs)
	}
	group, err = s.GetMediaVersionGroup(t.Context(), ids[0], &MediaVersionFilter{MissingChineseSubtitles: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(group.MatchingVersionIDs) != 2 {
		t.Fatalf("unknown subtitle language must remain missing for this filter, got %v", group.MatchingVersionIDs)
	}
	if _, err := db.Exec(`INSERT INTO users(id,username,password_hash) VALUES(1,'tester','hash')`); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveMediaVersionFilter(t.Context(), 1, MediaVersionFilter{Name: "family", HasChineseAudio: true})
	if err != nil || saved.ID < 1 {
		t.Fatalf("save filter: %+v %v", saved, err)
	}
	filters, err := s.ListMediaVersionFilters(t.Context(), 1)
	if err != nil || len(filters) != 1 || !filters[0].HasChineseAudio {
		t.Fatalf("list filters: %+v %v", filters, err)
	}
	loaded, err := s.GetMediaVersionFilter(t.Context(), 1, saved.ID)
	if err != nil || loaded.Name != "family" {
		t.Fatalf("load filter: %+v %v", loaded, err)
	}
	if err := s.DeleteMediaVersionFilter(t.Context(), 1, saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMediaVersionFilter(t.Context(), 1, saved.ID); !errors.Is(err, ErrMediaVersionFilterNotFound) {
		t.Fatalf("deleted filter still exists: %v", err)
	}
}

func TestMediaVersionLanguageNormalizationKeepsUnknownAndUnprobedStates(t *testing.T) {
	if language, status := normalizedTrackLanguage("zh-Hans", "ready"); language != "zh" || status != "known" {
		t.Fatalf("expected Chinese language tag to normalize: %q/%q", language, status)
	}
	if language, status := normalizedTrackLanguage("und", "ready"); language != "unknown" || status != "unknown" {
		t.Fatalf("expected und tag to remain unknown: %q/%q", language, status)
	}
	if language, status := normalizedTrackLanguage("eng", "unavailable"); language != "unknown" || status != "unprobed" {
		t.Fatalf("expected unavailable probe to remain unprobed: %q/%q", language, status)
	}
}

func TestMediaVersionTracksIgnoreInvalidExternalSidecars(t *testing.T) {
	inspection := MediaInspection{
		ProbeStatus: "ready",
		Video:       []VideoStream{{Width: 1920, Height: 1080}},
		Files: []FileAuditEntry{
			{RelativePath: "Film.zh.ac3", Kind: "audio", Valid: false, Warnings: []string{"symlink"}},
			{RelativePath: "Film.zh.srt", Kind: "subtitle", Valid: false, Warnings: []string{"unreadable"}},
		},
	}
	technical := summarizeMediaVersion(MediaItem{FileSize: 4}, inspection)
	if len(technical.Audio) != 0 || len(technical.Subtitles) != 0 {
		t.Fatalf("invalid sidecars entered track filters: %+v", technical)
	}
	if sidecars := versionSidecars(inspection.Files); len(sidecars) != 2 {
		t.Fatalf("invalid sidecars should remain visible in audit attachments: %+v", sidecars)
	}
}

func TestMediaVersionReadyProbeWithoutVideoKeepsHDRUnknown(t *testing.T) {
	technical := summarizeMediaVersion(MediaItem{FileSize: 4}, MediaInspection{ProbeStatus: "ready"})
	if technical.HDR != "unknown" {
		t.Fatalf("ready probe without video must keep HDR unknown: %+v", technical)
	}
}

func TestMediaVersionGroupRequiresConfirmedProviderID(t *testing.T) {
	s, db, root, _, _ := mediaVersionFixture(t)
	if _, err := db.Exec(`UPDATE media_metadata SET provider_id='' WHERE media_item_id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMediaVersionGroup(t.Context(), 1, nil); !errors.Is(err, ErrMediaVersionUnconfirmed) {
		t.Fatalf("expected confirmed-id error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Film", "Film.4K.mkv")); err != nil {
		t.Fatal(err)
	}
}

func mediaVersionFixture(t *testing.T) (*Service, *sql.DB, string, []int64, *versionTestProber) {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "versions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	s := NewService(db, []string{root})
	source, err := s.CreateSource(t.Context(), "Versions", root)
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(root, "Film")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := []struct {
		name string
		data []byte
	}{
		{"Film.4K.mkv", []byte("4k video")},
		{"Film.1080p.mkv", []byte("1080p video")},
		{"Film.Copy.mkv", []byte("copy video!")},
		{"Film.4K.zh-Hans.srt", []byte("subtitle")},
		{"Film.4K.zh.ac3", []byte("audio")},
		{"Film.1080p.en.srt", []byte("subtitle")},
		{"Film.1080p.zh.ac3", []byte("audio")},
	}
	for _, item := range paths {
		if err := os.WriteFile(filepath.Join(directory, item.name), item.data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mediaPaths := []string{"Film/Film.4K.mkv", "Film/Film.1080p.mkv", "Film/Film.Copy.mkv"}
	ids := make([]int64, 0, len(mediaPaths))
	for _, relative := range mediaPaths {
		info, err := os.Stat(filepath.Join(root, relative))
		if err != nil {
			t.Fatal(err)
		}
		result, err := db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, source.ID, relative, "Film", info.Size(), info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		ids = append(ids, id)
		if _, err := db.Exec(`INSERT INTO media_metadata(media_item_id,provider,provider_id,title,year) VALUES(?,?,?,?,?)`, id, "tmdb", "42", "Film", 2024); err != nil {
			t.Fatal(err)
		}
	}
	prober := &versionTestProber{items: map[string]MediaInspection{}, calls: map[string]int{}}
	prober.items[filepath.Join(root, mediaPaths[0])] = MediaInspection{
		ProbeStatus: "ready", Format: ProbeFormat{DurationSeconds: 120},
		Video:     []VideoStream{{Index: 0, Codec: "hevc", Width: 3840, Height: 2160, HDR: "HDR10"}},
		Audio:     []AudioStream{{Index: 1, Codec: "eac3", Language: "zho"}},
		Subtitles: []SubtitleStream{{Index: 2, Codec: "subrip", Language: "zh"}},
	}
	prober.items[filepath.Join(root, mediaPaths[1])] = MediaInspection{
		ProbeStatus: "ready", Format: ProbeFormat{DurationSeconds: 120},
		Video:     []VideoStream{{Index: 0, Codec: "h264", Width: 1920, Height: 1080}},
		Audio:     []AudioStream{{Index: 1, Codec: "ac3", Language: "eng"}},
		Subtitles: []SubtitleStream{{Index: 2, Codec: "subrip", Language: ""}},
	}
	prober.items[filepath.Join(root, mediaPaths[2])] = MediaInspection{
		ProbeStatus: "ready", Format: ProbeFormat{DurationSeconds: 120},
		Video: []VideoStream{{Index: 0, Codec: "h264", Width: 1920, Height: 1080}},
	}
	s.prober = prober
	return s, db, root, ids, prober
}
