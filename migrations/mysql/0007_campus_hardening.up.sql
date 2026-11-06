CREATE TABLE IF NOT EXISTS campus_hitl_cases (
    id VARCHAR(64) PRIMARY KEY,
    trace_id VARCHAR(64) NOT NULL,
    session_id VARCHAR(128) NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    reason VARCHAR(128) NOT NULL,
    department_ids JSON NOT NULL,
    evidence_ids JSON NOT NULL,
    missing_requirements JSON NOT NULL,
    conflict_summary TEXT NOT NULL,
    status VARCHAR(32) NOT NULL,
    reviewer_id VARCHAR(64) NULL,
    created_at DATETIME(6) NOT NULL,
    reviewed_at DATETIME(6) NULL,
    UNIQUE KEY uk_campus_hitl_trace (trace_id),
    INDEX idx_campus_hitl_status_created (status, created_at),
    INDEX idx_campus_hitl_owner_created (user_id, created_at),
    CONSTRAINT fk_campus_hitl_trace FOREIGN KEY (trace_id)
        REFERENCES campus_business_traces(id) ON DELETE CASCADE,
    CONSTRAINT fk_campus_hitl_owner FOREIGN KEY (user_id)
        REFERENCES campus_users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_campus_hitl_reviewer FOREIGN KEY (reviewer_id)
        REFERENCES campus_users(id) ON DELETE RESTRICT,
    CONSTRAINT chk_campus_hitl_status CHECK (status IN ('pending_review', 'approved', 'rejected', 'resolved'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
