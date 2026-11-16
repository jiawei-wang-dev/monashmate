CREATE TABLE IF NOT EXISTS campus_regression_jobs (
    id VARCHAR(64) PRIMARY KEY,
    candidate_id VARCHAR(64) NOT NULL,
    configuration_sha256 CHAR(64) NOT NULL,
    status VARCHAR(16) NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    run_id VARCHAR(64) NULL,
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_regression_job_candidate (candidate_id),
    INDEX idx_campus_regression_job_claim (status,created_at),
    CONSTRAINT fk_campus_regression_job_candidate FOREIGN KEY (candidate_id)
        REFERENCES campus_strategy_candidates(id) ON DELETE CASCADE
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
