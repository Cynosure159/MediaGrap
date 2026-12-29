package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestOpenAndMigrate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test_migrate.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := t.Context()
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	// Verify schema_migrations table exists and has entries
	var count int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if count == 0 {
		t.Fatal("expected migrations to be recorded in schema_migrations")
	}

	// Idempotency check: running Migrate again should succeed without applying anything new
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	var count2 int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&count2)
	if err != nil || count2 != count {
		t.Fatalf("expected same migration count %d, got %d (err: %v)", count, count2, err)
	}
}

func openBeforeMigration(t *testing.T, version string) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err = db.Exec(`CREATE TABLE schema_migrations(version TEXT PRIMARY KEY,applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= version {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO schema_migrations(version,applied_at) VALUES(?,datetime('now'))`, entry.Name()); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestIntegrationUpgradePreservesExistingJobsWithoutBackfill(t *testing.T) {
	db := openBeforeMigration(t, "0017")
	if _, err := db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(42,'scan','succeeded','{"original":true}')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var payload, state string
	var version, count int
	if err := db.QueryRow(`SELECT payload,state,event_version FROM jobs WHERE id=42`).Scan(&payload, &state, &version); err != nil {
		t.Fatal(err)
	}
	if payload != `{"original":true}` || state != "succeeded" || version != 0 {
		t.Fatal("legacy job changed")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM system_events`).Scan(&count); err != nil || count != 0 {
		t.Fatal("migration backfilled events")
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
}

func TestScanFingerprintMigrationPreservesLegacyRows(t *testing.T) {
	db := openBeforeMigration(t, "0019")
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/fixture'); INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at,last_seen_at) VALUES(1,1,'Movie.mkv','Legacy',7,'old','old'); INSERT INTO media_metadata(media_item_id,provider,title) VALUES(1,'nfo','Saved title')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(2,1,'Show','Show');
		INSERT INTO tv_seasons(id,show_id,season_number) VALUES(3,2,0);
		INSERT INTO write_plans(id,media_item_id,target_path,content,state) VALUES('old',1,'Movie.nfo','existing','previewed');
	`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var preserved bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM tv_seasons WHERE id=3 AND show_id=2 AND season_number=0 AND title='' AND overview='')
		AND EXISTS(SELECT 1 FROM write_plans WHERE id='old' AND content='existing' AND state='conflicted' AND metadata_saved=1 AND tv_edit_json IS NULL)`).Scan(&preserved); err != nil || !preserved {
		t.Fatalf("legacy season or write plan changed: %v", err)
	}
	var title, fingerprint, nfoFingerprint, seen string
	if err := db.QueryRow(`SELECT meta.title,m.scan_fingerprint,m.nfo_fingerprint,m.last_seen_at FROM media_items m JOIN media_metadata meta ON meta.media_item_id=m.id WHERE m.id=1`).Scan(&title, &fingerprint, &nfoFingerprint, &seen); err != nil || title != "Saved title" || fingerprint != "" || nfoFingerprint != "" || seen != "old" {
		t.Fatalf("legacy row changed: %q %q %q %q %v", title, fingerprint, nfoFingerprint, seen, err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
}

func TestNFOUpgradePreservesSaveStatusAndExpiresPendingPlans(t *testing.T) {
	db := openBeforeMigration(t, "0022")
	if _, err := db.Exec(`
		INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/fixture');
		INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie.mkv','Legacy',7,'old');
		INSERT INTO write_plans(id,media_item_id,target_path,content,state,tv_edit_json) VALUES
			('movie',1,'Movie.nfo','movie','previewed',NULL),
			('applied',1,'tvshow.nfo','saved','applied','{"kind":"show","showId":1}'),
			('tv',1,'tvshow.nfo','draft','previewed','{"kind":"show","showId":1}');
	`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		id, state string
		saved     bool
	}{
		{"movie", "conflicted", true},
		{"applied", "applied", true},
		{"tv", "conflicted", false},
	} {
		var state string
		var saved bool
		err := db.QueryRow("SELECT state,metadata_saved FROM write_plans WHERE id=?", want.id).Scan(&state, &saved)
		if err != nil || state != want.state || saved != want.saved {
			t.Fatalf("plan %s: state=%q saved=%v err=%v", want.id, state, saved, err)
		}
	}
}

func TestNFOUpgradeExpiresPlansWithoutVideoStat(t *testing.T) {
	db := openBeforeMigration(t, "0023")
	if _, err := db.Exec(`
		INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/fixture');
		INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie.mkv','Legacy',7,'old');
		INSERT INTO write_plans(id,media_item_id,target_path,content,state,metadata_base,metadata_saved) VALUES
			('draft',1,'Movie.nfo','draft','previewed','{}',0),
			('retry',1,'Movie.nfo','saved','failed','{}',1);
	`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var expired int
	if err := db.QueryRow(`SELECT count(*) FROM write_plans WHERE state='conflicted' AND metadata_saved=(id='retry')`).Scan(&expired); err != nil || expired != 2 {
		t.Fatalf("expected both plans expired with their original save status, got %d: %v", expired, err)
	}
}

func TestNFOUpgradeRetainsOriginalSourceRoot(t *testing.T) {
	db := openBeforeMigration(t, "0024")
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/library');
        INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'North/North.mkv','North',7,'old');
        INSERT INTO write_plans(id,media_item_id,target_path,content,state,metadata_saved)
        VALUES('retry',1,'/library/North/movie.nfo','saved','failed',1)`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var root string
	if err := db.QueryRow(`SELECT source_root FROM write_plans WHERE id='retry' AND state='failed' AND metadata_saved=1`).Scan(&root); err != nil || root != "/library" {
		t.Fatalf("upgraded plan root %q: %v", root, err)
	}
}

