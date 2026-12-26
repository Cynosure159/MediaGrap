package library

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mediagrap/mediagrap/internal/platform/database"
)

func catalogReadFixture(t *testing.T) (*Service, *sql.DB, Source, string) {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{root})
	source, err := service.CreateSource(t.Context(), "Synthetic", root)
	if err != nil {
		t.Fatal(err)
	}
	return service, db, source, root
}

func TestMovieCatalogUsesIndexedSidecarsWithoutDirectoryReads(t *testing.T) {
	service, dbFile, source, root := catalogReadFixture(t)
	movieDirectory := filepath.Join(root, "Movies")
	if err := os.Mkdir(movieDirectory, 0o750); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 50; index++ {
		relative := filepath.Join("Movies", fmt.Sprintf("Movie%02d.mkv", index))
		if err := os.WriteFile(filepath.Join(root, relative), []byte("synthetic movie"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := dbFile.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, source.ID, relative, fmt.Sprintf("Movie %02d", index), 100+index, "2026-01-01T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		mediaID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dbFile.ExecContext(t.Context(), `INSERT INTO sidecar_assets(media_item_id,relative_path,kind) VALUES(?,?,?)`, mediaID, filepath.Join("Movies", fmt.Sprintf("Movie%02d.nfo", index)), "nfo"); err != nil {
			t.Fatal(err)
		}
	}

	reads := map[string]int{}
	service.readDirectory = func(path string) ([]fs.DirEntry, error) {
		reads[path]++
		return os.ReadDir(path)
	}
	page, err := service.ListMedia(t.Context(), "", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 50 || len(page.Items) != 50 {
		t.Fatalf("catalog page: total=%d items=%d", page.Total, len(page.Items))
	}
	if len(page.Items[0].Sidecars) != 1 || page.Items[0].Sidecars[0].Kind != "nfo" {
		t.Fatalf("indexed sidecars missing: %+v", page.Items[0].Sidecars)
	}
	if len(reads) != 0 {
		t.Fatalf("movie catalog enumerated media directories: %v", reads)
	}
}

func TestTVShowDetailSharesOneSnapshotPerDirectory(t *testing.T) {
	service, dbFile, source, root := catalogReadFixture(t)
	showRelative := filepath.Join("Shows", "Synthetic Show")
	seasonRelative := filepath.Join(showRelative, "Season 01")
	seasonDirectory := filepath.Join(root, seasonRelative)
	if err := os.MkdirAll(seasonDirectory, 0o750); err != nil {
		t.Fatal(err)
	}
	result, err := dbFile.ExecContext(t.Context(), `INSERT INTO tv_shows(source_id,relative_path,title_hint,year_hint) VALUES(?,?,?,?)`, source.ID, showRelative, "Synthetic Show", 2026)
	if err != nil {
		t.Fatal(err)
	}
	showID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	result, err = dbFile.ExecContext(t.Context(), `INSERT INTO tv_seasons(show_id,season_number) VALUES(?,?)`, showID, 1)
	if err != nil {
		t.Fatal(err)
	}
	seasonID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	for episode := 1; episode <= 120; episode++ {
		relative := filepath.Join(seasonRelative, fmt.Sprintf("Synthetic.Show.S01E%02d.mkv", episode))
		if err := os.WriteFile(filepath.Join(root, relative), []byte("synthetic episode"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := dbFile.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, source.ID, relative, fmt.Sprintf("Episode %03d", episode), 200+episode, "2026-01-01T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		mediaID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dbFile.ExecContext(t.Context(), `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,?,?,?,?,?,?)`, mediaID, showID, seasonID, 1, episode, episode, fmt.Sprintf("Episode %03d", episode)); err != nil {
			t.Fatal(err)
		}
	}

	reads := map[string]int{}
	service.readDirectory = func(path string) ([]fs.DirEntry, error) {
		reads[path]++
		return os.ReadDir(path)
	}
	detail, err := service.TVShow(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Episodes) != 120 {
		t.Fatalf("episode count=%d", len(detail.Episodes))
	}
	wantReads := map[string]int{
		filepath.Join(root, showRelative):   1,
		filepath.Join(root, seasonRelative): 1,
	}
	if !reflect.DeepEqual(reads, wantReads) {
		t.Fatalf("TV detail directory enumeration budget: got %v want %v", reads, wantReads)
	}
}

func TestTVShowDetailOrdersDuplicateEpisodesByRelativePath(t *testing.T) {
	service, dbFile, source, root := catalogReadFixture(t)
	showRelative := filepath.Join("Shows", "Synthetic Show")
	seasonRelative := filepath.Join(showRelative, "Season 01")
	if err := os.MkdirAll(filepath.Join(root, seasonRelative), 0o750); err != nil {
		t.Fatal(err)
	}
	result, err := dbFile.ExecContext(t.Context(), `INSERT INTO tv_shows(source_id,relative_path,title_hint,year_hint) VALUES(?,?,?,?)`, source.ID, showRelative, "Synthetic Show", 2026)
	if err != nil {
		t.Fatal(err)
	}
	showID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	result, err = dbFile.ExecContext(t.Context(), `INSERT INTO tv_seasons(show_id,season_number) VALUES(?,?)`, showID, 1)
	if err != nil {
		t.Fatal(err)
	}
	seasonID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"z-show.S01E01.mkv", "a-show.S01E01.mkv"} {
		relative := filepath.Join(seasonRelative, filename)
		if err := os.WriteFile(filepath.Join(root, relative), []byte("synthetic episode"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := dbFile.ExecContext(t.Context(), `INSERT INTO media_items(source_id,relative_path,title_hint,file_size,modified_at) VALUES(?,?,?,?,?)`, source.ID, relative, filename, 200, "2026-01-01T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		mediaID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dbFile.ExecContext(t.Context(), `INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint) VALUES(?,?,?,?,?,?,?)`, mediaID, showID, seasonID, 1, 1, 1, filename); err != nil {
			t.Fatal(err)
		}
	}

	detail, err := service.repo.GetTVShowDetail(t.Context(), showID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Episodes) != 2 {
		t.Fatalf("episode count=%d", len(detail.Episodes))
	}
	if detail.Episodes[0].RelativePath != filepath.Join(seasonRelative, "a-show.S01E01.mkv") || detail.Episodes[1].RelativePath != filepath.Join(seasonRelative, "z-show.S01E01.mkv") {
		t.Fatalf("duplicate episode order: %q then %q", detail.Episodes[0].RelativePath, detail.Episodes[1].RelativePath)
	}
}
