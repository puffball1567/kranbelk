CREATE TABLE workflow_report_submissions (
    owner_id TEXT COLLATE "C" NOT NULL,
    operation_key VARCHAR(64) COLLATE "C" NOT NULL CHECK (length(operation_key) BETWEEN 16 AND 64),
    title TEXT NOT NULL,
    report_id BIGINT REFERENCES workflow_reports(id),
    PRIMARY KEY (owner_id, operation_key)
);
