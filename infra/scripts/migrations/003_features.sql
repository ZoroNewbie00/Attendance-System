-- ============================================================
-- AttendSync — Migration 003: Feature Expansion
-- WebAuthn/Passkeys, Gamification, Risk Engine, SSO, ICS
-- ============================================================
-- Run with: psql -U attendsync_user -d attendsync -f 003_features.sql
-- ============================================================

-- ============================================================
-- WebAuthn Credentials (Passkeys)
-- ============================================================
CREATE TABLE IF NOT EXISTS webauthn_credentials (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    credential_id   TEXT UNIQUE NOT NULL,    -- base64url credential id from browser
    student_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    public_key      BYTEA NOT NULL,           -- COSE-encoded public key
    aaguid          TEXT,                     -- Authenticator AAGUID (identifies device type)
    sign_count      INTEGER DEFAULT 0,        -- Replay attack prevention counter
    transports      JSONB DEFAULT '[]',       -- ["internal"] = platform, ["usb"] = security key
    device_name     VARCHAR(255),             -- e.g. "iPhone 15 Pro — FaceID"
    registered_at   TIMESTAMPTZ DEFAULT NOW(),
    last_used_at    TIMESTAMPTZ,
    updated_at      TIMESTAMPTZ DEFAULT NOW(),
    CONSTRAINT sign_count_positive CHECK (sign_count >= 0)
);

CREATE INDEX IF NOT EXISTS idx_webauthn_student ON webauthn_credentials (student_id);

-- ============================================================
-- SSO Provider Links
-- Maps institutional SSO identities → internal users
-- ============================================================
CREATE TABLE IF NOT EXISTS sso_identities (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider     VARCHAR(20) NOT NULL CHECK (provider IN ('microsoft', 'google', 'saml')),
    provider_sub TEXT NOT NULL,        -- unique ID from the provider (oid/sub)
    email        VARCHAR(255) NOT NULL,
    linked_at    TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (provider, provider_sub)
);

CREATE INDEX IF NOT EXISTS idx_sso_identities_user ON sso_identities (user_id);
CREATE INDEX IF NOT EXISTS idx_sso_identities_email ON sso_identities (email);

-- ============================================================
-- Student Gamification Streaks (denormalized for speed)
-- ============================================================
CREATE TABLE IF NOT EXISTS student_streaks (
    student_id       UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    current_streak   INTEGER DEFAULT 0,
    longest_streak   INTEGER DEFAULT 0,
    total_present    INTEGER DEFAULT 0,
    last_attended_at TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Student At-Risk Flags (set by the risk engine worker)
-- ============================================================
CREATE TABLE IF NOT EXISTS student_risk_flags (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    risk_level     VARCHAR(10) NOT NULL CHECK (risk_level IN ('LOW','MEDIUM','HIGH','CRITICAL')),
    overall_pct    NUMERIC(5,2),
    recent_pct     NUMERIC(5,2),
    drop_delta     NUMERIC(5,2),
    reason         TEXT,
    affected_courses TEXT[],
    flagged_at     TIMESTAMPTZ DEFAULT NOW(),
    resolved_at    TIMESTAMPTZ,          -- set when advisor marks as resolved
    resolved_by    UUID REFERENCES users(id),
    resolution_note TEXT,
    UNIQUE (student_id, flagged_at)      -- prevent duplicate flags on same run
);

CREATE INDEX IF NOT EXISTS idx_risk_flags_student ON student_risk_flags (student_id);
CREATE INDEX IF NOT EXISTS idx_risk_flags_level ON student_risk_flags (risk_level);
CREATE INDEX IF NOT EXISTS idx_risk_flags_unresolved ON student_risk_flags (resolved_at)
    WHERE resolved_at IS NULL;

-- ============================================================
-- ICS Calendar Imports
-- Tracks uploaded timetable files and their parse status
-- ============================================================
CREATE TABLE IF NOT EXISTS ics_imports (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    professor_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    filename       VARCHAR(255) NOT NULL,
    file_hash      VARCHAR(64),             -- SHA-256 of uploaded file (dedup)
    events_found   INTEGER DEFAULT 0,
    schedules_created INTEGER DEFAULT 0,
    status         VARCHAR(20) DEFAULT 'PENDING'
                   CHECK (status IN ('PENDING','PROCESSING','DONE','ERROR')),
    error_message  TEXT,
    imported_at    TIMESTAMPTZ DEFAULT NOW(),
    processed_at   TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ics_imports_professor ON ics_imports (professor_id);

-- ============================================================
-- Auto-Open Session Rules (from ICS / Google Calendar)
-- When enabled, sessions open automatically N minutes before class
-- ============================================================
CREATE TABLE IF NOT EXISTS auto_session_rules (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    schedule_id      UUID NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
    professor_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    lead_minutes     SMALLINT DEFAULT 2,    -- open session N minutes before class
    window_seconds   SMALLINT DEFAULT 300,  -- session window duration
    reverify_enabled BOOLEAN DEFAULT FALSE,
    is_active        BOOLEAN DEFAULT TRUE,
    created_at       TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (schedule_id)
);

-- ============================================================
-- Indexes for new query patterns
-- ============================================================

-- Streak queries hit attendance_logs ordered by session date frequently
CREATE INDEX IF NOT EXISTS idx_att_logs_student_date 
    ON attendance_logs (student_id, session_id);

-- Risk engine needs efficient date-range scans
CREATE INDEX IF NOT EXISTS idx_att_sessions_initiated_at 
    ON attendance_sessions (initiated_at)
    WHERE status IN ('CLOSED', 'EXPIRED');

-- ============================================================
-- Note: attendance_sessions already has initiated_at, closed_at,
-- and is_adhoc columns from migration 001 — no changes needed here.
-- ============================================================

-- ============================================================
-- Views for convenience
-- ============================================================

CREATE OR REPLACE VIEW v_at_risk_students AS
SELECT
    rf.student_id,
    u.full_name,
    u.college_id,
    u.email,
    rf.risk_level,
    rf.overall_pct,
    rf.recent_pct,
    rf.drop_delta,
    rf.reason,
    rf.flagged_at
FROM student_risk_flags rf
JOIN users u ON rf.student_id = u.id
WHERE rf.resolved_at IS NULL
ORDER BY 
    CASE rf.risk_level
        WHEN 'CRITICAL' THEN 0
        WHEN 'HIGH' THEN 1
        WHEN 'MEDIUM' THEN 2
        ELSE 3
    END,
    rf.overall_pct ASC;

CREATE OR REPLACE VIEW v_student_streaks AS
SELECT
    ss.student_id,
    u.full_name,
    u.college_id,
    ss.current_streak,
    ss.longest_streak,
    ss.total_present,
    ss.last_attended_at
FROM student_streaks ss
JOIN users u ON ss.student_id = u.id
ORDER BY ss.current_streak DESC;
