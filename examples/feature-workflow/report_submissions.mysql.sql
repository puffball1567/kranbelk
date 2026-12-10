CREATE TABLE workflow_report_submissions (
    owner_id VARBINARY(1024) NOT NULL,
    operation_key VARBINARY(64) NOT NULL CHECK (length(operation_key) BETWEEN 16 AND 64),
    title TEXT NOT NULL,
    report_id BIGINT UNSIGNED,
    claim_token VARBINARY(128),
    PRIMARY KEY (owner_id, operation_key),
    FOREIGN KEY (report_id) REFERENCES workflow_reports(id),
    CHECK ((report_id IS NULL AND claim_token IS NOT NULL) OR (report_id IS NOT NULL AND claim_token IS NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
