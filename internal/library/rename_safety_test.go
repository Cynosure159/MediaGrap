package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func renameFixture(t *testing.T, names ...string) (*Service, Source, string, int64) {
	t.Helper()
	s, source, root, _ := scanBatchFixture(t, 0)
	s.SetFFprobePath("")
	for _, name := range names {
		snapshotFixture(t, root, name)
	}
	if err := s.scan(t.Context(), 0, source.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRow("SELECT id FROM media_items WHERE relative_path=?", names[0]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return s, source, root, id
}

func renameShow(t *testing.T, s *Service) int64 {
	t.Helper()
	shows, err := s.ListTVShows(t.Context(), "")
	if err != nil || len(shows) != 1 {
		t.Fatalf("expected one indexed show, got %+v, %v", shows, err)
	}
	return shows[0].ID
}

func assertRenameBlocked(t *testing.T, s *Service, p RenamePlan, reason string) {
	t.Helper()
	if !p.HasConflicts || !slices.Contains(p.Warnings, reason) {
		t.Fatalf("expected %q in %+v", reason, p)
	}
	if err := s.ApplyRenamePlan(t.Context(), p.ID, nil); err == nil {
		t.Fatal("applied a blocked plan")
	}
}

func TestRetryRenameIndexDoesNotMoveFilesAgain(t *testing.T) {
	s, _, root, id := renameFixture(t, "Old.mkv", "Old.nfo")
	plan, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil || plan.HasConflicts {
		t.Fatalf("preview: %+v %v", plan, err)
	}
	if err := s.ApplyRenamePlan(t.Context(), plan.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
		t.Fatal(err)
	}
	retried, err := s.RetryRenameIndex(t.Context(), plan.ID)
	if err != nil || retried.IndexState != "updated" {
		t.Fatalf("retry index: %+v %v", retried, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Old.mkv")); !os.IsNotExist(err) {
		t.Fatalf("old file was recreated during index retry: %v", err)
	}
	var indexedPath string
	if err := s.db.QueryRow("SELECT relative_path FROM media_items WHERE id=?", id).Scan(&indexedPath); err != nil || indexedPath != "New.mkv" {
		t.Fatalf("indexed path=%q err=%v", indexedPath, err)
	}
}

func TestRetryRenameIndexRejectsMissingTargetVideo(t *testing.T) {
	s, _, root, id := renameFixture(t, "Old.mkv", "Old.nfo")
	plan, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil || plan.HasConflicts {
		t.Fatalf("preview: %+v %v", plan, err)
	}
	if err := s.ApplyRenamePlan(t.Context(), plan.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "New.mkv")); err != nil {
		t.Fatal(err)
	}
	retried, err := s.RetryRenameIndex(t.Context(), plan.ID)
	if err == nil || retried.IndexState == "updated" {
		t.Fatalf("missing target was reported as indexed: %+v %v", retried, err)
	}
	if retried.IndexState != "pending" || retried.IndexError == "" {
		t.Fatalf("missing target did not retain pending index state: %+v", retried)
	}
}

func TestTVRenameRejectsLostRangesAndAmbiguousOwnership(t *testing.T) {
	const dir = "Dawn/Season 1/"
	const first = dir + "Old.S01E01E02.mkv"
	const pattern = "New.S${seasonNumberPad}E${episodeNumberPad}"
	for _, tc := range []struct {
		name, video, other, template, reason string
		single                               bool
	}{
		{"no episode", first, "", "Title", "episode_range", false},
		{"truncated range", first, "", "Title.S01E01", "episode_range", false},
		{"other season", first, "", "Dawn/Season 2/" + pattern, "scope_changed", false},
		{"other show", first, "", "Else/Season 1/" + pattern, "scope_changed", true},
		{"unselected sibling", first, dir + "Old.S01E04.mkv", "Dawn/Season 01/" + pattern, "scope_changed", true},
		{"duplicate target", first, dir + "Old.S01E01E02.4K.mkv", pattern, "target_conflict", false},
		{"shared basename", first, dir + "Old.S01E01E02.mp4", pattern, "ambiguous_owner", true},
		{"flat mixed show", "West.A.S01E01.mkv", "West.B.S01E02.mkv", pattern, "ambiguous_owner", false},
		{"shared season target", "Dawn/Old.S01E01.mkv", "Dawn/Old.S02E01.mkv", pattern, "ambiguous_owner", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := []string{tc.video, strings.TrimSuffix(tc.video, ".mkv") + ".nfo"}
			if tc.other != "" {
				names = append(names, tc.other)
			}
			s, _, root, mediaID := renameFixture(t, names...)
			var selected *int64
			if tc.single {
				selected = &mediaID
			}
			p, err := s.PreviewTVRenamePlan(t.Context(), renameShow(t, s), nil, selected, tc.template)
			if err != nil {
				t.Fatal(err)
			}
			assertRenameBlocked(t, s, p, tc.reason)
			for _, name := range names {
				if _, err = os.Stat(filepath.Join(root, name)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestTVRenameKeepsShowAndSeasonAssetsWithTheirParents(t *testing.T) {
	const folder = "Dawn/Season 01/"
	s, source, root, id := renameFixture(t, folder+"Old.S01E01E02.mkv", folder+"Old.S01E01E02.zh-Hans.idx", folder+"season.nfo", folder+"poster.jpg", "Dawn/tvshow.nfo")
	showID := renameShow(t, s)
	season := 1
	s.db.SetMaxOpenConns(1)
	p, err := s.PreviewTVRenamePlan(t.Context(), showID, &season, nil, "Dawn/Season 1/New.${seasonNumber}x${episodeNumberPad}")
	if err != nil || p.HasConflicts || len(p.Items) != 5 {
		t.Fatalf("plan=%+v %v", p, err)
	}
	for _, item := range p.Items {
		if item.Operation != "rename_dir" && !strings.HasPrefix(item.CurrentPath, folder) {
			t.Fatalf("unrelated file %s", item.CurrentPath)
		}
		if item.Kind == "nfo" || item.Kind == "image" {
			if item.Operation != "move_with_dir" || item.PlannedPath != "Dawn/Season 1/"+filepath.Base(item.CurrentPath) {
				t.Fatalf("shared asset: %+v", item)
			}
		}
	}
	if err = s.ApplyRenamePlan(t.Context(), p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.scan(t.Context(), 0, source.ID, "incremental", nil); err != nil {
		t.Fatal(err)
	}
	after, err := s.TVShow(t.Context(), showID)
	if err != nil || len(after.Episodes) != 1 || after.Episodes[0].ID != id || after.Episodes[0].EpisodeEnd != 2 {
		t.Fatalf("after=%+v %v", after, err)
	}
	for _, path := range []string{"Dawn/tvshow.nfo", "Dawn/Season 1/season.nfo", "Dawn/Season 1/New.1x01-02.zh-Hans.idx"} {
		if _, err = os.Stat(filepath.Join(root, path)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenameRejectsUnsafeAndOccupiedDestinations(t *testing.T) {
	for _, tc := range []struct{ name, other, pattern, reason string }{
		{"sibling collision", "Before/Taken.en.srt", "After/Taken", "target_conflict"},
		{"existing directory", "After/Other.mkv", "After/New", "target_conflict"},
		{"absent sibling", "Before/Lost.mkv", "After/New", "source_changed"},
		{"sample", "Before/Film-sample.mkv", "After/New", "scope_changed"},
		{"extra", "Before/Extras/Trailer.mp4", "After/New", "scope_changed"},
		{"new sample", "", "New.sample", "scope_changed"},
		{"supplemental target", "", "Before/Extras/Film", "scope_changed"},
		{"symlink ancestor", "", "Alias/Sorted/New", "unsafe_path"},
		{"symlink leaf", "", "Before/New", "target_conflict"},
		{"occupied catalog path", "", "After/New", "target_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := []string{"Before/Film.mkv", "Before/Film.en.srt"}
			if tc.other != "" {
				names = append(names, tc.other)
			}
			s, source, root, id := renameFixture(t, names...)
			outside := t.TempDir()
			switch tc.name {
			case "absent sibling":
				if err := os.Remove(filepath.Join(root, tc.other)); err != nil {
					t.Fatal(err)
				}
			case "symlink ancestor":
				if err := os.Symlink(outside, filepath.Join(root, "Alias")); err != nil {
					t.Fatal(err)
				}
			case "symlink leaf":
				if err := os.Symlink("absent", filepath.Join(root, "Before/New.mkv")); err != nil {
					t.Fatal(err)
				}
			case "occupied catalog path":
				if _, err := s.db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at,missing) VALUES(?,'After/Film.mkv','Old',1,'old',1)`, source.ID); err != nil {
					t.Fatal(err)
				}
			}
			p, err := s.PreviewRenamePlan(t.Context(), id, tc.pattern)
			if err != nil {
				t.Fatal(err)
			}
			assertRenameBlocked(t, s, p, tc.reason)
			if _, err := os.Stat(filepath.Join(root, names[0])); err != nil {
				t.Fatal(err)
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("outside changed: %v %v", entries, err)
			}
			for _, item := range p.Items {
				if strings.Contains(item.CurrentPath, "sample") || strings.Contains(item.CurrentPath, "Extras") {
					t.Fatalf("included supplemental media: %+v", item)
				}
			}
		})
	}
}

func TestRenamePreflightRechecksWholeGroup(t *testing.T) {
	for _, change := range []string{"new subtitle", "replace video", "metadata", "indexed path", "nested sibling", "target parent"} {
		t.Run(change, func(t *testing.T) {
			s, _, root, id := renameFixture(t, "Before/Old.mkv", "Before/Old.ass", "Before/photos/photo.jpg")
			pattern := "${title} New"
			if change == "nested sibling" {
				pattern = "After/New"
			}
			if change == "target parent" {
				pattern = "Sorted/2026/New"
			}
			p, err := s.PreviewRenamePlan(t.Context(), id, pattern)
			if err != nil || p.HasConflicts {
				t.Fatalf("%+v %v", p, err)
			}
			switch change {
			case "new subtitle":
				snapshotFixture(t, root, "Before/Old.zh-Hans.srt")
			case "replace video":
				snapshotFixture(t, root, "Before/replacement")
				err = os.Rename(filepath.Join(root, "Before/replacement"), filepath.Join(root, "Before/Old.mkv"))
			case "metadata":
				_, err = s.db.Exec(`INSERT INTO media_metadata(media_item_id,title) VALUES(?,'Other')`, id)
			case "indexed path":
				_, err = s.db.Exec("UPDATE media_items SET missing=1 WHERE id=?", id)
			case "nested sibling":
				snapshotFixture(t, root, "Before/photos/new.jpg")
			case "target parent":
				err = os.Symlink(t.TempDir(), filepath.Join(root, "Sorted"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = s.ApplyRenamePlan(t.Context(), p.ID, nil); err == nil {
				t.Fatal("applied stale preview")
			}
			after, err := s.GetRenamePlan(t.Context(), p.ID)
			if err != nil || after.State != "conflicted" || len(after.Warnings) == 0 {
				t.Fatalf("state %+v %v", after, err)
			}
			if _, err = os.Stat(filepath.Join(root, "Before/Old.mkv")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRenameIntentAndPartialCompletionCannotReplay(t *testing.T) {
	s, _, root, id := renameFixture(t, "Old.mkv", "Old.ass", "Old.nfo")
	p, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil || p.HasConflicts {
		t.Fatalf("%+v %v", p, err)
	}
	job, err := s.QueuePayload(t.Context(), "rename_execute", nil, []byte(`{"planId":"`+p.ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("UPDATE jobs SET state='running',started_at=CURRENT_TIMESTAMP WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = s.applyRename(ctx, p.ID, job.ID, func(current int, _ int, _ string) {
		if current != 1 {
			return
		}
		if _, err := s.CancelJob(t.Context(), job.ID); err != nil {
			t.Fatal(err)
		}
		intent, err := s.GetRenamePlan(t.Context(), p.ID)
		if err != nil || intent.State != "needs_review" {
			t.Fatalf("durable intent: %+v %v", intent, err)
		}
		cancel()
	})
	if err == nil {
		t.Fatal("reported success after cancellation")
	}
	restarted := NewService(s.db, []string{root})
	after, err := restarted.GetRenamePlan(t.Context(), p.ID)
	if err != nil || after.State != "needs_review" || after.Items[0].Status != "success" || after.Items[1].Status != "failed" || after.Items[2].Status != "skipped" {
		t.Fatalf("partial result: %+v %v", after, err)
	}
	if restarted.ApplyRenamePlan(t.Context(), p.ID, nil) == nil {
		t.Fatal("replayed partial rename")
	}
	var path string
	if err := s.db.QueryRow("SELECT relative_path FROM media_items WHERE id=?", id).Scan(&path); err != nil || path != "New.mkv" {
		t.Fatalf("renamed video lost ID: %q %v", path, err)
	}
	var audits int
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM audit_entries WHERE media_item_id=? AND detail LIKE ? AND
		(action IN ('rename_preview','rename_intent','file_rename') OR (action='rename_apply' AND outcome='needs_review'))`, id, "%"+p.ID+"%").Scan(&audits); err != nil || audits != 4 {
		t.Fatalf("audit count %d: %v", audits, err)
	}
	for _, name := range []string{"New.mkv", "Old.ass", "Old.nfo"} {
		if _, err = os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenameAuditFailureRetainsIntent(t *testing.T) {
	for _, action := range []string{"rename_intent", "file_rename", "rename_apply"} {
		t.Run(action, func(t *testing.T) {
			s, _, root, id := renameFixture(t, "Old.mkv")
			p, err := s.PreviewRenamePlan(t.Context(), id, "New")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.Exec(`CREATE TRIGGER reject_rename BEFORE INSERT ON audit_entries WHEN NEW.action='` + action + `' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
				t.Fatal(err)
			}
			if err = s.ApplyRenamePlan(t.Context(), p.ID, nil); err == nil {
				t.Fatal("ignored audit failure")
			}
			after, err := s.GetRenamePlan(t.Context(), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if action == "rename_intent" {
				if _, err = os.Stat(filepath.Join(root, "Old.mkv")); err != nil || after.State != "previewed" {
					t.Fatalf("mutation before intent: %+v %v", after, err)
				}
			} else {
				if _, err = os.Stat(filepath.Join(root, "New.mkv")); err != nil || after.State != "needs_review" {
					t.Fatalf("lost publication: %+v %v", after, err)
				}
				if _, err = os.Stat(filepath.Join(root, "Old.mkv")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("source still exists")
				}
				if s.ApplyRenamePlan(t.Context(), p.ID, nil) == nil {
					t.Fatal("replayed uncertain rename")
				}
			}
		})
	}
}

func TestConcurrentRenamePlansPublishTheGroupOnlyOnce(t *testing.T) {
	s, _, root, id := renameFixture(t, "Old.mkv", "Old.ass")
	var plans []RenamePlan
	for _, name := range []string{"First", "Second"} {
		p, err := s.PreviewRenamePlan(t.Context(), id, name)
		if err != nil || p.HasConflicts {
			t.Fatalf("%+v %v", p, err)
		}
		plans = append(plans, p)
	}
	results := make(chan error, 2)
	for _, p := range plans {
		go func() {
			results <- s.ApplyRenamePlan(t.Context(), p.ID, nil)
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("expected exactly one publication, got %v and %v", first, second)
	}
	for _, p := range plans {
		got, err := s.GetRenamePlan(t.Context(), p.ID)
		if err != nil || (got.State != "applied" && got.State != "conflicted") {
			t.Fatalf("plan: %+v %v", got, err)
		}
		for _, item := range p.Items {
			_, err := os.Stat(filepath.Join(root, item.PlannedPath))
			if (err == nil) != (got.State == "applied") {
				t.Fatalf("incomplete group: %+v %v", got, err)
			}
		}
	}
}

func TestRenameCopyStagesAndPreservesMode(t *testing.T) {
	dir := t.TempDir()
	snapshotFixture(t, dir, "Old.mkv")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.Stat("Old.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if moved, err := copyAcrossDevices(t.Context(), root, "Old.mkv", "New.mkv", renameFileStat(info)); err != nil || !moved {
		t.Fatalf("publish: moved=%t %v", moved, err)
	}
	if names, err := os.ReadDir(dir); err != nil || len(names) != 1 || names[0].Name() != "New.mkv" {
		t.Fatalf("unexpected files %+v %v", names, err)
	}
	if got, err := root.Stat("New.mkv"); err != nil || got.Mode() != info.Mode() || got.Size() != info.Size() {
		t.Fatalf("copy stat: %+v %v", got, err)
	}
}

func TestRenameCancellationAndAuditCommitTogether(t *testing.T) {
	s, _, _, id := renameFixture(t, "Old.mkv", "Old.ass")
	p, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"planId":"` + p.ID + `"}`)
	job, err := s.QueuePayload(t.Context(), "rename_execute", nil, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_rename_cancel BEFORE INSERT ON audit_entries WHEN NEW.outcome='cancelled' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelJob(t.Context(), job.ID); err == nil {
		t.Fatal("ignored cancellation audit failure")
	}
	unchanged, err := s.Job(t.Context(), job.ID)
	if err != nil || unchanged.State != "queued" {
		t.Fatalf("job %+v %v", unchanged, err)
	}
	before, err := s.GetRenamePlan(t.Context(), p.ID)
	if err != nil || before.State != "previewed" || before.Items[0].Status != "pending" {
		t.Fatalf("plan %+v %v", before, err)
	}
	if _, err = s.db.Exec("DROP TRIGGER reject_rename_cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelJob(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueuePayload(t.Context(), "rename_execute", nil, payload); err == nil {
		t.Fatal("requeued cancelled plan")
	}
	var audits int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM audit_entries WHERE outcome='cancelled' AND media_item_id=? AND detail LIKE ?", id, "%"+p.ID+"%").Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("cancel audit count %d %v", audits, err)
	}
}

func TestRenameReadOnlyTargetAfterPreview(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses filesystem write permissions")
	}
	s, _, root, id := renameFixture(t, "Old.mkv", "Sorted/readme.txt")
	p, err := s.PreviewRenamePlan(t.Context(), id, "Sorted/2026/New")
	if err != nil || p.HasConflicts {
		t.Fatalf("preview: %+v %v", p, err)
	}
	dir := filepath.Join(root, "Sorted")
	if err = os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0750)
	if err = s.ApplyRenamePlan(t.Context(), p.ID, nil); err == nil {
		t.Fatal("published into read-only directory")
	}
	after, err := s.GetRenamePlan(t.Context(), p.ID)
	if err != nil || after.State != "conflicted" || !slices.Equal(after.Warnings, []string{"read_only"}) || after.Items[0].Reason != "read_only" {
		t.Fatalf("result %+v %v", after, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "2026")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created output directory: %v", err)
	}
}

func TestRenamePreviewWhenSourceWritesArePaused(t *testing.T) {
	const folder = "Dawn/Season 1/"
	s, source, root, id := renameFixture(t, folder+"Old.S01E01.mkv", folder+"Old.S01E01.nfo", folder+"Old.S01E01.zh-Hans.srt", folder+"season.nfo", "Dawn/tvshow.nfo")
	showID := renameShow(t, s)
	if _, err := s.db.Exec("UPDATE sources SET write_blocked=1 WHERE id=?", source.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewTVRenamePlan(t.Context(), showID, nil, &id, "Dawn/Season 1/New.S${seasonNumberPad}E${episodeNumberPad}")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "write_blocked")
	for _, item := range p.Items {
		if item.Operation != "move_with_dir" {
			continue
		}
		if item.PlannedPath != "Dawn/Season 1/"+filepath.Base(item.CurrentPath) {
			t.Fatalf("shared asset: %+v", item)
		}
	}
	for _, path := range []string{folder + "Old.S01E01.mkv", folder + "Old.S01E01.nfo", folder + "Old.S01E01.zh-Hans.srt", folder + "season.nfo", "Dawn/tvshow.nfo"} {
		if _, err = os.Stat(filepath.Join(root, path)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOfflineSourcePreviewKeepsIndexedFilesAndBlocksExecution(t *testing.T) {
	s, source, root, id := renameFixture(t, "Old.mkv", "Old.nfo", "Old.zh-Hans.srt")
	if _, err := s.db.Exec("UPDATE sources SET write_blocked=1 WHERE id=?", source.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+".offline"); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "write_blocked")
	if len(p.Items) != 1 || p.Items[0].CurrentPath != "Old.mkv" || p.Items[0].Reason != "source_unavailable" {
		t.Fatalf("items: %+v", p.Items)
	}
}

func TestOfflineSourcePreviewOmitsFilesMarkedMissing(t *testing.T) {
	s, source, root, id := renameFixture(t, "Old.mkv", "Other.mkv")
	if _, err := s.db.Exec("UPDATE sources SET write_blocked=1 WHERE id=?", source.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "Other.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := s.scanWithOptions(t.Context(), 0, source.ID, "incremental", nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE sources SET write_blocked=1 WHERE id=?", source.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+".offline"); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewRenamePlan(t.Context(), id, "New")
	if err != nil || len(p.Items) != 1 || p.Items[0].CurrentPath != "Old.mkv" {
		t.Fatalf("plan=%+v err=%v", p, err)
	}
}

func TestRenameReviewDestinationOwnership(t *testing.T) {
	s, _, _, id := renameFixture(t, "Old.mkv", "Old.extended.zh-Hans.srt", "Film.extended.mp4")
	p, err := s.PreviewRenamePlan(t.Context(), id, "Film")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "scope_changed")
}

func TestRenameReviewExistingDestinationOwnership(t *testing.T) {
	s, _, _, id := renameFixture(t, "Old.mkv", "Old.extended.zh-Hans.srt", "After/Film.extended.mp4")
	p, err := s.PreviewRenamePlan(t.Context(), id, "After/Film")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "scope_changed")
}

func TestRenameReviewNestedSourceRoot(t *testing.T) {
	s, _, root, id := renameFixture(t, "Before/Film.mkv", "Before/Nested/Other.mkv")
	other, err := s.CreateSource(t.Context(), "Nested", filepath.Join(root, "Before/Nested"))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.scan(t.Context(), 0, other.ID, "full", nil); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewRenamePlan(t.Context(), id, "After/New")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "source_root_conflict")
}

func TestRenameReviewFlatTVSlice(t *testing.T) {
	s, _, _, id := renameFixture(t, "West.S01E01.mkv", "West.S01E02.mkv")
	showID := renameShow(t, s)
	p, err := s.PreviewTVRenamePlan(t.Context(), showID, nil, &id, "East.S01E01")
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasConflicts || (!slices.Contains(p.Warnings, "scope_changed") && !slices.Contains(p.Warnings, "ambiguous_owner")) {
		t.Fatalf("flat slice was allowed: %+v", p)
	}
	if err = s.ApplyRenamePlan(t.Context(), p.ID, nil); err == nil {
		t.Fatal("applied flat mixed-show slice")
	}
}

func TestRenameReviewExtrasClassificationBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{"arriving main", []string{"Old.mkv", "Sorted/2026/Extras/Independent.mkv"}},
		{"leaving main", []string{"Before/Old.mkv", "Before/Extras/Trailer.mkv"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, id := renameFixture(t, tc.files...)
			p, err := s.PreviewRenamePlan(t.Context(), id, "Sorted/2026/Film")
			if err != nil {
				t.Fatal(err)
			}
			assertRenameBlocked(t, s, p, "scope_changed")
		})
	}
}

func TestRenameReviewUnindexedExtras(t *testing.T) {
	s, _, root, id := renameFixture(t, "Before/Film.mkv")
	snapshotFixture(t, root, "Before/Other/Feature.mkv")
	snapshotFixture(t, root, "Before/Other/Extras/Trailer.mkv")
	p, err := s.PreviewRenamePlan(t.Context(), id, "After/New")
	if err != nil {
		t.Fatal(err)
	}
	assertRenameBlocked(t, s, p, "scope_changed")
	if _, err = os.Stat(filepath.Join(root, "Before/Other/Extras/Trailer.mkv")); err != nil {
		t.Fatal(err)
	}
}
