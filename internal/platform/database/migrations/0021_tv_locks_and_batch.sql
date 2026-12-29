ALTER TABLE tv_metadata ADD COLUMN locked_fields_json TEXT NOT NULL DEFAULT '[]';

CREATE TABLE tv_batch_plans (
    id TEXT PRIMARY KEY,
    state TEXT NOT NULL CHECK(state IN ('previewed','queued','expired','conflicted')),
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TEXT NOT NULL
);

CREATE TABLE tv_batch_plan_targets (
    plan_id TEXT NOT NULL REFERENCES tv_batch_plans(id) ON DELETE CASCADE,
    target_id INTEGER NOT NULL,
    show_id INTEGER NOT NULL,
    media_item_id INTEGER NOT NULL DEFAULT 0,
    target_kind TEXT NOT NULL CHECK(target_kind IN ('nfo','artwork')),
    asset_kind TEXT NOT NULL DEFAULT '',
    scope TEXT NOT NULL DEFAULT 'show' CHECK(scope IN ('show','season','episode')),
    season_number INTEGER NOT NULL DEFAULT -1 CHECK(season_number >= -1),
    episode_number INTEGER NOT NULL DEFAULT -1 CHECK(episode_number >= -1),
    target_path TEXT NOT NULL,
    source_url TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    provider_asset_id TEXT NOT NULL DEFAULT '',
    mime_type TEXT NOT NULL DEFAULT '',
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'executable' CHECK(status IN ('executable','conflict')),
    conflict_code TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(plan_id, target_id)
);
CREATE INDEX tv_batch_plan_targets_plan ON tv_batch_plan_targets(plan_id, status, target_id);

CREATE TABLE tv_batch_jobs (
    job_id INTEGER PRIMARY KEY REFERENCES jobs(id),
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    identity_invalidated INTEGER NOT NULL DEFAULT 0 CHECK(identity_invalidated IN (0,1)),
    execution_active INTEGER NOT NULL DEFAULT 0 CHECK(execution_active IN (0,1))
);

CREATE TABLE tv_batch_job_targets (
    job_id INTEGER NOT NULL REFERENCES tv_batch_jobs(job_id) ON DELETE CASCADE,
    target_id INTEGER NOT NULL,
    show_id INTEGER NOT NULL,
    media_item_id INTEGER NOT NULL DEFAULT 0,
    target_kind TEXT NOT NULL CHECK(target_kind IN ('nfo','artwork')),
    asset_kind TEXT NOT NULL DEFAULT '',
    scope TEXT NOT NULL DEFAULT 'show' CHECK(scope IN ('show','season','episode')),
    season_number INTEGER NOT NULL DEFAULT -1 CHECK(season_number >= -1),
    episode_number INTEGER NOT NULL DEFAULT -1 CHECK(episode_number >= -1),
    target_path TEXT NOT NULL,
    source_url TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    provider_asset_id TEXT NOT NULL DEFAULT '',
    mime_type TEXT NOT NULL DEFAULT '',
    snapshot_json TEXT NOT NULL,
    snapshot_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','running','succeeded','failed','needs_review')),
    attempt INTEGER NOT NULL DEFAULT 0,
    metadata_saved INTEGER NOT NULL DEFAULT 0,
    nfo_written INTEGER NOT NULL DEFAULT 0,
    image_written INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    content_hash TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(job_id, target_id)
);

CREATE INDEX tv_batch_job_targets_job_status ON tv_batch_job_targets(job_id, status, target_id);
CREATE INDEX tv_batch_job_targets_show ON tv_batch_job_targets(show_id, job_id);

CREATE TRIGGER tv_batch_jobs_source_deleted BEFORE DELETE ON sources BEGIN
    UPDATE tv_batch_jobs SET identity_invalidated=1 WHERE job_id IN (SELECT j.id FROM jobs j WHERE j.source_id=OLD.id);
END;
CREATE TRIGGER tv_batch_jobs_show_deleted BEFORE DELETE ON tv_shows BEGIN
    UPDATE tv_batch_jobs SET identity_invalidated=1 WHERE job_id IN (SELECT job_id FROM tv_batch_job_targets WHERE show_id=OLD.id);
END;
CREATE TRIGGER tv_batch_jobs_media_deleted BEFORE DELETE ON media_items BEGIN
    UPDATE tv_batch_jobs SET identity_invalidated=1 WHERE job_id IN (SELECT job_id FROM tv_batch_job_targets WHERE media_item_id=OLD.id);
END;
