package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionRepo handles attendance session and log database operations.
type SessionRepo struct {
	db *pgxpool.Pool
}

func NewSessionRepo(db *pgxpool.Pool) *SessionRepo {
	return &SessionRepo{db: db}
}

// AttendanceSession represents a row in attendance_sessions.
type AttendanceSession struct {
	ID                      string
	ScheduleID              *string
	CourseID                string
	ProfessorID             string
	InitiatedAt             time.Time
	ExpiresAt               time.Time
	ClosedAt                *time.Time
	WindowSeconds           int
	ProfLatitude            float64
	ProfLongitude           float64
	ProfAccuracy            float64
	RadiusMetres            int
	SessionToken            string
	QRPayload               *string
	IsAdhoc                 bool
	AdhocReason             *string
	Status                  string
	ReverifyEnabled         bool
	ReverifyIntervalMinutes *int
	NextReverifyAt          *time.Time
	TotalReverifications    int
}

// CreateSession inserts a new attendance session.
func (r *SessionRepo) CreateSession(ctx context.Context, s *AttendanceSession) error {
	query := `
		INSERT INTO attendance_sessions (
			id, schedule_id, course_id, professor_id, expires_at,
			window_seconds, prof_latitude, prof_longitude, prof_accuracy,
			radius_metres, session_token, qr_payload, is_adhoc, adhoc_reason,
			status, reverify_enabled, reverify_interval_minutes, next_reverify_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			'OPEN', $15, $16, $17
		)`

	_, err := r.db.Exec(ctx, query,
		s.ID, s.ScheduleID, s.CourseID, s.ProfessorID, s.ExpiresAt,
		s.WindowSeconds, s.ProfLatitude, s.ProfLongitude, s.ProfAccuracy,
		s.RadiusMetres, s.SessionToken, s.QRPayload, s.IsAdhoc, s.AdhocReason,
		s.ReverifyEnabled, s.ReverifyIntervalMinutes, s.NextReverifyAt,
	)
	if err != nil {
		return fmt.Errorf("creating session: %w", err)
	}
	return nil
}

// HasOpenSessionForScheduleToday checks if there's already an OPEN session for this schedule today.
func (r *SessionRepo) HasOpenSessionForScheduleToday(ctx context.Context, scheduleID, professorID string) (bool, error) {
	query := `
		SELECT EXISTS(
			SELECT 1 FROM attendance_sessions
			WHERE (schedule_id = $1 OR professor_id = $2)
			  AND status = 'OPEN'
			  AND DATE(initiated_at) = CURRENT_DATE
		)`

	var exists bool
	err := r.db.QueryRow(ctx, query, scheduleID, professorID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("checking open session: %w", err)
	}
	return exists, nil
}

// GetSessionByID retrieves a session by its ID.
func (r *SessionRepo) GetSessionByID(ctx context.Context, sessionID string) (*AttendanceSession, error) {
	query := `
		SELECT id, schedule_id, course_id, professor_id, initiated_at, expires_at,
		       closed_at, window_seconds, prof_latitude, prof_longitude, prof_accuracy,
		       radius_metres, session_token, qr_payload, is_adhoc, adhoc_reason,
		       status, reverify_enabled, reverify_interval_minutes, next_reverify_at,
		       total_reverifications
		FROM attendance_sessions
		WHERE id = $1`

	var s AttendanceSession
	err := r.db.QueryRow(ctx, query, sessionID).Scan(
		&s.ID, &s.ScheduleID, &s.CourseID, &s.ProfessorID, &s.InitiatedAt, &s.ExpiresAt,
		&s.ClosedAt, &s.WindowSeconds, &s.ProfLatitude, &s.ProfLongitude, &s.ProfAccuracy,
		&s.RadiusMetres, &s.SessionToken, &s.QRPayload, &s.IsAdhoc, &s.AdhocReason,
		&s.Status, &s.ReverifyEnabled, &s.ReverifyIntervalMinutes, &s.NextReverifyAt,
		&s.TotalReverifications,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("session not found: %s", sessionID)
		}
		return nil, fmt.Errorf("querying session: %w", err)
	}
	return &s, nil
}

// CloseSession sets session status to CLOSED.
func (r *SessionRepo) CloseSession(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE attendance_sessions SET status = 'CLOSED', closed_at = NOW() WHERE id = $1`,
		sessionID)
	return err
}

// ExpireSession sets session status to EXPIRED.
func (r *SessionRepo) ExpireSession(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE attendance_sessions SET status = 'EXPIRED', closed_at = NOW() WHERE id = $1`,
		sessionID)
	return err
}

