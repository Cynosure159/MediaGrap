ALTER TABLE sources ADD COLUMN source_type TEXT NOT NULL DEFAULT 'mixed' CHECK(source_type IN ('mixed', 'movie', 'tv'));

ALTER TABLE media_items ADD COLUMN classification_source_type TEXT NOT NULL DEFAULT 'mixed' CHECK(classification_source_type IN ('mixed', 'movie', 'tv'));

CREATE TABLE source_exclusion_rules (
    id INTEGER PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    match_kind TEXT NOT NULL CHECK(match_kind IN ('path', 'name')),
    pattern TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(source_id, match_kind, pattern)
);
CREATE INDEX idx_source_exclusion_rules_source ON source_exclusion_rules(source_id, match_kind, pattern);

CREATE TABLE tv_discovery_candidates (
    media_item_id INTEGER PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    show_path TEXT NOT NULL,
    show_title TEXT NOT NULL,
    show_year INTEGER,
    season_number INTEGER NOT NULL CHECK(season_number >= 0),
    episode_start INTEGER NOT NULL CHECK(episode_start >= 0),
    episode_end INTEGER NOT NULL CHECK(episode_end >= episode_start),
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending', 'confirmed', 'revoked')),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_tv_discovery_candidates_source_state ON tv_discovery_candidates(source_id, state, show_path, season_number, episode_start);

CREATE TABLE tv_assignments (
    media_item_id INTEGER PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    show_path TEXT NOT NULL,
    show_title TEXT NOT NULL,
    show_year INTEGER,
    season_number INTEGER NOT NULL CHECK(season_number >= 0),
    episode_start INTEGER NOT NULL CHECK(episode_start >= 0),
    episode_end INTEGER NOT NULL CHECK(episode_end >= episode_start),
    state TEXT NOT NULL CHECK(state IN ('confirmed', 'revoked')),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_tv_assignments_source_state ON tv_assignments(source_id, state, show_path, season_number, episode_start);
