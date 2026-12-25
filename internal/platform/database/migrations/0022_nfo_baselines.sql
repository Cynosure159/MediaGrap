CREATE TABLE write_plans_new (
    id TEXT PRIMARY KEY,
    media_item_id INTEGER NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    target_path TEXT NOT NULL,
    content TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('previewed', 'applied', 'conflicted', 'failed', 'needs_review')),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    applied_at TEXT,
    tv_edit_json TEXT,
    movie_edit_json TEXT,
    media_path TEXT,
    original TEXT,
    metadata_base TEXT,
    metadata_saved INTEGER NOT NULL DEFAULT 0
);

INSERT INTO write_plans_new(id, media_item_id, target_path, content, state, created_at, applied_at, tv_edit_json)
SELECT id, media_item_id, target_path, content, state, created_at, applied_at, tv_edit_json FROM write_plans;

DROP TABLE write_plans;
ALTER TABLE write_plans_new RENAME TO write_plans;
CREATE INDEX idx_write_plans_media_item ON write_plans(media_item_id, created_at DESC);
