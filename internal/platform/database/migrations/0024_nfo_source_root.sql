-- Plan results retain the original source-relative path after relocation.
ALTER TABLE write_plans ADD COLUMN source_root TEXT;
UPDATE write_plans SET source_root = (
    SELECT CASE
        WHEN substr(media_path, -length(m.relative_path) - 1) = '/' || m.relative_path
        THEN coalesce(nullif(substr(media_path, 1, length(media_path) - length(m.relative_path) - 1), ''), '/')
        ELSE s.root_path
    END
    FROM media_items m JOIN sources s ON s.id = m.source_id
    WHERE m.id = write_plans.media_item_id
);
