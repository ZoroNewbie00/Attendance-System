-- 002_leave_requests.sql
-- Migration: Add leave_requests table for the excuse workflow

CREATE TABLE IF NOT EXISTS leave_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id      UUID NOT NULL REFERENCES users(id),
    course_id       UUID NOT NULL REFERENCES courses(id),
    session_id      UUID REFERENCES attendance_sessions(id),  -- optional: specific session
    request_type    VARCHAR(20) NOT NULL CHECK (request_type IN ('MEDICAL', 'FAMILY', 'ACADEMIC', 'OTHER')),
    start_date      DATE NOT NULL,
    end_date        DATE NOT NULL,
    reason          TEXT NOT NULL,
    document_url    TEXT,  -- MinIO object key for uploaded proof
    status          VARCHAR(20) NOT NULL DEFAULT 'PENDING'
                    CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    reviewed_by     UUID REFERENCES users(id),
    review_note     TEXT,
    reviewed_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT valid_date_range CHECK (end_date >= start_date)
);

-- Indexes
CREATE INDEX IF NOT EXISTS idx_leave_requests_student ON leave_requests(student_id);
CREATE INDEX IF NOT EXISTS idx_leave_requests_course ON leave_requests(course_id);
CREATE INDEX IF NOT EXISTS idx_leave_requests_status ON leave_requests(status) WHERE status = 'PENDING';

-- Trigger for updated_at
CREATE TRIGGER set_leave_requests_updated_at
    BEFORE UPDATE ON leave_requests
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();

-- ════════════════════════════════════════════════════════════════════
-- Add EXCUSED to the attendance_status enum if not already present
-- ════════════════════════════════════════════════════════════════════
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_enum WHERE enumlabel = 'EXCUSED' AND enumtypid = 'attendance_status'::regtype) THEN
        ALTER TYPE attendance_status ADD VALUE 'EXCUSED';
    END IF;
END
$$;
