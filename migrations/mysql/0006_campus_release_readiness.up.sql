CREATE TABLE IF NOT EXISTS campus_release_candidates (
    id VARCHAR(64) PRIMARY KEY,
    candidate_id VARCHAR(64) NOT NULL,
    candidate_type VARCHAR(64) NOT NULL,
    candidate_version VARCHAR(128) NOT NULL,
    configuration_ref VARCHAR(255) NOT NULL,
    model_configuration JSON NOT NULL,
    regression_run_id VARCHAR(64) NOT NULL,
    approved_by VARCHAR(64) NOT NULL,
    approved_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_release_candidate_source (candidate_id),
    INDEX idx_campus_release_candidate_approval (approved_at),
    CONSTRAINT fk_campus_release_candidate_source FOREIGN KEY (candidate_id)
        REFERENCES campus_strategy_candidates(id) ON DELETE RESTRICT,
    CONSTRAINT fk_campus_release_candidate_regression FOREIGN KEY (regression_run_id)
        REFERENCES campus_regression_runs(id) ON DELETE RESTRICT,
    CONSTRAINT fk_campus_release_candidate_approver FOREIGN KEY (approved_by)
        REFERENCES campus_users(id) ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
