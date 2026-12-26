package library

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mediagrap/mediagrap/internal/jobs"
	"github.com/mediagrap/mediagrap/internal/platform/database"
)

type refreshRecorder struct {
	media []int64
	shows []int64
}

func (r *refreshRecorder) RefreshMediaItems(_ context.Context, ids []int64) error {
	r.media = append(r.media, ids...)
	return nil
}

func (r *refreshRecorder) RefreshTVShow(_ context.Context, id int64) error {
	r.shows = append(r.shows, id)
	return nil
}

func refreshFixture(t *testing.T) (*Service, *refreshRecorder) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "refresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`INSERT INTO sources(id,name,root_path) VALUES(1,'Media','/media')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_items(id,source_id,relative_path,title_hint,file_size,modified_at) VALUES(1,1,'Movie.mkv','Movie',1,'2026')`); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, []string{"/media"})
	recorder := &refreshRecorder{}
	service.mediaRefresher = recorder
	return service, recorder
}

func insertRefreshJob(t *testing.T, service *Service, id int64, kind, state, payload string) jobs.Job {
	t.Helper()
	if _, err := service.db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(?,?,?,?)`, id, kind, state, payload); err != nil {
		t.Fatal(err)
	}
	return jobs.Job{ID: id, Kind: kind, State: state, Payload: payload}
}

func TestRefreshIgnoresFailedArtworkWithoutPublication(t *testing.T) {
	service, recorder := refreshFixture(t)
	if _, err := service.db.Exec(`INSERT INTO artwork_plans(id,media_item_id,state) VALUES('art-plan',1,'failed')`); err != nil {
		t.Fatal(err)
	}
	job := insertRefreshJob(t, service, 1, "artwork_download", jobs.StateFailed, `{"planId":"art-plan"}`)
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.media) != 0 {
		t.Fatalf("failed artwork without publication refreshed %v", recorder.media)
	}
}

func TestRefreshesPartialArtworkPublicationAfterCancellation(t *testing.T) {
	service, recorder := refreshFixture(t)
	if _, err := service.db.Exec(`INSERT INTO artwork_plans(id,media_item_id,state) VALUES('art-plan',1,'running')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO audit_entries(action,media_item_id,target_path,detail) VALUES('artwork.apply',1,'/media/poster.jpg','Artwork created atomically plan=art-plan')`); err != nil {
		t.Fatal(err)
	}
	job := insertRefreshJob(t, service, 1, "artwork_download", jobs.StateCancelled, `{"planId":"art-plan"}`)
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.media) != 1 || recorder.media[0] != 1 {
		t.Fatalf("partial artwork refresh %v", recorder.media)
	}
}

func TestRefreshTVJobsOnlyWhenAWriteWasPublished(t *testing.T) {
	service, recorder := refreshFixture(t)
	if _, err := service.db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(2,1,'Show','Show')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_artwork_plans(id,show_id,state) VALUES('tv-art-plan',2,'failed')`); err != nil {
		t.Fatal(err)
	}
	job := insertRefreshJob(t, service, 2, "tv_artwork_download", jobs.StateFailed, `{"planId":"tv-art-plan"}`)
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.shows) != 0 {
		t.Fatalf("failed TV artwork without publication refreshed %v", recorder.shows)
	}
	if _, err := service.db.Exec(`INSERT INTO audit_entries(action,show_id,target_path,detail) VALUES('tv.artwork.apply',2,'/media/Show/poster.jpg','TV artwork created atomically plan=tv-art-plan')`); err != nil {
		t.Fatal(err)
	}
	job.State = jobs.StateInterrupted
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.shows) != 1 || recorder.shows[0] != 2 {
		t.Fatalf("partial TV artwork refresh %v", recorder.shows)
	}
}

