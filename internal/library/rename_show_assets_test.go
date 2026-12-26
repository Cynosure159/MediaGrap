package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestWholeShowRenameKeepsDirectorySidecars(t *testing.T) {
	s, source, root, id := renameFixture(t, "Dawn/Season 01/Dawn.S01E01.mkv", "Dawn/Season 01/season.nfo", "Dawn/Season 01/poster.jpg", "Dawn/tvshow.nfo", "Dawn/poster.jpg")
	showID := renameShow(t, s)
	p, err := s.PreviewTVRenamePlan(t.Context(), showID, nil, nil, "Sunrise/Season 1/Sunrise.S${seasonNumberPad}E${episodeNumberPad}")
	if err != nil || p.HasConflicts {
		t.Fatalf("preview %v warnings %v", err, p.Warnings)
	}
	moves := map[string]string{}
	for _, entry := range p.Items {
		moves[entry.CurrentPath] = entry.PlannedPath
	}
	want := map[string]string{"Dawn/tvshow.nfo": "Sunrise/tvshow.nfo", "Dawn/poster.jpg": "Sunrise/poster.jpg", "Dawn/Season 01/season.nfo": "Sunrise/Season 1/season.nfo", "Dawn/Season 01/poster.jpg": "Sunrise/Season 1/poster.jpg"}
	for from, to := range want {
		if moves[from] != to {
			t.Errorf("preview missing %s -> %s", from, to)
		}
	}
	if err := s.ApplyRenamePlan(t.Context(), p.ID, nil); err != nil {
		t.Fatal(err)
	}
	for _, to := range want {
		if _, err := os.Stat(filepath.Join(root, to)); err != nil {
			t.Error(err)
		}
	}
	if err := s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	show, err := s.TVShow(t.Context(), showID)
	if err != nil || len(show.Episodes) != 1 || show.Episodes[0].ID != id {
		t.Fatalf("identity after rename: %+v %v", show, err)
	}
}

func TestWholeShowRenameIntoNewParent(t *testing.T) {
	for _, stopAfterParent := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%t", stopAfterParent), func(t *testing.T) {
			s, source, root, id := renameFixture(t, "Dawn/Season 01/Old.S01E01.mkv", "Dawn/Season 01/season.nfo", "Dawn/tvshow.nfo")
			showID := renameShow(t, s)
			if _, err := s.db.Exec("INSERT INTO tv_metadata(show_id,title) VALUES(?,'Saved show')", showID); err != nil {
				t.Fatal(err)
			}
			p, err := s.PreviewTVRenamePlan(t.Context(), showID, nil, nil, "Sorted/TV/Sunrise/Season 1/Sunrise.S01E01")
			if err != nil || p.HasConflicts {
				t.Fatalf("%+v %v", p, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err = s.ApplyRenamePlan(ctx, p.ID, func(current int, _ string) {
				if current == 1 && stopAfterParent {
					cancel()
				}
			})
			if (err != nil) != stopAfterParent {
				t.Fatalf("apply: %v", err)
			}
			video, season := "Season 1/Sunrise.S01E01.mkv", "Season 1/season.nfo"
			if stopAfterParent {
				video, season = "Season 01/Old.S01E01.mkv", "Season 01/season.nfo"
				after, err := s.GetRenamePlan(t.Context(), p.ID)
				if err != nil || after.State != "needs_review" || after.Items[0].Status != "success" || after.Items[1].Status != "needs_review" {
					t.Fatalf("partial plan: %+v %v", after, err)
				}
			}
			for _, path := range []string{video, season, "tvshow.nfo"} {
				if _, err = os.Stat(filepath.Join(root, "Sorted/TV/Sunrise", path)); err != nil {
					t.Fatal(err)
				}
			}
			if err = s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
				t.Fatal(err)
			}
			show, err := s.TVShow(t.Context(), showID)
			if err != nil || show.Show.Title != "Saved show" || len(show.Episodes) != 1 || show.Episodes[0].ID != id || show.Episodes[0].RelativePath != "Sorted/TV/Sunrise/"+video {
				t.Fatalf("show identity: %+v %v", show, err)
			}
		})
	}
}

func TestWholeShowRenameBlocksIntermediateConflict(t *testing.T) {
	for _, blocker := range []string{"original season target", "catalog entry in intermediate path", "shared root artwork"} {
		t.Run(blocker, func(t *testing.T) {
			file := "Dawn/Season 01/Old.S01E01.mkv"
			if blocker == "shared root artwork" {
				file = "Season 01/Old.S01E01.mkv"
			}
			s, source, root, _ := renameFixture(t, file)
			reason := "target_conflict"
			switch blocker {
			case "original season target":
				snapshotFixture(t, root, "Dawn/Season 1/other.jpg")
			case "catalog entry in intermediate path":
				if _, err := s.db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at,missing)
				VALUES(?,'Sunrise/Season 01/Old.S01E01.mkv','Missing',7,'old',1)`, source.ID); err != nil {
					t.Fatal(err)
				}
			case "shared root artwork":
				reason = "ambiguous_owner"
				snapshotFixture(t, root, "tvshow.nfo")
			}
			p, err := s.PreviewTVRenamePlan(t.Context(), renameShow(t, s), nil, nil, "Sunrise/Season 1/Sunrise.S01E01")
			if err != nil {
				t.Fatal(err)
			}
			assertRenameBlocked(t, s, p, reason)
			if _, err = os.Stat(filepath.Join(root, file)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
