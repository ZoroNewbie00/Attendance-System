-- ============================================================
-- AttendSync — Database Schema Migration 003: Enterprise Upgrades
-- ============================================================

-- ============================================================
-- WebAuthn / Passkeys Credentials
-- ============================================================
CREATE TABLE IF NOT EXISTS webauthn_credentials (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id    BYTEA NOT NULL UNIQUE,
    public_key       BYTEA NOT NULL,
    attestation_type VARCHAR(255) NOT NULL,
    sign_count       BIGINT DEFAULT 0,
    created_at       TIMESTAMPTZ DEFAULT NOW(),
    last_used_at     TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_webauthn_user ON webauthn_credentials(user_id);

-- ============================================================
-- SSO Identities
-- ============================================================
CREATE TABLE IF NOT EXISTS sso_identities (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider    VARCHAR(50) NOT NULL CHECK (provider IN ('GOOGLE', 'MICROSOFT', 'SAML')),
    provider_id VARCHAR(255) NOT NULL,
    email       VARCHAR(255) NOT NULL,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(provider, provider_id)
);

CREATE INDEX IF NOT EXISTS idx_sso_identities_user ON sso_identities(user_id);

-- ============================================================
-- BLE Beacons
-- ============================================================
CREATE TABLE IF NOT EXISTS ble_beacons (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    room_label  VARCHAR(50) NOT NULL,
    uuid        UUID NOT NULL,
    major       SMALLINT NOT NULL,
    minor       SMALLINT NOT NULL,
    is_active   BOOLEAN DEFAULT TRUE,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(uuid, major, minor)
);

CREATE INDEX IF NOT EXISTS idx_ble_beacons_room ON ble_beacons(room_label) WHERE is_active = TRUE;

-- ============================================================
-- Dropout Risk Profiles
-- ============================================================
CREATE TABLE IF NOT EXISTS student_risk_profiles (
    student_id  UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    is_at_risk  BOOLEAN DEFAULT FALSE,
    flagged_at  TIMESTAMPTZ,
    reason      TEXT,
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

-- ============================================================
-- Gamification Streaks
-- ============================================================
CREATE TABLE IF NOT EXISTS gamification_streaks (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    course_id        UUID NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    current_streak   SMALLINT DEFAULT 0,
    max_streak       SMALLINT DEFAULT 0,
    last_attended_at TIMESTAMPTZ,
    UNIQUE(student_id, course_id)
);

CREATE INDEX IF NOT EXISTS idx_gamification_student ON gamification_streaks(student_id);