func TestRefreshSeasonAndAutomationPartialWrites(t *testing.T) {
	service, recorder := refreshFixture(t)
	if _, err := service.db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(2,1,'Show','Show')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(2,'tv_season_scrape','cancelled','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_season_jobs(job_id,source_id,show_id,season_number,snapshot_json,snapshot_hash) VALUES(2,1,2,1,'{}','hash')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_season_job_targets(job_id,target_id,media_item_id,snapshot_json,snapshot_hash,status) VALUES(2,1,1,'{}','hash','failed')`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateCancelled})
	if len(recorder.shows) != 0 {
		t.Fatalf("failed season without publication refreshed %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_season_job_targets SET status='needs_review',error_code='intent_commit_failed' WHERE job_id=2 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateInterrupted})
	if len(recorder.shows) != 0 {
		t.Fatalf("intent commit failure refreshed %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_season_job_targets SET status='needs_review',error_code='interrupted_intent' WHERE job_id=2 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateInterrupted})
	if len(recorder.shows) != 0 {
		t.Fatalf("interrupted intent refreshed %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_season_job_targets SET status='needs_review',error_code='publication_uncertain' WHERE job_id=2 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateInterrupted})
	if len(recorder.shows) != 1 || recorder.shows[0] != 2 {
		t.Fatalf("partial season publication refresh %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_season_job_targets SET status='succeeded',nfo_written=1,error_code='' WHERE job_id=2 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateInterrupted})
	if len(recorder.shows) != 2 || recorder.shows[1] != 2 {
		t.Fatalf("successful season refresh %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_season_job_targets SET status='needs_review',nfo_written=0,error_code='unresolved_intent' WHERE job_id=2 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 2, Kind: "tv_season_scrape", State: jobs.StateInterrupted})
	if len(recorder.shows) != 3 || recorder.shows[2] != 2 {
		t.Fatalf("unresolved publication refresh %v", recorder.shows)
	}

	if _, err := service.db.Exec(`INSERT INTO users(id,username,password_hash) VALUES(1,'admin','hash')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO api_tokens(id,name,owner_user_id,token_prefix,token_hash,scopes_json,source_ids_json,expires_at,created_at) VALUES('token','fixture',1,'test',X'42','[]','[1]',0,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(3,'automation_apply','failed','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO automation_plans(id,token_id,source_id,media_id,kind,digest,operations_json,state,created_at,expires_at,job_id,root_identity,metadata_digest) VALUES('auto-plan','token',1,1,'write','','[]','partial',0,0,3,'','')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO automation_operations(plan_id,operation_index,state,updated_at) VALUES('auto-plan',0,'pending',0)`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 3, Kind: "automation_apply", State: jobs.StateFailed})
	if len(recorder.media) != 0 {
		t.Fatalf("automation without done operation refreshed %v", recorder.media)
	}
	if _, err := service.db.Exec(`UPDATE automation_operations SET state='done' WHERE plan_id='auto-plan'`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 3, Kind: "automation_apply", State: jobs.StateCancelled})
	if len(recorder.media) != 1 || recorder.media[0] != 1 {
		t.Fatalf("automation partial refresh %v", recorder.media)
	}
}

func TestRefreshRenameRequiresPublishedItem(t *testing.T) {
	service, recorder := refreshFixture(t)
	items, _ := json.Marshal([]map[string]any{{"mediaItemId": 1, "currentPath": "Movie.mkv", "plannedPath": "Renamed.mkv", "operation": "rename", "status": "needs_review"}})
	if _, err := service.db.Exec(`INSERT INTO rename_plans(id,media_item_id,pattern,state,items_json) VALUES('rename-plan',1,'Title','needs_review',?)`, string(items)); err != nil {
		t.Fatal(err)
	}
	job := insertRefreshJob(t, service, 4, "rename_execute", jobs.StateCancelled, `{"planId":"rename-plan"}`)
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.media) != 0 {
		t.Fatalf("unpublished rename refreshed %v", recorder.media)
	}
	if _, err := service.db.Exec(`UPDATE media_items SET relative_path='Renamed.mkv' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), job)
	if len(recorder.media) != 1 || recorder.media[0] != 1 {
		t.Fatalf("published rename refresh %v", recorder.media)
	}
}

func TestRefreshTVBatchOnlyAfterPublication(t *testing.T) {
	service, recorder := refreshFixture(t)
	if _, err := service.db.Exec(`INSERT INTO tv_shows(id,source_id,relative_path,title_hint) VALUES(2,1,'Show','Show')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO jobs(id,kind,state,payload) VALUES(5,'tv_batch_fill','failed','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_batch_jobs(job_id,snapshot_json,snapshot_hash) VALUES(5,'{}','hash')`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`INSERT INTO tv_batch_job_targets(job_id,target_id,show_id,target_kind,target_path,snapshot_json,snapshot_hash,status) VALUES(5,1,2,'nfo','Show/tvshow.nfo','{}','hash','failed')`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 5, Kind: "tv_batch_fill", State: jobs.StateFailed})
	if len(recorder.shows) != 0 {
		t.Fatalf("failed TV batch without publication refreshed %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_batch_job_targets SET status='needs_review',error_code='publication_uncertain' WHERE job_id=5 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 5, Kind: "tv_batch_fill", State: jobs.StateInterrupted})
	if len(recorder.shows) != 1 || recorder.shows[0] != 2 {
		t.Fatalf("publication-uncertain TV batch did not refresh %v", recorder.shows)
	}
	if _, err := service.db.Exec(`UPDATE tv_batch_job_targets SET error_code='result_commit_failed' WHERE job_id=5 AND target_id=1`); err != nil {
		t.Fatal(err)
	}
	service.refreshCompletedJob(t.Context(), jobs.Job{ID: 5, Kind: "tv_batch_fill", State: jobs.StateFailed})
	if len(recorder.shows) != 2 || recorder.shows[1] != 2 {
		t.Fatalf("result-commit failure did not refresh %v", recorder.shows)
	}
}
