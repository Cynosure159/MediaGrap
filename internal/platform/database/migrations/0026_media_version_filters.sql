CREATE TABLE media_version_filters (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    has_chinese_audio INTEGER NOT NULL DEFAULT 0 CHECK(has_chinese_audio IN (0, 1)),
    missing_chinese_subtitles INTEGER NOT NULL DEFAULT 0 CHECK(missing_chinese_subtitles IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(user_id, name)
);

CREATE INDEX idx_media_version_filters_user ON media_version_filters(user_id, updated_at DESC, id DESC);
