CREATE TABLE source_relocations (
    source_id INTEGER PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
    job_id INTEGER NOT NULL REFERENCES jobs(id),
    old_root TEXT NOT NULL,
    new_root TEXT NOT NULL,
    root_identity TEXT NOT NULL,
    found INTEGER NOT NULL,
    absent INTEGER NOT NULL,
    examples TEXT NOT NULL
);
CREATE INDEX idx_missing_source_items ON media_items(source_id,id) WHERE missing=1;
ALTER TABLE jobs ADD COLUMN scan_added INTEGER;
ALTER TABLE jobs ADD COLUMN scan_restored INTEGER;
ALTER TABLE jobs ADD COLUMN scan_missing INTEGER;
