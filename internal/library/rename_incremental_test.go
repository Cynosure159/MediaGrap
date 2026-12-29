package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestRenameDirectoryKeepsMediaAndSidecarIdentity(t *testing.T) {
	for _, test := range []struct{ name, stem, operation string }{
		{"directory and basename", "New", "rename"},
		{"directory only", "Movie", "keep"},
		{"conflict blocks parent move", "New", "conflict"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, source, root, _ := scanBatchFixture(t, 0)
			s.SetFFprobePath("")
			for _, path := range []string{"Before/Movie.mkv", "Before/Movie.jpg", "Before/Other.mkv", "Before/Other.jpg"} {
				snapshotFixture(t, root, path)
			}
			if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
				t.Fatal(err)
			}
			lookup := func(path string) int64 {
				t.Helper()
				var id int64
				if err := s.db.QueryRow(`SELECT id FROM media_items WHERE relative_path=?`, path).Scan(&id); err != nil {
					t.Fatal(err)
				}
				return id
			}
			movie, other := lookup("Before/Movie.mkv"), lookup("Before/Other.mkv")
			plan, err := s.PreviewRenamePlan(t.Context(), movie, "After/"+test.stem)
			if err != nil || plan.HasConflicts {
				t.Fatalf("preview: %+v %v", plan, err)
			}
			wantDir, wantStem := "After", test.stem
			if test.operation == "conflict" {
				snapshotFixture(t, root, "Before/New.mkv")
				snapshotFixture(t, root, "Before/New.jpg")
				wantDir, wantStem = "Before", "Movie"
			}
			err = s.ApplyRenamePlan(t.Context(), plan.ID, nil)
			if (err != nil) != (test.operation == "conflict") {
				t.Fatalf("apply returned %v", err)
			}
			for id, stem := range map[int64]string{movie: wantStem, other: "Other"} {
				var path, fingerprint, sidecar string
				err := s.db.QueryRow(`SELECT m.relative_path,m.scan_fingerprint,a.relative_path FROM media_items m JOIN sidecar_assets a ON a.media_item_id=m.id WHERE m.id=?`, id).Scan(&path, &fingerprint, &sidecar)
				if err != nil || path != wantDir+"/"+stem+".mkv" || (fingerprint == "") != (wantDir == "After") || sidecar != wantDir+"/"+stem+".jpg" {
					t.Fatalf("item %d: path=%q fingerprint=%q sidecar=%q err=%v", id, path, fingerprint, sidecar, err)
				}
			}
			if err := s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
				t.Fatal(err)
			}
			if lookup(wantDir+"/"+wantStem+".mkv") != movie || lookup(wantDir+"/Other.mkv") != other {
				t.Fatal("rescan changed media identity")
			}
		})
	}
}

