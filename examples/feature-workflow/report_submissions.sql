CREATE TABLE workflow_report_submissions (
    owner_id TEXT NOT NULL,
    operation_key TEXT NOT NULL CHECK (length(operation_key) BETWEEN 16 AND 64),
    title TEXT NOT NULL,
    report_id INTEGER REFERENCES workflow_reports(id),
    PRIMARY KEY (owner_id, operation_key)
);
