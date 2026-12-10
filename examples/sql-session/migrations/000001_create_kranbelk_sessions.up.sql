CREATE TABLE kranbelk_sessions (
    id VARCHAR(128) PRIMARY KEY,
    subject VARCHAR(512) NOT NULL,
    csrf_token VARCHAR(128) NOT NULL,
    created_ns BIGINT NOT NULL,
    expires_ns BIGINT NOT NULL,
    absolute_ns BIGINT NOT NULL,
    idle_ns BIGINT NOT NULL
);

CREATE INDEX kranbelk_sessions_expiry ON kranbelk_sessions (expires_ns);
