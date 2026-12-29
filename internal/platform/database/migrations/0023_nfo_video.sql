ALTER TABLE write_plans ADD COLUMN media_stat TEXT;

-- Before metadata baselines, only manual TV previews deferred the save.
UPDATE write_plans SET metadata_saved = 1
WHERE state = 'applied' OR (metadata_base IS NULL AND tv_edit_json IS NULL);

-- No earlier preview or retry can identify the original video.
UPDATE write_plans SET state = 'conflicted' WHERE state IN ('previewed', 'failed');
