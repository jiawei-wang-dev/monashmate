CREATE TABLE IF NOT EXISTS campus_memories (
    id VARCHAR(64) PRIMARY KEY,
    memory_type VARCHAR(32) NOT NULL,
    user_id VARCHAR(64) NULL,
    scope_type VARCHAR(32) NOT NULL,
    department_id VARCHAR(64) NULL,
    memory_key VARCHAR(128) NULL,
    content TEXT NOT NULL,
    provenance_type VARCHAR(32) NOT NULL,
    provenance JSON NOT NULL,
    source_refs JSON NOT NULL,
    metadata JSON NOT NULL,
    importance DOUBLE NOT NULL DEFAULT 0,
    confidence DOUBLE NULL,
    occurred_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_user_memory_key (memory_type, user_id, memory_key),
    INDEX idx_campus_memory_user_type_time (user_id, memory_type, occurred_at, updated_at),
    INDEX idx_campus_memory_scope_type_time (scope_type, department_id, memory_type, updated_at),
    CONSTRAINT fk_campus_memories_user FOREIGN KEY (user_id) REFERENCES campus_users(id),
    CONSTRAINT fk_campus_memories_department FOREIGN KEY (department_id) REFERENCES campus_departments(id),
    CONSTRAINT chk_campus_memories_type CHECK (memory_type IN ('episodic', 'user', 'organization')),
    CONSTRAINT chk_campus_memories_scope CHECK (scope_type IN ('user', 'global', 'department')),
    CONSTRAINT chk_campus_memories_importance CHECK (importance >= 0 AND importance <= 1),
    CONSTRAINT chk_campus_memories_confidence CHECK (confidence IS NULL OR (confidence >= 0 AND confidence <= 1)),
    CONSTRAINT chk_campus_memories_owner CHECK (
        (memory_type IN ('episodic', 'user') AND scope_type = 'user' AND user_id IS NOT NULL AND department_id IS NULL)
        OR
        (memory_type = 'organization' AND user_id IS NULL AND (
            (scope_type = 'global' AND department_id IS NULL)
            OR (scope_type = 'department' AND department_id IS NOT NULL)
        ))
    )
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
