-- ============================================================
-- AttendSync — Development Seed Data
-- Run AFTER migrations: psql -U attendsync_user -d attendsync -f seed.sql
-- ============================================================

-- Admin user (password: "Admin@123456")
INSERT INTO users (college_id, email, full_name, role, password_hash, is_active) VALUES
    ('ADMIN001', 'admin@college.edu', 'System Administrator', 'ADMIN',
     '$argon2id$v=19$m=65536,t=3,p=4$subWWWEPI6iKdWkupQf9/g$lYzYYfDCz1hxEI7O82sj4vUYESTbbjDxZIAtruVKGEw',
     TRUE)
ON CONFLICT (college_id) DO NOTHING;

-- Departments
INSERT INTO departments (name, code) VALUES
    ('Computer Science', 'CS'),
    ('Information Technology', 'IT'),
    ('Electronics & Telecom', 'EXTC'),
    ('Mechanical Engineering', 'MECH'),
    ('Civil Engineering', 'CIVIL')
ON CONFLICT (code) DO NOTHING;

-- Sample Professors (password: "Prof@123456")
INSERT INTO users (college_id, email, full_name, role, password_hash, is_active) VALUES
    ('PROF001', 'prof.sharma@college.edu', 'Dr. Anita Sharma', 'PROFESSOR',
     '$argon2id$v=19$m=65536,t=3,p=4$kLnmztyBh0uR3ekSmTSVWw$c1v0ubP8e4yRO9lWGV+8hA45mjHnde7MddnQbUXT0Qc', TRUE),
    ('PROF002', 'prof.patel@college.edu', 'Dr. Rajesh Patel', 'PROFESSOR',
     '$argon2id$v=19$m=65536,t=3,p=4$kLnmztyBh0uR3ekSmTSVWw$c1v0ubP8e4yRO9lWGV+8hA45mjHnde7MddnQbUXT0Qc', TRUE),
    ('PROF003', 'prof.kumar@college.edu', 'Prof. Meera Kumar', 'PROFESSOR',
     '$argon2id$v=19$m=65536,t=3,p=4$kLnmztyBh0uR3ekSmTSVWw$c1v0ubP8e4yRO9lWGV+8hA45mjHnde7MddnQbUXT0Qc', TRUE)
ON CONFLICT (college_id) DO NOTHING;

-- Sample Courses
INSERT INTO courses (department_id, course_code, course_name, credits, semester, academic_year) VALUES
    ((SELECT id FROM departments WHERE code = 'CS'), 'CS301', 'Data Structures & Algorithms', 4, 3, '2025-2026'),
    ((SELECT id FROM departments WHERE code = 'CS'), 'CS302', 'Database Management Systems', 4, 3, '2025-2026'),
    ((SELECT id FROM departments WHERE code = 'CS'), 'CS401', 'Operating Systems', 4, 4, '2025-2026'),
    ((SELECT id FROM departments WHERE code = 'IT'), 'IT301', 'Web Development', 3, 3, '2025-2026'),
    ((SELECT id FROM departments WHERE code = 'EXTC'), 'EXTC301', 'Signal Processing', 4, 3, '2025-2026')
ON CONFLICT (course_code) DO NOTHING;

-- Sample Students (password: "Student@123456")
INSERT INTO users (college_id, email, full_name, role, password_hash, is_active) VALUES
    ('CS2023001', 'student1@college.edu', 'Aarav Mehta', 'STUDENT',
     '$argon2id$v=19$m=65536,t=3,p=4$b54cyh7BmPt+KdGRE4u3SQ$qX5fHyF3MqI/8d87IX16y5zg/9WbyE5G60nSFqP6p7o', TRUE),
    ('CS2023002', 'student2@college.edu', 'Priya Desai', 'STUDENT',
     '$argon2id$v=19$m=65536,t=3,p=4$b54cyh7BmPt+KdGRE4u3SQ$qX5fHyF3MqI/8d87IX16y5zg/9WbyE5G60nSFqP6p7o', TRUE),
    ('CS2023003', 'student3@college.edu', 'Rohan Joshi', 'STUDENT',
     '$argon2id$v=19$m=65536,t=3,p=4$b54cyh7BmPt+KdGRE4u3SQ$qX5fHyF3MqI/8d87IX16y5zg/9WbyE5G60nSFqP6p7o', TRUE),
    ('CS2023004', 'student4@college.edu', 'Sneha Nair', 'STUDENT',
     '$argon2id$v=19$m=65536,t=3,p=4$b54cyh7BmPt+KdGRE4u3SQ$qX5fHyF3MqI/8d87IX16y5zg/9WbyE5G60nSFqP6p7o', TRUE),
    ('CS2023005', 'student5@college.edu', 'Vikram Singh', 'STUDENT',
     '$argon2id$v=19$m=65536,t=3,p=4$b54cyh7BmPt+KdGRE4u3SQ$qX5fHyF3MqI/8d87IX16y5zg/9WbyE5G60nSFqP6p7o', TRUE)
ON CONFLICT (college_id) DO NOTHING;

-- Enroll students into courses
INSERT INTO enrollments (student_id, course_id)
SELECT u.id, c.id
FROM users u
CROSS JOIN courses c
WHERE u.role = 'STUDENT'
  AND u.college_id LIKE 'CS%'
  AND c.course_code IN ('CS301', 'CS302')
ON CONFLICT (student_id, course_id) DO NOTHING;

-- Sample Schedules (Monday = 1, Tuesday = 2, etc.)
INSERT INTO schedules (course_id, professor_id, room_label, day_of_week, start_time, end_time, effective_from) VALUES
    ((SELECT id FROM courses WHERE course_code = 'CS301'),
     (SELECT id FROM users WHERE college_id = 'PROF001'),
     'Room 301, Block A', 1, '09:00', '10:00', '2025-07-01'),
    ((SELECT id FROM courses WHERE course_code = 'CS301'),
     (SELECT id FROM users WHERE college_id = 'PROF001'),
     'Room 301, Block A', 3, '09:00', '10:00', '2025-07-01'),
    ((SELECT id FROM courses WHERE course_code = 'CS302'),
     (SELECT id FROM users WHERE college_id = 'PROF002'),
     'Room 405, Block B', 2, '11:00', '12:00', '2025-07-01'),
    ((SELECT id FROM courses WHERE course_code = 'CS302'),
     (SELECT id FROM users WHERE college_id = 'PROF002'),
     'Room 405, Block B', 4, '11:00', '12:00', '2025-07-01')
;

-- Done
SELECT 'Seed data loaded successfully.' AS status;
