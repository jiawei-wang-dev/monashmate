CREATE TABLE IF NOT EXISTS campus_business_traces (
    id VARCHAR(64) PRIMARY KEY,
    request_id VARCHAR(128) NOT NULL,
    response_id VARCHAR(128) NOT NULL,
    session_id VARCHAR(128) NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    execution_mode VARCHAR(16) NOT NULL,
    query_text TEXT NOT NULL,
    structured_input JSON NOT NULL,
    principal_snapshot JSON NOT NULL,
    as_of DATETIME(6) NOT NULL,
    status VARCHAR(32) NOT NULL,
    outcome VARCHAR(64) NOT NULL DEFAULT '',
    error_code VARCHAR(64) NOT NULL DEFAULT '',
    intent_summary JSON NOT NULL,
    route_summary JSON NOT NULL,
    department_summary JSON NOT NULL,
    evidence_summary JSON NOT NULL,
    coverage_summary JSON NOT NULL,
    context_summary JSON NOT NULL,
    synthesis_summary JSON NOT NULL,
    verification_summary JSON NOT NULL,
    finalize_summary JSON NOT NULL,
    degraded_flags JSON NOT NULL,
    latency_summary JSON NOT NULL,
    strategy_versions JSON NOT NULL,
    next_event_sequence INT NOT NULL DEFAULT 1,
    started_at DATETIME(6) NOT NULL,
    completed_at DATETIME(6) NULL,
    retention_until DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_business_trace_response (response_id),
    INDEX idx_campus_business_trace_request (request_id),
    INDEX idx_campus_business_trace_session (session_id, started_at),
    INDEX idx_campus_business_trace_owner (user_id, started_at),
    INDEX idx_campus_business_trace_retention (retention_until),
    CONSTRAINT chk_campus_business_trace_mode CHECK (execution_mode IN ('online', 'replay')),
    CONSTRAINT chk_campus_business_trace_status CHECK (status IN ('running', 'completed', 'failed', 'aborted', 'hitl'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_business_trace_events (
    trace_id VARCHAR(64) NOT NULL,
    sequence INT NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    occurred_at DATETIME(6) NOT NULL,
    department_id VARCHAR(64) NULL,
    outcome VARCHAR(64) NOT NULL,
    payload JSON NOT NULL,
    PRIMARY KEY (trace_id, sequence),
    INDEX idx_campus_business_trace_event_type (event_type, occurred_at),
    CONSTRAINT fk_campus_business_trace_event_trace FOREIGN KEY (trace_id)
        REFERENCES campus_business_traces(id) ON DELETE CASCADE
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_feedback (
    id VARCHAR(64) PRIMARY KEY,
    trace_id VARCHAR(64) NOT NULL,
    response_id VARCHAR(128) NOT NULL,
    session_id VARCHAR(128) NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    feedback_type VARCHAR(32) NOT NULL,
    reason VARCHAR(32) NOT NULL,
    comment TEXT NOT NULL,
    correction TEXT NOT NULL,
    evidence_ids JSON NOT NULL,
    claim_ids JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    INDEX idx_campus_feedback_trace (trace_id, created_at),
    INDEX idx_campus_feedback_owner (user_id, created_at),
    CONSTRAINT fk_campus_feedback_trace FOREIGN KEY (trace_id)
        REFERENCES campus_business_traces(id) ON DELETE CASCADE,
    CONSTRAINT chk_campus_feedback_type CHECK (feedback_type IN ('helpful', 'not_helpful')),
    CONSTRAINT chk_campus_feedback_reason CHECK (reason IN ('', 'incorrect', 'incomplete', 'outdated', 'wrong_department', 'citation_problem', 'unclear', 'other'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_feedback_attributions (
    feedback_id VARCHAR(64) NOT NULL,
    gap_type VARCHAR(32) NOT NULL,
    is_primary BOOLEAN NOT NULL,
    confidence DECIMAL(5,4) NOT NULL,
    source VARCHAR(32) NOT NULL,
    reason_code VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (feedback_id, gap_type),
    INDEX idx_campus_feedback_attribution_gap (gap_type, created_at),
    CONSTRAINT fk_campus_feedback_attribution_feedback FOREIGN KEY (feedback_id)
        REFERENCES campus_feedback(id) ON DELETE CASCADE,
    CONSTRAINT chk_campus_feedback_gap CHECK (gap_type IN ('intent_gap', 'retrieval_gap', 'knowledge_gap', 'generation_gap'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_replay_cases (
    id VARCHAR(64) PRIMARY KEY,
    suite_name VARCHAR(128) NOT NULL,
    source_trace_id VARCHAR(64) NULL,
    source_feedback_id VARCHAR(64) NULL,
    status VARCHAR(32) NOT NULL,
    replay_policy VARCHAR(32) NOT NULL,
    input_query TEXT NOT NULL,
    structured_input JSON NOT NULL,
    principal_snapshot JSON NOT NULL,
    session_snapshot JSON NOT NULL,
    memory_snapshot JSON NOT NULL,
    as_of DATETIME(6) NOT NULL,
    expectations JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    INDEX idx_campus_replay_suite_status (suite_name, status, created_at),
    INDEX idx_campus_replay_source_trace (source_trace_id),
    CONSTRAINT fk_campus_replay_source_trace FOREIGN KEY (source_trace_id)
        REFERENCES campus_business_traces(id) ON DELETE SET NULL,
    CONSTRAINT fk_campus_replay_source_feedback FOREIGN KEY (source_feedback_id)
        REFERENCES campus_feedback(id) ON DELETE SET NULL,
    CONSTRAINT chk_campus_replay_status CHECK (status IN ('candidate', 'approved', 'rejected')),
    CONSTRAINT chk_campus_replay_policy CHECK (replay_policy IN ('historical', 'current_policy'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_strategy_candidates (
    id VARCHAR(64) PRIMARY KEY,
    source_feedback_id VARCHAR(64) NULL,
    candidate_type VARCHAR(64) NOT NULL,
    version VARCHAR(128) NOT NULL,
    configuration_ref VARCHAR(255) NOT NULL,
    description TEXT NOT NULL,
    status VARCHAR(32) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    INDEX idx_campus_candidate_status (status, created_at),
    CONSTRAINT fk_campus_candidate_feedback FOREIGN KEY (source_feedback_id)
        REFERENCES campus_feedback(id) ON DELETE SET NULL,
    CONSTRAINT chk_campus_candidate_status CHECK (status IN ('candidate', 'review_ready', 'approved', 'rejected'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_regression_runs (
    id VARCHAR(64) PRIMARY KEY,
    suite_name VARCHAR(128) NOT NULL,
    suite_version VARCHAR(128) NOT NULL,
    baseline_version VARCHAR(128) NOT NULL,
    candidate_id VARCHAR(64) NULL,
    candidate_version VARCHAR(128) NOT NULL,
    model_config JSON NOT NULL,
    policy JSON NOT NULL,
    status VARCHAR(32) NOT NULL,
    total_cases INT NOT NULL,
    improvements INT NOT NULL,
    regressions INT NOT NULL,
    unchanged INT NOT NULL,
    passed BOOLEAN NOT NULL,
    metric_summary JSON NOT NULL,
    latency_summary JSON NOT NULL,
    started_at DATETIME(6) NOT NULL,
    completed_at DATETIME(6) NULL,
    INDEX idx_campus_regression_suite (suite_name, started_at),
    INDEX idx_campus_regression_candidate (candidate_id, started_at),
    CONSTRAINT fk_campus_regression_candidate FOREIGN KEY (candidate_id)
        REFERENCES campus_strategy_candidates(id) ON DELETE SET NULL,
    CONSTRAINT chk_campus_regression_status CHECK (status IN ('running', 'completed', 'failed'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_regression_results (
    id VARCHAR(64) PRIMARY KEY,
    run_id VARCHAR(64) NOT NULL,
    case_id VARCHAR(64) NOT NULL,
    comparison VARCHAR(32) NOT NULL,
    baseline_result JSON NOT NULL,
    candidate_result JSON NOT NULL,
    failure_reasons JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    INDEX idx_campus_regression_result_run (run_id),
    INDEX idx_campus_regression_result_case (case_id),
    CONSTRAINT fk_campus_regression_result_run FOREIGN KEY (run_id)
        REFERENCES campus_regression_runs(id) ON DELETE CASCADE,
    CONSTRAINT fk_campus_regression_result_case FOREIGN KEY (case_id)
        REFERENCES campus_replay_cases(id) ON DELETE RESTRICT,
    CONSTRAINT chk_campus_regression_comparison CHECK (comparison IN ('improvement', 'regression', 'unchanged'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
