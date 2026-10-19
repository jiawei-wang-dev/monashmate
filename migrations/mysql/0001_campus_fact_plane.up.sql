CREATE TABLE IF NOT EXISTS campus_departments (
    id VARCHAR(64) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    category VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    INDEX idx_campus_departments_category (category)
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_documents (
    id VARCHAR(64) PRIMARY KEY,
    department_id VARCHAR(64) NOT NULL,
    title VARCHAR(512) NOT NULL,
    document_type VARCHAR(64) NOT NULL,
    source_type VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_documents_id_department (id, department_id),
    INDEX idx_campus_documents_department (department_id),
    CONSTRAINT fk_campus_documents_department
        FOREIGN KEY (department_id) REFERENCES campus_departments(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_document_versions (
    id VARCHAR(64) PRIMARY KEY,
    document_id VARCHAR(64) NOT NULL,
    version VARCHAR(32) NOT NULL,
    status VARCHAR(16) NOT NULL,
    source_filename VARCHAR(512) NOT NULL,
    source_sha256 CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    effective_at DATETIME(6) NULL,
    expires_at DATETIME(6) NULL,
    supersedes_version_id VARCHAR(64) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    activated_at DATETIME(6) NULL,
    archived_at DATETIME(6) NULL,
    UNIQUE KEY uk_campus_version_document_label (document_id, version),
    UNIQUE KEY uk_campus_version_document_hash (document_id, source_sha256),
    UNIQUE KEY uk_campus_versions_id_document (id, document_id),
    INDEX idx_campus_versions_document_status (document_id, status),
    INDEX idx_campus_versions_status_effective_expiry (status, effective_at, expires_at),
    INDEX idx_campus_versions_supersedes (supersedes_version_id),
    CONSTRAINT chk_campus_version_status
        CHECK (status IN ('pending', 'active', 'archived', 'failed')),
    CONSTRAINT chk_campus_version_effective_window
        CHECK (expires_at IS NULL OR effective_at IS NULL OR expires_at > effective_at),
    CONSTRAINT fk_campus_versions_document
        FOREIGN KEY (document_id) REFERENCES campus_documents(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_versions_supersedes
        FOREIGN KEY (supersedes_version_id) REFERENCES campus_document_versions(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_chunks (
    id VARCHAR(64) PRIMARY KEY,
    document_id VARCHAR(64) NOT NULL,
    version_id VARCHAR(64) NOT NULL,
    department_id VARCHAR(64) NOT NULL,
    chunk_index INT UNSIGNED NOT NULL,
    title VARCHAR(512) NOT NULL,
    content LONGTEXT NOT NULL,
    section_path JSON NOT NULL,
    page_start INT UNSIGNED NULL,
    page_end INT UNSIGNED NULL,
    content_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    char_count INT UNSIGNED NOT NULL,
    metadata JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_chunks_version_index (version_id, chunk_index),
    INDEX idx_campus_chunks_document (document_id),
    INDEX idx_campus_chunks_version (version_id),
    INDEX idx_campus_chunks_department (department_id),
    INDEX idx_campus_chunks_validation (id, version_id, department_id),
    CONSTRAINT chk_campus_chunk_page_window
        CHECK (page_end IS NULL OR page_start IS NULL OR page_end >= page_start),
    CONSTRAINT fk_campus_chunks_department
        FOREIGN KEY (department_id) REFERENCES campus_departments(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_chunks_document_department
        FOREIGN KEY (document_id, department_id)
        REFERENCES campus_documents(id, department_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_chunks_version_document
        FOREIGN KEY (version_id, document_id)
        REFERENCES campus_document_versions(id, document_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_document_relations (
    id VARCHAR(64) PRIMARY KEY,
    source_document_id VARCHAR(64) NOT NULL,
    target_document_id VARCHAR(64) NOT NULL,
    source_version_id VARCHAR(64) NULL,
    target_version_id VARCHAR(64) NULL,
    relation_type VARCHAR(32) NOT NULL,
    description TEXT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    INDEX idx_campus_relations_source (source_document_id, relation_type),
    INDEX idx_campus_relations_target (target_document_id, relation_type),
    INDEX idx_campus_relations_source_version (source_version_id, source_document_id),
    INDEX idx_campus_relations_target_version (target_version_id, target_document_id),
    CONSTRAINT chk_campus_relation_type
        CHECK (relation_type IN ('references', 'supersedes', 'related')),
    CONSTRAINT fk_campus_relations_source_document
        FOREIGN KEY (source_document_id) REFERENCES campus_documents(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_relations_target_document
        FOREIGN KEY (target_document_id) REFERENCES campus_documents(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_relations_source_version_document
        FOREIGN KEY (source_version_id, source_document_id)
        REFERENCES campus_document_versions(id, document_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT fk_campus_relations_target_version_document
        FOREIGN KEY (target_version_id, target_document_id)
        REFERENCES campus_document_versions(id, document_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_outbox_events (
    id VARCHAR(64) PRIMARY KEY,
    aggregate_type VARCHAR(64) NOT NULL,
    aggregate_id VARCHAR(64) NOT NULL,
    event_type VARCHAR(128) NOT NULL,
    payload JSON NOT NULL,
    status VARCHAR(16) NOT NULL,
    attempts INT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL,
    available_at DATETIME(6) NOT NULL,
    processed_at DATETIME(6) NULL,
    last_error TEXT NOT NULL,
    INDEX idx_campus_outbox_dispatch (status, available_at, created_at),
    INDEX idx_campus_outbox_aggregate (aggregate_type, aggregate_id),
    INDEX idx_campus_outbox_event_type (event_type, created_at),
    CONSTRAINT chk_campus_outbox_status
        CHECK (status IN ('pending', 'processing', 'processed', 'failed'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
