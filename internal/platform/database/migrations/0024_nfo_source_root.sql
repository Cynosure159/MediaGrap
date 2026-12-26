-- Plan results retain the original source-relative path after relocation.
ALTER TABLE write_plans ADD COLUMN source_root TEXT;
UPDATE write_plans SET source_root = (
    SELECT s.root_path FROM media_items m JOIN sources s ON s.id = m.source_id
    WHERE m.id = write_plans.media_item_id
);
