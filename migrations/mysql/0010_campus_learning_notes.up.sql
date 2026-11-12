CREATE TABLE IF NOT EXISTS campus_learning_notes (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    target_id VARCHAR(64) NOT NULL,
    action VARCHAR(32) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    reason VARCHAR(2000) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    INDEX idx_campus_learning_notes_target (target_id, action, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
