package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTVRenameRangeAndSubtitleRoundTrip(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	const folder = "Dawn/Season 01/"
	names := []string{"Old.S01E01E02.mkv", "Old.S01E01E02.zh-Hans.srt", "Old.S01E01E02.ass", "Old.S01E01E02.nfo", "Old.S01E04.mkv"}
	for _, name := range names {
		snapshotFixture(t, root, folder+name)
	}
	scan := func(mode string) {
		t.Helper()
		if err := s.scan(t.Context(), 0, source.ID, mode, nil); err != nil {
			t.Fatal(err)
		}
	}
	scan("full")
	shows, err := s.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 {
		t.Fatalf("lookup: %+v %v", shows, err)
	}
	showID := shows[0].ID
	before, err := s.TVShow(t.Context(), showID)
	if err != nil || len(before.Episodes) != 2 {
		t.Fatalf("initial episodes: %+v %v", before.Episodes, err)
	}
	const pattern = "Dawn/Season 01/New.S${seasonNumberPad}E${episodeNumberPad}"
	plan, err := s.PreviewTVRenamePlan(t.Context(), showID, nil, nil, pattern)
	if err != nil || plan.HasConflicts {
		t.Fatalf("preview: %+v %v", plan, err)
	}
	want := map[string]string{}
	for _, name := range names {
		want[folder+name] = folder + strings.Replace(name, "Old", "New", 1)
	}
	for _, item := range plan.Items {
		if item.PlannedPath != want[item.CurrentPath] {
			t.Errorf("unexpected target for %s: %s", item.CurrentPath, item.PlannedPath)
		}
		delete(want, item.CurrentPath)
	}
	if len(want) != 0 {
		t.Errorf("missing from rename preview: %v", want)
	}
	if t.Failed() {
		return
	}
	if err := s.ApplyRenamePlan(t.Context(), plan.ID, nil); err != nil {
		t.Fatal(err)
	}
	scan("incremental")
	for _, name := range names {
		path := filepath.Join(root, folder, strings.Replace(name, "Old", "New", 1))
		if data, err := os.ReadFile(path); err != nil || string(data) != "fixture" {
			t.Fatalf("file %s: %q %v", path, data, err)
		}
	}
	after, err := s.TVShow(t.Context(), showID)
	if err != nil || len(after.Episodes) != 2 {
		t.Fatalf("after: %+v %v", after.Episodes, err)
	}
	for i, previous := range before.Episodes {
		current := after.Episodes[i]
		if current.ID != previous.ID || current.SeasonNumber != 1 || current.EpisodeStart != previous.EpisodeStart || current.EpisodeEnd != previous.EpisodeEnd {
			t.Fatalf("range or ID changed: %+v -> %+v", previous, current)
		}
	}
}
