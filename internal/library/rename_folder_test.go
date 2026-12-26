package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMovieRenameCreatesVerifiedSubfolders(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	snapshotFixture(t, root, "North.mkv")
	snapshotFixture(t, root, "North.zh-Hans.srt")
	if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRow("SELECT id FROM media_items WHERE source_id=?", source.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	plan, err := s.PreviewRenamePlan(t.Context(), id, "Sorted/2026/New")
	if err != nil || plan.HasConflicts {
		t.Fatalf("unexpected preview error: %+v %v", plan, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "Sorted")); !os.IsNotExist(err) {
		t.Fatalf("preview created the output folder: %v", err)
	}
	if err := s.ApplyRenamePlan(t.Context(), plan.ID, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"New.mkv", "New.zh-Hans.srt"} {
		if data, err := os.ReadFile(filepath.Join(root, "Sorted", "2026", name)); err != nil || string(data) != "fixture" {
			t.Fatalf("%s %q %v", name, data, err)
		}
	}
}

func TestRenameDirectoryExposesCollateralPaths(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	for _, name := range []string{"North.mkv", "South.mp4", "South.en.srt", "poster.jpg"} {
		snapshotFixture(t, root, filepath.Join("Before", name))
	}
	if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRow("SELECT id FROM media_items WHERE source_id=? AND relative_path='Before/North.mkv'", source.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	plan, err := s.PreviewRenamePlan(t.Context(), id, "After/New")
	if err != nil {
		t.Fatal(err)
	}
	moved := map[string]string{}
	for _, it := range plan.Items {
		moved[it.CurrentPath] = it.PlannedPath
	}
	for _, file := range []string{"South.mp4", "South.en.srt", "poster.jpg"} {
		if got := moved["Before/"+file]; got != "After/"+file {
			t.Errorf("%s is absent or incorrect in parent rename preview: %q", file, got)
		}
	}
}