// GetExpiredOpenSessions returns all sessions that are OPEN but past their expiry time.
func (r *SessionRepo) GetExpiredOpenSessions(ctx context.Context) ([]AttendanceSession, error) {
	query := `
		SELECT id, schedule_id, course_id, professor_id, initiated_at, expires_at,
		       closed_at, window_seconds, prof_latitude, prof_longitude, prof_accuracy,
		       radius_metres, session_token, qr_payload, is_adhoc, adhoc_reason,
		       status, reverify_enabled, reverify_interval_minutes, next_reverify_at,
		       total_reverifications
		FROM attendance_sessions
		WHERE status = 'OPEN' AND expires_at < NOW()`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("querying expired sessions: %w", err)
	}
	defer rows.Close()

	var sessions []AttendanceSession
	for rows.Next() {
		var s AttendanceSession
		if err := rows.Scan(
			&s.ID, &s.ScheduleID, &s.CourseID, &s.ProfessorID, &s.InitiatedAt, &s.ExpiresAt,
			&s.ClosedAt, &s.WindowSeconds, &s.ProfLatitude, &s.ProfLongitude, &s.ProfAccuracy,
			&s.RadiusMetres, &s.SessionToken, &s.QRPayload, &s.IsAdhoc, &s.AdhocReason,
			&s.Status, &s.ReverifyEnabled, &s.ReverifyIntervalMinutes, &s.NextReverifyAt,
			&s.TotalReverifications,
		); err != nil {
			return nil, fmt.Errorf("scanning session: %w", err)
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

// ── Attendance Logs ─────────────────────────────────────────────────

// AttendanceLog represents a row in attendance_logs.
type AttendanceLog struct {
	ID                string
	SessionID         string
	StudentID         string
	MarkedAt          time.Time
	StudentLatitude   *float64
	StudentLongitude  *float64
	StudentAccuracy   *float64
	DistanceMetres    *float64
	ValidationMethod  string
	Status            string
	RejectionReason   *string
	FlagReasons       []string
	IPAddress         *string
	DeviceFingerprint *string
	ManuallyAddedBy   *string
	ManualAddReason   *string
}

// InsertAttendanceLog inserts a single attendance log entry.
func (r *SessionRepo) InsertAttendanceLog(ctx context.Context, log *AttendanceLog) error {
	query := `
		INSERT INTO attendance_logs (
			id, session_id, student_id, student_latitude, student_longitude,
			student_accuracy, distance_metres, validation_method, status,
			rejection_reason, flag_reasons, ip_address, device_fingerprint,
			manually_added_by, manual_add_reason
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8::validation_method, $9::attendance_status,
			$10, $11, $12::inet, $13, $14, $15
		)
		ON CONFLICT (session_id, student_id) DO NOTHING`

	_, err := r.db.Exec(ctx, query,
		log.ID, log.SessionID, log.StudentID, log.StudentLatitude, log.StudentLongitude,
		log.StudentAccuracy, log.DistanceMetres, log.ValidationMethod, log.Status,
		log.RejectionReason, log.FlagReasons, log.IPAddress, log.DeviceFingerprint,
		log.ManuallyAddedBy, log.ManualAddReason,
	)
	if err != nil {
		return fmt.Errorf("inserting attendance log: %w", err)
	}
	return nil
}

// BatchInsertAbsentRecords inserts ABSENT records for all enrolled students who didn't mark.
func (r *SessionRepo) BatchInsertAbsentRecords(ctx context.Context, sessionID, courseID string, presentStudentIDs []string) (int64, error) {
	query := `
		INSERT INTO attendance_logs (id, session_id, student_id, validation_method, status)
		SELECT gen_random_uuid(), $1, e.student_id, 'GPS', 'ABSENT'
		FROM enrollments e
		WHERE e.course_id = $2
		  AND e.dropped_at IS NULL
		  AND e.student_id NOT IN (
			SELECT student_id FROM attendance_logs WHERE session_id = $1
		  )
		ON CONFLICT (session_id, student_id) DO NOTHING`

	tag, err := r.db.Exec(ctx, query, sessionID, courseID)
	if err != nil {
		return 0, fmt.Errorf("batch inserting absent records: %w", err)
	}
	return tag.RowsAffected(), nil
}

// GetExistingLogForStudent checks if a student already has a log for this session.
func (r *SessionRepo) GetExistingLogForStudent(ctx context.Context, sessionID, studentID string) (*AttendanceLog, error) {
	query := `
		SELECT id, session_id, student_id, marked_at, student_latitude, student_longitude,
		       student_accuracy, distance_metres, validation_method, status,
		       rejection_reason, flag_reasons, ip_address, device_fingerprint,
		       manually_added_by, manual_add_reason
		FROM attendance_logs
		WHERE session_id = $1 AND student_id = $2`

	var l AttendanceLog
	err := r.db.QueryRow(ctx, query, sessionID, studentID).Scan(
		&l.ID, &l.SessionID, &l.StudentID, &l.MarkedAt, &l.StudentLatitude, &l.StudentLongitude,
		&l.StudentAccuracy, &l.DistanceMetres, &l.ValidationMethod, &l.Status,
		&l.RejectionReason, &l.FlagReasons, &l.IPAddress, &l.DeviceFingerprint,
		&l.ManuallyAddedBy, &l.ManualAddReason,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // no existing log — this is expected
		}
		return nil, fmt.Errorf("querying existing log: %w", err)
	}
	return &l, nil
}

// CountSessionMarks returns the number of students who have marked attendance in a session.
func (r *SessionRepo) CountSessionMarks(ctx context.Context, sessionID string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM attendance_logs WHERE session_id = $1 AND status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED')`,
		sessionID).Scan(&count)
	return count, err
}

// GetSessionSummary returns counts for session close response.
type SessionSummary struct {
	TotalPresent int
	TotalAbsent  int
	TotalFlagged int
	TotalManual  int
}

func (r *SessionRepo) GetSessionSummary(ctx context.Context, sessionID string) (*SessionSummary, error) {
	query := `
		SELECT
			COUNT(*) FILTER (WHERE status = 'PRESENT') AS present,
			COUNT(*) FILTER (WHERE status = 'ABSENT') AS absent,
			COUNT(*) FILTER (WHERE status = 'FLAGGED') AS flagged,
			COUNT(*) FILTER (WHERE status = 'MANUALLY_MARKED') AS manual
		FROM attendance_logs
		WHERE session_id = $1`

	var s SessionSummary
	err := r.db.QueryRow(ctx, query, sessionID).Scan(
		&s.TotalPresent, &s.TotalAbsent, &s.TotalFlagged, &s.TotalManual)
	if err != nil {
		return nil, fmt.Errorf("querying session summary: %w", err)
	}
	return &s, nil
}
