ALTER TABLE rename_plans ADD COLUMN season_number INTEGER;
ALTER TABLE rename_plans ADD COLUMN episode_id INTEGER;
ALTER TABLE rename_plans ADD COLUMN baseline_json TEXT NOT NULL DEFAULT '{}';

-- Earlier previews did not capture the complete group or the source identity.
UPDATE rename_plans SET state='conflicted',has_conflicts=1,warnings_json='["source_changed"]'
WHERE state='previewed';
