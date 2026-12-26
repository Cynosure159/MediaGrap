ALTER TABLE sources ADD COLUMN write_blocked INTEGER NOT NULL DEFAULT 0 CHECK(write_blocked IN (0, 1));
