CREATE TABLE IF NOT EXISTS campus_users (
    id VARCHAR(64) PRIMARY KEY,
    username VARCHAR(128) NOT NULL,
    display_name VARCHAR(255) NOT NULL,
    password_hash VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    role VARCHAR(32) NOT NULL,
    status VARCHAR(16) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY uk_campus_users_username (username),
    INDEX idx_campus_users_status (status),
    INDEX idx_campus_users_role (role),
    CONSTRAINT chk_campus_users_role
        CHECK (role IN ('student', 'department_admin', 'system_admin')),
    CONSTRAINT chk_campus_users_status
        CHECK (status IN ('active', 'disabled'))
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS campus_user_department_scopes (
    user_id VARCHAR(64) NOT NULL,
    department_id VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (user_id, department_id),
    INDEX idx_campus_user_scopes_department (department_id),
    CONSTRAINT fk_campus_user_scopes_user
        FOREIGN KEY (user_id) REFERENCES campus_users(id)
        ON UPDATE RESTRICT ON DELETE CASCADE,
    CONSTRAINT fk_campus_user_scopes_department
        FOREIGN KEY (department_id) REFERENCES campus_departments(id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
