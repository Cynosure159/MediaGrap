package library

import (
	"fmt"
	"github.com/mediagrap/mediagrap/internal/platform/database"
	"path/filepath"
	"testing"
)

func TestCatalogBatchesHaveStableOrderAndGlobalFilters(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	s := NewService(db, []string{root})
	source, err := s.CreateSource(t.Context(), "Fixture", root)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 137; i++ {
		quality := "1080p"
		if i%2 == 0 {
			quality = "4k"
		}
		relativePath := fmt.Sprintf("Movie%03d.%s.mkv", i, quality)
		_, err = db.Exec(`INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at,year_hint) VALUES(?,?,?,?,?,?)`, source.ID, relativePath, "Same title", i, "now", 1900+i)
		if err != nil {
			t.Fatal(err)
		}
	}
	seen := map[int64]bool{}
	for page := 1; page <= 3; page++ {
		result, err := s.ListMedia(t.Context(), "", page, 50)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != 137 {
			t.Fatal(result.Total)
		}
		for _, item := range result.Items {
			if seen[item.ID] {
				t.Fatal("duplicate", item.ID)
			}
			seen[item.ID] = true
		}
	}
	if len(seen) != 137 {
		t.Fatal(len(seen))
	}
	result, err := s.ListMedia(t.Context(), "", 1, 50, CatalogOptions{Filter: "4k", Sort: "size"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 68 || result.Items[0].FileSize != 136 {
		t.Fatalf("bad global filter/order: total=%d first=%+v", result.Total, result.Items[0])
	}
	result, err = s.ListMedia(t.Context(), "", 1, 50, CatalogOptions{Sort: "year"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Items[0].FileSize != 137 {
		t.Fatal("not globally sorted")
	}
	id := result.Items[0].ID
	if _, err := db.Exec(`UPDATE media_items SET year_hint=2049 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_metadata(media_item_id,title,year) VALUES(?,'Blade Runner 2049',2017)`, id); err != nil {
		t.Fatal(err)
	}
	result, err = s.ListMedia(t.Context(), "", 1, 50, CatalogOptions{Sort: "year"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Items[0].ID == id {
		t.Fatal("sorted by filename year instead of metadata year")
	}
	for index, path := range []string{"Movie/POSTER.WEBP", "folder.jpg", "Other/cover.JPEG", "Only/fanart.jpg"} {
		if _, err := db.Exec(`INSERT INTO sidecar_assets(media_item_id, relative_path, kind) VALUES(?, ?, 'image')`, index+1, path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE media_metadata SET poster_url='https://example.invalid/poster' WHERE media_item_id=?`, id); err != nil {
		t.Fatal(err)
	}
	missing, err := s.ListMedia(t.Context(), "", 1, 50, CatalogOptions{Filter: "poster_missing"})
	if err != nil || missing.Total != 134 || len(missing.Items) == 0 {
		t.Fatalf("missing posters: total=%d items=%v err=%v", missing.Total, missing.Items, err)
	}
	missingIDs := map[int64]bool{}
	for _, item := range missing.Items {
		missingIDs[item.ID] = true
	}
	if !missingIDs[4] || !missingIDs[id] {
		t.Fatalf("poster_missing omitted expected local or remote-poster item: %v", missingIDs)
	}
	found := false
	for _, item := range result.Items {
		if item.ID == id {
			found = true
			if item.Year == nil || *item.Year != 2017 || item.YearHint == nil || *item.YearHint != 2049 {
				t.Fatalf("metadata year or original hint lost: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("expected metadata-year item in first batch")
	}
}
