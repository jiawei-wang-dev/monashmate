CREATE TABLE IF NOT EXISTS campus_refund_status_projection (
    user_id VARCHAR(64) PRIMARY KEY,
    status VARCHAR(16) NOT NULL,
    CONSTRAINT chk_campus_refund_status
        CHECK (status IN ('pending', 'processing', 'paid', 'declined')),
    CONSTRAINT fk_campus_refund_owner
        FOREIGN KEY (user_id) REFERENCES campus_users(id) ON DELETE CASCADE
) ENGINE=InnoDB CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
