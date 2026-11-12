-- Run only in a disposable copy. The ALTER commits independently of the DML.
CREATE TEMPORARY TABLE department_rehearsal_guard (
    schema_name VARCHAR(64) NOT NULL,
    CHECK (schema_name = 'watchops_monashmate_department_rehearsal_test')
);
INSERT INTO department_rehearsal_guard VALUES (DATABASE());

ALTER TABLE campus_chunks
    DROP FOREIGN KEY fk_campus_chunks_document_department,
    ADD CONSTRAINT fk_campus_chunks_document_department_cascade
        FOREIGN KEY (document_id, department_id)
        REFERENCES campus_documents(id, department_id)
        ON UPDATE CASCADE ON DELETE RESTRICT;

CREATE TEMPORARY TABLE department_key_map (
    old_id VARCHAR(64) PRIMARY KEY,
    new_id VARCHAR(64) NOT NULL UNIQUE
) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO department_key_map VALUES
    ('dept_jwc', 'academic-affairs'),
    ('dept_xsc', 'student-support'),
    ('dept_cwc', 'student-finance'),
    ('dept_rsc', 'human-resources'),
    ('dept_yjsy', 'graduate-research'),
    ('dept_zfxy', 'monash-abroad'),
    ('dept_hqaq', 'campus-safety-and-accommodation');

START TRANSACTION;

INSERT INTO campus_departments (id, name, category, created_at, updated_at)
SELECT m.new_id, IF(m.new_id = 'monash-abroad', 'Monash Abroad', d.name),
       d.category, d.created_at, d.updated_at
FROM campus_departments d JOIN department_key_map m ON m.old_id = d.id;

-- The composite FK cascades the department change to every version's chunks.
UPDATE campus_documents d JOIN department_key_map m ON m.old_id = d.department_id
SET d.department_id = m.new_id;

UPDATE campus_user_department_scopes s JOIN department_key_map m ON m.old_id = s.department_id
SET s.department_id = m.new_id;

UPDATE campus_memories s JOIN department_key_map m ON m.old_id = s.department_id
SET s.department_id = m.new_id;

UPDATE campus_outbox_events e JOIN department_key_map m
    ON m.old_id = JSON_UNQUOTE(JSON_EXTRACT(e.payload, '$.department_id'))
SET e.payload = JSON_SET(e.payload, '$.department_id', m.new_id)
WHERE e.status IN ('pending', 'processing');

DELETE d FROM campus_departments d JOIN department_key_map m ON m.old_id = d.id;

SELECT COUNT(*) AS migrated_departments FROM campus_departments d
JOIN department_key_map m ON m.new_id = d.id;
SELECT COUNT(*) AS migrated_chunks FROM campus_chunks c
JOIN campus_documents d ON d.id = c.document_id AND d.department_id = c.department_id
JOIN department_key_map m ON m.new_id = c.department_id;
SELECT COUNT(*) AS migrated_scopes FROM campus_user_department_scopes s
JOIN department_key_map m ON m.new_id = s.department_id;

-- A rehearsal always rolls back data; the caller can inspect the copy afterwards.
ROLLBACK;

ALTER TABLE campus_chunks
    DROP FOREIGN KEY fk_campus_chunks_document_department_cascade,
    ADD CONSTRAINT fk_campus_chunks_document_department
        FOREIGN KEY (document_id, department_id)
        REFERENCES campus_documents(id, department_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT;
