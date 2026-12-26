ALTER TABLE tv_artwork_plan_assets ADD COLUMN target_size INTEGER NOT NULL DEFAULT -1;
ALTER TABLE tv_artwork_plan_assets ADD COLUMN target_modified_at INTEGER NOT NULL DEFAULT -1;
