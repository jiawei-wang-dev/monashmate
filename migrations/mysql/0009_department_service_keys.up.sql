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

DROP TEMPORARY TABLE department_key_map;
