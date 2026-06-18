-- ============================================================
-- AttendSync — Database Schema Migration 001: Core Tables
-- ============================================================
-- Run with: psql -U attendsync_user -d attendsync -f 001_init.sql
-- ============================================================

-- Enable required extensions
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- ============================================================
-- Enum Types
-- ============================================================
DO $$ BEGIN
    CREATE TYPE user_role AS ENUM ('ADMIN', 'PROFESSOR', 'STUDENT');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE session_status AS ENUM ('OPEN', 'CLOSED', 'EXPIRED', 'CANCELLED');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE attendance_status AS ENUM (
        'PRESENT', 'ABSENT', 'REJECTED', 'FLAGGED',
        'EXCUSED', 'MANUALLY_MARKED', 'EARLY_DEPARTURE'
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE validation_method AS ENUM ('GPS', 'GPS_WIFI', 'GPS_BLE', 'QR_FALLBACK', 'MANUAL');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE leave_status AS ENUM ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE leave_type AS ENUM ('MEDICAL', 'SPORTS', 'UNIVERSITY_EVENT', 'BEREAVEMENT', 'OTHER');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    CREATE TYPE override_action AS ENUM ('MARK_PRESENT', 'MARK_ABSENT', 'MARK_EXCUSED', 'REVOKE_ATTENDANCE');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

-- ============================================================
-- Users
-- ============================================================
CREATE TABLE IF NOT EXISTS users (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    college_id           VARCHAR(20) UNIQUE NOT NULL,
    email                VARCHAR(255) UNIQUE NOT NULL
                         CHECK (email ~* '^[^@]+@[^@]+\.[^@]+$'),
    full_name            VARCHAR(255) NOT NULL,
    role                 user_role NOT NULL,
    password_hash        TEXT NOT NULL,
    mfa_secret           TEXT,
    mfa_enabled          BOOLEAN DEFAULT FALSE,
    device_fingerprint   TEXT,
    device_registered_at TIMESTAMPTZ,
    is_active            BOOLEAN DEFAULT TRUE,
    last_login_at        TIMESTAMPTZ,
    created_at           TIMESTAMPTZ DEFAULT NOW(),
    updated_at           TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Departments
-- ============================================================
CREATE TABLE IF NOT EXISTS departments (
    id   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) UNIQUE NOT NULL,
    code VARCHAR(10) UNIQUE NOT NULL
);

-- ============================================================
-- Courses
-- ============================================================
CREATE TABLE IF NOT EXISTS courses (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id      UUID REFERENCES departments(id) ON DELETE RESTRICT,
    course_code        VARCHAR(20) UNIQUE NOT NULL,
    course_name        VARCHAR(255) NOT NULL,
    credits            SMALLINT NOT NULL CHECK (credits > 0),
    semester           SMALLINT NOT NULL CHECK (semester BETWEEN 1 AND 12),
    academic_year      VARCHAR(9) NOT NULL,
    min_attendance_pct SMALLINT DEFAULT 75 CHECK (min_attendance_pct BETWEEN 0 AND 100),
    created_at         TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Enrollments
-- ============================================================
CREATE TABLE IF NOT EXISTS enrollments (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id  UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    course_id   UUID NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    enrolled_at TIMESTAMPTZ DEFAULT NOW(),
    dropped_at  TIMESTAMPTZ,
    UNIQUE(student_id, course_id)
);

-- ============================================================
-- Schedules (Regular)
-- ============================================================
CREATE TABLE IF NOT EXISTS schedules (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    course_id       UUID NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    professor_id    UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    room_label      VARCHAR(50),
    day_of_week     SMALLINT NOT NULL CHECK (day_of_week BETWEEN 0 AND 6),
    start_time      TIME NOT NULL,
    end_time        TIME NOT NULL,
    effective_from  DATE NOT NULL,
    effective_until DATE,
    is_active       BOOLEAN DEFAULT TRUE,
    CHECK (start_time < end_time),
    CHECK (effective_until IS NULL OR effective_until >= effective_from)
);

-- ============================================================
-- Schedule Overrides [EDGE-4]
-- Supports: SWAP, CANCEL, EXTRA, ROOM_CHANGE, TIME_CHANGE
-- ============================================================
CREATE TABLE IF NOT EXISTS schedule_overrides (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    original_schedule_id UUID REFERENCES schedules(id),
    course_id            UUID NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    professor_id         UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    override_date        DATE NOT NULL,
    override_type        VARCHAR(20) NOT NULL
                         CHECK (override_type IN ('SWAP', 'CANCEL', 'EXTRA', 'ROOM_CHANGE', 'TIME_CHANGE')),
    new_start_time       TIME,
    new_end_time         TIME,
    new_room_label       VARCHAR(50),
    new_professor_id     UUID REFERENCES users(id),
    reason               TEXT,
    requires_approval    BOOLEAN DEFAULT FALSE,
    approved_by          UUID REFERENCES users(id),
    approved_at          TIMESTAMPTZ,
    created_by           UUID NOT NULL REFERENCES users(id),
    created_at           TIMESTAMPTZ DEFAULT NOW(),
    CHECK (new_start_time IS NULL OR new_end_time IS NULL OR new_start_time < new_end_time)
);

-- ============================================================
-- Attendance Sessions
-- ============================================================
CREATE TABLE IF NOT EXISTS attendance_sessions (
    id                          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id                 UUID REFERENCES schedules(id),
    course_id                   UUID NOT NULL REFERENCES courses(id),
    professor_id                UUID NOT NULL REFERENCES users(id),
    initiated_at                TIMESTAMPTZ DEFAULT NOW(),
    expires_at                  TIMESTAMPTZ NOT NULL,
    closed_at                   TIMESTAMPTZ,
    window_seconds              SMALLINT NOT NULL DEFAULT 300,
    prof_latitude               DOUBLE PRECISION NOT NULL,
    prof_longitude              DOUBLE PRECISION NOT NULL,
    prof_accuracy               DOUBLE PRECISION NOT NULL,
    radius_metres               SMALLINT DEFAULT 40,
    session_token               TEXT UNIQUE NOT NULL,
    qr_payload                  TEXT,
    is_adhoc                    BOOLEAN DEFAULT FALSE,
    adhoc_reason                TEXT,
    status                      session_status DEFAULT 'OPEN',
    reverify_enabled            BOOLEAN DEFAULT FALSE,
    reverify_interval_minutes   SMALLINT,
    next_reverify_at            TIMESTAMPTZ,
    total_reverifications       SMALLINT DEFAULT 0,
    created_at                  TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Attendance Logs
-- ============================================================
CREATE TABLE IF NOT EXISTS attendance_logs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id          UUID NOT NULL REFERENCES attendance_sessions(id),
    student_id          UUID NOT NULL REFERENCES users(id),
    marked_at           TIMESTAMPTZ DEFAULT NOW(),
    student_latitude    DOUBLE PRECISION,
    student_longitude   DOUBLE PRECISION,
    student_accuracy    DOUBLE PRECISION,
    distance_metres     DOUBLE PRECISION,
    validation_method   validation_method DEFAULT 'GPS',
    status              attendance_status DEFAULT 'PRESENT',
    rejection_reason    TEXT,
    flag_reasons        TEXT[],
    ip_address          INET,
    device_fingerprint  TEXT,
    manually_added_by   UUID REFERENCES users(id),
    manual_add_reason   TEXT,
    last_reverified_at  TIMESTAMPTZ,
    reverify_failures   SMALLINT DEFAULT 0,
    UNIQUE(session_id, student_id)
);

-- ============================================================
-- Re-verification Logs [EDGE-5]
-- ============================================================
CREATE TABLE IF NOT EXISTS reverification_logs (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id        UUID NOT NULL REFERENCES attendance_sessions(id),
    student_id        UUID NOT NULL REFERENCES users(id),
    pulse_number      SMALLINT NOT NULL,
    requested_at      TIMESTAMPTZ DEFAULT NOW(),
    responded_at      TIMESTAMPTZ,
    student_latitude  DOUBLE PRECISION,
    student_longitude DOUBLE PRECISION,
    distance_metres   DOUBLE PRECISION,
    status            VARCHAR(20) DEFAULT 'PENDING'
                      CHECK (status IN ('PENDING', 'VERIFIED', 'FAILED', 'TIMEOUT')),
    timeout_seconds   SMALLINT DEFAULT 120
);

-- ============================================================
-- Attendance Overrides (Immutable Audit Trail)
-- ============================================================
CREATE TABLE IF NOT EXISTS attendance_overrides (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    attendance_log_id UUID NOT NULL REFERENCES attendance_logs(id),
    overridden_by     UUID NOT NULL REFERENCES users(id),
    previous_status   attendance_status NOT NULL,
    new_status        attendance_status NOT NULL,
    action            override_action NOT NULL,
    reason            TEXT NOT NULL,
    overridden_at     TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Leave Requests
-- ============================================================
CREATE TABLE IF NOT EXISTS leave_requests (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id         UUID NOT NULL REFERENCES users(id),
    course_id          UUID NOT NULL REFERENCES courses(id),
    leave_type         leave_type NOT NULL,
    start_date         DATE NOT NULL,
    end_date           DATE NOT NULL,
    reason             TEXT NOT NULL CHECK (length(reason) <= 1000),
    document_url       TEXT,
    document_filename  VARCHAR(255),
    status             leave_status DEFAULT 'PENDING',
    reviewed_by        UUID REFERENCES users(id),
    review_note        TEXT,
    submitted_at       TIMESTAMPTZ DEFAULT NOW(),
    reviewed_at        TIMESTAMPTZ,
    attendance_log_ids UUID[],
    CHECK (end_date >= start_date)
);

-- ============================================================
-- Push Subscriptions (Web Push API / VAPID)
-- ============================================================
CREATE TABLE IF NOT EXISTS push_subscriptions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id),
    endpoint     TEXT NOT NULL,
    p256dh_key   TEXT NOT NULL,
    auth_key     TEXT NOT NULL,
    user_agent   TEXT,
    is_active    BOOLEAN DEFAULT TRUE,
    created_at   TIMESTAMPTZ DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,
    UNIQUE(user_id, endpoint)
);

-- ============================================================
-- Admin Audit Log
-- ============================================================
CREATE TABLE IF NOT EXISTS admin_audit_log (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id     UUID NOT NULL REFERENCES users(id),
    action       VARCHAR(100) NOT NULL,
    target_type  VARCHAR(50),
    target_id    UUID,
    payload      JSONB,
    ip_address   INET,
    performed_at TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Institution Configuration (multi-tenant ready)
-- ============================================================
CREATE TABLE IF NOT EXISTS institution_config (
    key         VARCHAR(100) PRIMARY KEY,
    value       TEXT NOT NULL,
    description TEXT,
    updated_by  UUID REFERENCES users(id),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

-- Seed default configuration values
INSERT INTO institution_config (key, value, description) VALUES
    ('campus_latitude', '18.5204', 'Campus center latitude'),
    ('campus_longitude', '73.8567', 'Campus center longitude'),
    ('default_session_window_seconds', '300', 'Default attendance window (5 min)'),
    ('min_session_window_seconds', '180', 'Minimum allowed window (3 min)'),
    ('max_session_window_seconds', '600', 'Maximum allowed window (10 min)'),
    ('gps_accuracy_threshold_metres', '30', 'Max allowed GPS accuracy'),
    ('proximity_radius_metres', '40', 'Default proximity radius'),
    ('velocity_threshold_kmh', '15', 'Max plausible speed for velocity check'),
    ('max_mark_attempts_per_session', '3', 'Rate limit per student per session'),
    ('leave_request_window_days', '7', 'Days after absence to submit excuse'),
    ('min_attendance_percentage', '75', 'Default minimum attendance %'),
    ('mock_location_strike_threshold', '2', 'Mock location flags before auto-suspend'),
    ('mock_location_window_days', '30', 'Window for counting mock location strikes'),
    ('gps_data_retention_days', '90', 'Days to retain GPS coordinates before purge'),
    ('reverify_default_interval_minutes', '15', 'Default mid-lecture re-check interval'),
    ('reverify_response_timeout_seconds', '120', 'Time to respond to spot-check'),
    ('email_domain_restriction', '@college.edu', 'Allowed email domain'),
    ('early_departure_counts_as_present', 'false', 'Whether early departure counts as attendance')
ON CONFLICT (key) DO NOTHING;

-- ============================================================
-- Refresh Tokens (for JWT rotation)
-- ============================================================
CREATE TABLE IF NOT EXISTS refresh_tokens (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    family_id   UUID NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    replaced_by UUID REFERENCES refresh_tokens(id)
);

-- ============================================================
-- Indexes for Hot Query Paths
-- ============================================================
CREATE INDEX IF NOT EXISTS idx_attendance_logs_session ON attendance_logs(session_id);
CREATE INDEX IF NOT EXISTS idx_attendance_logs_student ON attendance_logs(student_id);
CREATE INDEX IF NOT EXISTS idx_attendance_logs_status ON attendance_logs(status);
CREATE INDEX IF NOT EXISTS idx_attendance_logs_session_student ON attendance_logs(session_id, student_id);
CREATE INDEX IF NOT EXISTS idx_enrollments_course ON enrollments(course_id);
CREATE INDEX IF NOT EXISTS idx_enrollments_student ON enrollments(student_id);
CREATE INDEX IF NOT EXISTS idx_enrollments_active ON enrollments(course_id) WHERE dropped_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sessions_status ON attendance_sessions(status, expires_at);
CREATE INDEX IF NOT EXISTS idx_sessions_course ON attendance_sessions(course_id);
CREATE INDEX IF NOT EXISTS idx_sessions_professor ON attendance_sessions(professor_id, status);
CREATE INDEX IF NOT EXISTS idx_schedules_course_day ON schedules(course_id, day_of_week) WHERE is_active = TRUE;
CREATE INDEX IF NOT EXISTS idx_schedule_overrides_date ON schedule_overrides(override_date);
CREATE INDEX IF NOT EXISTS idx_leave_requests_student ON leave_requests(student_id, status);
CREATE INDEX IF NOT EXISTS idx_leave_requests_pending ON leave_requests(reviewed_by) WHERE status = 'PENDING';
CREATE INDEX IF NOT EXISTS idx_push_subs_user ON push_subscriptions(user_id) WHERE is_active = TRUE;
CREATE INDEX IF NOT EXISTS idx_reverify_session ON reverification_logs(session_id, student_id);
CREATE INDEX IF NOT EXISTS idx_users_role ON users(role) WHERE is_active = TRUE;
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family ON refresh_tokens(family_id);

-- ============================================================
-- Updated_at trigger function
-- ============================================================
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ language 'plpgsql';

CREATE OR REPLACE TRIGGER update_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();