func TestRenamePlanIncrementalClassification(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, title string
		season, episode            int
	}{
		{"episode-title", "Show.S01E01.Old", "Show.S01E01.New", "New", 1, 1},
		{"episode-tokens", "Show.S01E01.Old", "Show.S02E03.New", "New", 2, 3},
		{"movie-to-episode", "Movie.2024", "Show.S01E01.New", "New", 1, 1},
		{"episode-to-movie", "Show.S01E01.Old", "Movie.2024", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, source, root, counts := scanBatchFixture(t, 0)
			s.SetFFprobePath("")
			snapshotFixture(t, root, tc.before+".mkv")
			scan := func() {
				t.Helper()
				if err := s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
					t.Fatal(err)
				}
			}
			scan()
			var id int64
			if err := s.db.QueryRow(`SELECT id FROM media_items`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			var plan RenamePlan
			var err error
			if tc.name == "movie-to-episode" {
				plan, err = s.PreviewRenamePlan(t.Context(), id, tc.after)
			} else {
				shows, e := s.ListTVShows(t.Context(), "")
				if e != nil || len(shows) != 1 {
					t.Fatalf("shows=%v err=%v", shows, e)
				}
				plan, err = s.PreviewTVRenamePlan(t.Context(), shows[0].ID, nil, nil, tc.after)
			}
			if tc.name == "episode-tokens" || tc.name == "episode-to-movie" {
				if err != nil || !plan.HasConflicts || !slices.Contains(plan.Warnings, "episode_range") {
					t.Fatalf("unsafe classification change: %+v %v", plan, err)
				}
				if err = s.ApplyRenamePlan(t.Context(), plan.ID, nil); err == nil {
					t.Fatal("accepted changed episode coverage")
				}
				// Reclassification also runs after a manually corrected path.
				if err = os.Rename(filepath.Join(root, tc.before+".mkv"), filepath.Join(root, tc.after+".mkv")); err != nil {
					t.Fatal(err)
				}
				if _, err = s.db.Exec("UPDATE media_items SET relative_path=?,scan_fingerprint='' WHERE id=?", tc.after+".mkv", id); err != nil {
					t.Fatal(err)
				}
			} else if err != nil || plan.HasConflicts {
				t.Fatalf("preview=%+v err=%v", plan, err)
			} else if err = s.ApplyRenamePlan(t.Context(), plan.ID, nil); err != nil {
				t.Fatal(err)
			}
			var path, fingerprint string
			if err = s.db.QueryRow(`SELECT relative_path,scan_fingerprint FROM media_items WHERE id=?`, id).Scan(&path, &fingerprint); err != nil || path != tc.after+".mkv" || fingerprint != "" {
				t.Fatalf("path=%q fingerprint=%q err=%v", path, fingerprint, err)
			}
			data, err := os.ReadFile(filepath.Join(root, path))
			if err != nil || string(data) != "fixture" {
				t.Fatalf("video=%q err=%v", data, err)
			}
			scan()
			var episodes int
			if err = s.db.QueryRow(`SELECT count(*) FROM tv_episodes WHERE media_item_id=?`, id).Scan(&episodes); err != nil {
				t.Fatal(err)
			}
			if tc.episode == 0 {
				if episodes != 0 {
					t.Fatal("stale TV association")
				}
			} else {
				var title string
				var season, episode int
				if err = s.db.QueryRow(`SELECT title_hint,season_number,episode_start FROM tv_episodes WHERE media_item_id=?`, id).Scan(&title, &season, &episode); err != nil || title != tc.title || season != tc.season || episode != tc.episode {
					t.Fatalf("episode=%q S%dE%d err=%v", title, season, episode, err)
				}
			}
			// Once reclassified, warm and sidecar-only scans must not rewrite TV rows.
			for _, sidecar := range []bool{false, true} {
				if sidecar {
					snapshotFixture(t, root, tc.after+".jpg")
				}
				counts.reset()
				scan()
				_, _, writes := counts.snapshot()
				if writes["tv_shows"] != 0 || writes["tv_seasons"] != 0 || writes["tv_episodes"] != 0 {
					t.Fatalf("unchanged TV rewritten: %v", writes)
				}
			}
		})
	}
}

