ALTER TABLE scan_work_items ADD COLUMN media_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE scan_work_items ADD COLUMN scope TEXT NOT NULL DEFAULT '';

UPDATE scan_work_items
SET media_kind = CASE
        WHEN episode_id IS NOT NULL OR season_number IS NOT NULL OR show_id IS NOT NULL THEN 'tv'
        ELSE 'movie'
    END,
    scope = CASE
        -- episode_id is cleared when the indexed media row is deleted. The
        -- season number is retained and is the durable episode-level marker.
        WHEN episode_id IS NOT NULL OR season_number IS NOT NULL THEN 'episode'
        WHEN show_id IS NOT NULL THEN 'show'
        ELSE 'movie'
    END
WHERE media_kind = '' OR scope = '';
