CREATE TABLE scan_work_items (
    id INTEGER PRIMARY KEY,
    scan_job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    media_item_id INTEGER REFERENCES media_items(id) ON DELETE SET NULL,
    show_id INTEGER REFERENCES tv_shows(id) ON DELETE SET NULL,
    episode_id INTEGER REFERENCES media_items(id) ON DELETE SET NULL,
    season_number INTEGER,
    change_type TEXT NOT NULL CHECK(change_type IN ('added', 'restored', 'missing', 'updated')),
    reasons_json TEXT NOT NULL DEFAULT '[]',
    affected_files_json TEXT NOT NULL DEFAULT '[]',
    next_action TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'completed', 'snoozed', 'ignored', 'failed', 'needs_review')),
    attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt >= 0),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TEXT,
    UNIQUE(scan_job_id, media_item_id, change_type)
);

CREATE INDEX scan_work_items_job ON scan_work_items(scan_job_id, id);
CREATE INDEX scan_work_items_source_status ON scan_work_items(source_id, status, id);
CREATE INDEX scan_work_items_media ON scan_work_items(media_item_id, id DESC);
