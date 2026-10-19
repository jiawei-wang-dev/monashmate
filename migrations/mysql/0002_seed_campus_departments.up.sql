INSERT INTO campus_departments (id, name, category, created_at, updated_at) VALUES
    ('dept_jwc', '教务处', 'academic', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_xsc', '学生处', 'student', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_cwc', '财务处', 'finance', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_rsc', '人事处', 'admin', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_yjsy', '研究生院', 'academic', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_zfxy', '中法学院', 'academic', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)),
    ('dept_hqaq', '后勤与安全保卫部', 'logistics', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE
    name = VALUES(name),
    category = VALUES(category),
    updated_at = VALUES(updated_at);
