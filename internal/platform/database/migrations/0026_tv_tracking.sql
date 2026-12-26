CREATE TABLE tv_tracking (
    show_id INTEGER PRIMARY KEY REFERENCES tv_shows(id) ON DELETE CASCADE,
    provider TEXT NOT NULL DEFAULT '',
    provider_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'unknown' CHECK(state IN ('unknown','ready','unavailable')),
    data_at TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE tv_tracking_seasons (
    show_id INTEGER NOT NULL REFERENCES tv_shows(id) ON DELETE CASCADE,
    season_number INTEGER NOT NULL CHECK(season_number >= 0),
    remote_episode_count INTEGER NOT NULL DEFAULT 0 CHECK(remote_episode_count >= 0),
    data_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(show_id, season_number)
);

CREATE TABLE tv_tracking_episodes (
    show_id INTEGER NOT NULL REFERENCES tv_shows(id) ON DELETE CASCADE,
    season_number INTEGER NOT NULL CHECK(season_number >= 0),
    episode_number INTEGER NOT NULL CHECK(episode_number >= 0),
    title TEXT NOT NULL DEFAULT '',
    air_date TEXT NOT NULL DEFAULT '',
    is_special INTEGER NOT NULL DEFAULT 0 CHECK(is_special IN (0,1)),
    data_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(show_id, season_number, episode_number)
);

CREATE INDEX tv_tracking_episodes_show_season
    ON tv_tracking_episodes(show_id, season_number, episode_number);
