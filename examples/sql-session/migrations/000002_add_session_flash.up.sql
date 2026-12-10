ALTER TABLE kranbelk_sessions ADD COLUMN flash_json TEXT;
ALTER TABLE kranbelk_sessions ADD COLUMN flash_version BIGINT NOT NULL DEFAULT 0;