func TestNFOUpgradeAfterSourceRelocation(t *testing.T) {
	db := openBeforeMigration(t, "0024")
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/new');
        INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at)
            VALUES(1,1,'雾中/Season 01/E01.mkv','One',7,'old'),(2,1,'雾中/Season 02/E01.mkv','Two',7,'old');
        INSERT INTO write_plans(id,media_item_id,target_path,media_path,content,state,metadata_saved)
            SELECT id,id,'/old/' || replace(relative_path,'E01.mkv','season.nfo'),'/old/' || relative_path,'saved','conflicted',1 FROM media_items`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var count int
	err := db.QueryRow(`SELECT count(DISTINCT substr(target_path,length(source_root)+2)) FROM write_plans
        WHERE source_root='/old' AND state='conflicted' AND metadata_saved=1`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("original season paths: count=%d, err=%v", count, err)
	}
}

func TestRenameUpgradeExpiresIncompletePreviews(t *testing.T) {
	db := openBeforeMigration(t, "0025")
	if _, err := db.Exec(`INSERT INTO rename_plans(id,pattern,state) VALUES
		('old','Title','previewed'),('done','Film','applied')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var matched int
	err := db.QueryRow(`SELECT COUNT(*) FROM rename_plans
		WHERE (id='old' AND state='conflicted' AND has_conflicts=1 AND warnings_json='["source_changed"]')
		OR (id='done' AND state='applied' AND has_conflicts=0)`).Scan(&matched)
	if err != nil || matched != 2 {
		t.Fatalf("upgraded rename plans: count=%d err=%v", matched, err)
	}
}

func TestScanWorkScopeMigrationPreservesDeletedTVEpisode(t *testing.T) {
	db := openBeforeMigration(t, "0027")
	if _, err := db.Exec(`
		INSERT INTO sources(id,name,root_path) VALUES(1,'legacy','/fixture');
		INSERT INTO jobs(id,kind,source_id,state) VALUES(2,'scan',1,'succeeded');
		INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(3,1,'Show','Show');
		INSERT INTO tv_seasons(id,show_id,season_number) VALUES(4,3,1);
		INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at)
			VALUES(5,1,'Show/S01E01.mkv','Episode',7,'old');
		INSERT INTO tv_episodes(media_item_id,show_id,season_id,season_number,episode_start,episode_end,title_hint)
			VALUES(5,3,4,1,1,1,'Episode');
		INSERT INTO scan_work_items(id,scan_job_id,source_id,media_item_id,show_id,episode_id,season_number,change_type,reasons_json,affected_files_json,next_action,status)
			VALUES(6,2,1,5,3,5,1,'missing','["missing"]','["Show/S01E01.mkv"]','verify_source','pending');
		DELETE FROM media_items WHERE id=5;
	`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var mediaKind, scope string
	var showID, episodeID sql.NullInt64
	var season int
	if err := db.QueryRow(`SELECT media_kind,scope,show_id,episode_id,season_number FROM scan_work_items WHERE id=6`).Scan(&mediaKind, &scope, &showID, &episodeID, &season); err != nil {
		t.Fatal(err)
	}
	if mediaKind != "tv" || scope != "episode" || !showID.Valid || showID.Int64 != 3 || episodeID.Valid || season != 1 {
		t.Fatalf("deleted TV episode lost its scope: kind=%q scope=%q show=%v episode=%v season=%d", mediaKind, scope, showID, episodeID, season)
	}
}