func TestTVRenamePlanDoesNotMoveOuterShowAssetsIntoSeason(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")

	showDir := "The Gentlemen (2024)"
	// Put show-level assets in the show directory
	for _, asset := range []string{
		"banner.jpg", "clearlogo.png", "fanart.jpg", "poster.jpg",
		"season-specials-poster.jpg", "season01-poster.jpg", "season02-poster.jpg", "tvshow.nfo",
	} {
		snapshotFixture(t, root, filepath.Join(showDir, asset))
	}

	// Put an episode directly in the show directory (which has 1 video directly in showDir)
	epPath := filepath.Join(showDir, "The Gentlemen - S02E08 - Bring Me the Head WEBDL-1080p.mkv")
	snapshotFixture(t, root, epPath)
	// Put its own sidecar matching its basename
	epNfoPath := filepath.Join(showDir, "The Gentlemen - S02E08 - Bring Me the Head WEBDL-1080p.nfo")
	if err := os.WriteFile(filepath.Join(root, epNfoPath), []byte("<episodedetails/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Put Season 1 in a subdirectory
	s1Dir := filepath.Join(showDir, "Season 1")
	s1EpPath := filepath.Join(s1Dir, "The Gentlemen - S01E01.mkv")
	snapshotFixture(t, root, s1EpPath)

	if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}

	shows, err := s.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 {
		t.Fatalf("shows=%v err=%v", shows, err)
	}

	// Preview rename with template that moves episodes into Season folders
	pattern := "${showTitle}/Season ${seasonNumber}/${showTitle}.S${seasonNumberPad}E${episodeNumberPad}"
	plan, err := s.PreviewTVRenamePlan(t.Context(), shows[0].ID, nil, nil, pattern)
	if err != nil || plan.HasConflicts {
		t.Fatalf("preview error: %+v %v", plan, err)
	}

	for _, item := range plan.Items {
		base := filepath.Base(item.CurrentPath)
		switch base {
		case "banner.jpg", "clearlogo.png", "fanart.jpg", "poster.jpg",
			"season-specials-poster.jpg", "season01-poster.jpg", "season02-poster.jpg", "tvshow.nfo":
			if item.Operation != "move_with_dir" || item.PlannedPath != filepath.Join("The Gentlemen", base) {
				t.Errorf("outer show asset moved out of the show root: %+v", item)
			}
		}
	}
}

func TestTVRenamePlanOptionalSeasonZeroPreservesSidecarExtension(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	snapshotFixture(t, root, "Show.S00E01.Special.mkv")
	if err := os.WriteFile(filepath.Join(root, "Show.S00E01.Special.nfo"), []byte("<episodedetails/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	shows, err := s.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 {
		t.Fatalf("shows=%v err=%v", shows, err)
	}
	season := 0
	plan, err := s.PreviewTVRenamePlan(t.Context(), shows[0].ID, &season, nil, "${showTitle}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad}${ [,resolution,]}")
	if err != nil || plan.HasConflicts {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	var video, nfo RenamePlanItem
	for _, item := range plan.Items {
		if item.Kind == "video" {
			video = item
		}
		if item.Kind == "nfo" {
			nfo = item
		}
	}
	if video.PlannedPath != "Show/Show - S00E01.mkv" || nfo.PlannedPath != "Show/Show - S00E01.nfo" {
		t.Fatalf("optional plan did not preserve season zero or sidecar extension: video=%+v nfo=%+v", video, nfo)
	}
}

func TestRenamePlanFailurePreservesScanFingerprint(t *testing.T) {
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	snapshotFixture(t, root, "Show.S01E01.Old.mkv")
	if err := s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	var before string
	if err := s.db.QueryRow(`SELECT id,scan_fingerprint FROM media_items`).Scan(&id, &before); err != nil || before == "" {
		t.Fatalf("fingerprint=%q err=%v", before, err)
	}
	plan, err := s.PreviewRenamePlan(t.Context(), id, "Show.S01E01.New")
	if err != nil || plan.HasConflicts {
		t.Fatalf("preview=%+v err=%v", plan, err)
	}
	snapshotFixture(t, root, "Show.S01E01.New.mkv") // Conflict introduced after preview.
	payload, _ := json.Marshal(map[string]string{"planId": plan.ID})
	job, err := s.QueuePayload(t.Context(), "rename_execute", nil, payload)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.jobs.RunWorker(ctx) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		job, err = s.Job(ctx, job.ID)
		if err != nil || (job.State != "queued" && job.State != "running") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil || job.State != "failed" || job.ErrorMessage == "" {
		t.Fatalf("rename job=%+v err=%v", job, err)
	}
	current, err := s.GetRenamePlan(t.Context(), plan.ID)
	if err != nil || current.State != "conflicted" || current.Items[0].Status != "failed" {
		t.Fatalf("plan=%+v err=%v", current, err)
	}
	var path, after string
	if err = s.db.QueryRow(`SELECT relative_path,scan_fingerprint FROM media_items WHERE id=?`, id).Scan(&path, &after); err != nil || path != "Show.S01E01.Old.mkv" || after != before {
		t.Fatalf("path=%q fingerprint=%q err=%v", path, after, err)
	}
	for _, p := range []string{"Show.S01E01.Old.mkv", "Show.S01E01.New.mkv"} {
		data, err := os.ReadFile(filepath.Join(root, p))
		if err != nil || string(data) != "fixture" {
			t.Fatalf("file=%q data=%q err=%v", p, data, err)
		}
	}
}
