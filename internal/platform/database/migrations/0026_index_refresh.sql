ALTER TABLE sidecar_assets ADD COLUMN valid INTEGER NOT NULL DEFAULT 1 CHECK(valid IN (0, 1));

ALTER TABLE write_plans ADD COLUMN index_state TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE write_plans ADD COLUMN index_error TEXT NOT NULL DEFAULT '';

ALTER TABLE artwork_plans ADD COLUMN index_state TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE artwork_plans ADD COLUMN index_error TEXT NOT NULL DEFAULT '';

ALTER TABLE tv_artwork_plans ADD COLUMN index_state TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE tv_artwork_plans ADD COLUMN index_error TEXT NOT NULL DEFAULT '';

ALTER TABLE rename_plans ADD COLUMN index_state TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE rename_plans ADD COLUMN index_error TEXT NOT NULL DEFAULT '';
