ALTER TABLE kranbelk_sessions ADD COLUMN attributes_json TEXT;
ALTER TABLE kranbelk_sessions ADD COLUMN attributes_version BIGINT NOT NULL DEFAULT 0;
