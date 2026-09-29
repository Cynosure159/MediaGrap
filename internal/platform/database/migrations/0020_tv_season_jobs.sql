CREATE TABLE tv_season_jobs (
    job_id INTEGER PRIMARY KEY REFERENCES jobs(id),
    source_id INTEGER NOT NULL,
    show_id INTEGER NOT NULL,
    identity_invalidated INTEGER NOT NULL DEFAULT 0 CHECK(identity_invalidated IN (0,1)),
    season_number INTEGER NOT NULL CHECK(season_number >= 0),
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    execution_active INTEGER NOT NULL DEFAULT 0 CHECK(execution_active IN (0,1))
);
CREATE INDEX tv_season_jobs_scope ON tv_season_jobs(show_id, season_number, job_id DESC);
CREATE TABLE tv_season_job_targets (
    job_id INTEGER NOT NULL REFERENCES tv_season_jobs(job_id),
    target_id INTEGER NOT NULL,
    media_item_id INTEGER NOT NULL,
    identity_invalidated INTEGER NOT NULL DEFAULT 0 CHECK(identity_invalidated IN (0,1)),
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','running','succeeded','failed','needs_review')),
    attempt INTEGER NOT NULL DEFAULT 0,
    metadata_saved INTEGER NOT NULL DEFAULT 0,
    nfo_written INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(job_id, target_id)
);
CREATE INDEX tv_season_jobs_source ON tv_season_jobs(source_id);
CREATE INDEX tv_season_job_targets_media ON tv_season_job_targets(media_item_id);

-- Retain results without retaining a deletion-blocking reference to the catalog.
-- Reusing an integer catalog ID must never revive a frozen authorization.
CREATE TRIGGER tv_season_jobs_source_deleted BEFORE DELETE ON sources BEGIN
    UPDATE tv_season_jobs SET identity_invalidated=1 WHERE source_id=OLD.id;
END;
CREATE TRIGGER tv_season_jobs_show_deleted BEFORE DELETE ON tv_shows BEGIN
    UPDATE tv_season_jobs SET identity_invalidated=1 WHERE show_id=OLD.id;
END;
CREATE TRIGGER tv_season_jobs_media_deleted BEFORE DELETE ON media_items BEGIN
    UPDATE tv_season_job_targets SET identity_invalidated=1 WHERE media_item_id=OLD.id;
END;
