// Package analytics computes attendance statistics, shortage warnings,
// trend analysis, and generates exportable reports.
package analytics

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Service handles all analytics and reporting operations.
type Service struct {
	db *pgxpool.Pool
}

// NewService creates a new analytics service.
func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

// ════════════════════════════════════════════════════════════════════
// Student Attendance Summary
// ════════════════════════════════════════════════════════════════════

// CourseSummary holds per-course attendance stats for a student.
type CourseSummary struct {
	CourseID       string
	CourseName     string
	CourseCode     string
	TotalSessions  int
	PresentCount   int
	AbsentCount    int
	ExcusedCount   int
	FlaggedCount   int
	ManualCount    int
	AttendancePct  float64
	IsShort        bool
	SessionsNeeded int // how many more classes to reach 75%
	Trend          string // "IMPROVING", "DECLINING", "STABLE"
}

// GetStudentSummary returns per-course attendance stats for a student.
func (s *Service) GetStudentSummary(ctx context.Context, studentID string) ([]CourseSummary, float64, error) {
	query := `
		SELECT
			c.id, c.name, c.code,
			COUNT(DISTINCT al.session_id) AS total_sessions,
			COUNT(*) FILTER (WHERE al.status = 'PRESENT') AS present,
			COUNT(*) FILTER (WHERE al.status = 'ABSENT') AS absent,
			COUNT(*) FILTER (WHERE al.status = 'EXCUSED') AS excused,
			COUNT(*) FILTER (WHERE al.status = 'FLAGGED') AS flagged,
			COUNT(*) FILTER (WHERE al.status = 'MANUALLY_MARKED') AS manual
		FROM attendance_logs al
		JOIN attendance_sessions s ON al.session_id = s.id
		JOIN courses c ON s.course_id = c.id
		WHERE al.student_id = $1
		  AND s.status IN ('CLOSED', 'EXPIRED')
		GROUP BY c.id, c.name, c.code
		ORDER BY c.code`

	rows, err := s.db.Query(ctx, query, studentID)
	if err != nil {
		return nil, 0, fmt.Errorf("querying student summary: %w", err)
	}
	defer rows.Close()

	var summaries []CourseSummary
	var totalPresent, totalSessions int

	for rows.Next() {
		var cs CourseSummary
		if err := rows.Scan(
			&cs.CourseID, &cs.CourseName, &cs.CourseCode,
			&cs.TotalSessions, &cs.PresentCount, &cs.AbsentCount,
			&cs.ExcusedCount, &cs.FlaggedCount, &cs.ManualCount,
		); err != nil {
			return nil, 0, err
		}

		// Effective present = PRESENT + FLAGGED + MANUALLY_MARKED + EXCUSED
		effectivePresent := cs.PresentCount + cs.FlaggedCount + cs.ManualCount + cs.ExcusedCount
		if cs.TotalSessions > 0 {
			cs.AttendancePct = float64(effectivePresent) / float64(cs.TotalSessions) * 100
		}

		cs.IsShort = cs.AttendancePct < 75.0

		// Calculate sessions needed to reach 75%
		if cs.IsShort && cs.TotalSessions > 0 {
			// Need: (effectivePresent + x) / (totalSessions + x) >= 0.75
			// Solving: x >= (0.75 * totalSessions - effectivePresent) / 0.25
			needed := (0.75*float64(cs.TotalSessions) - float64(effectivePresent)) / 0.25
			if needed > 0 {
				cs.SessionsNeeded = int(needed) + 1
			}
		}

		totalPresent += effectivePresent
		totalSessions += cs.TotalSessions
		summaries = append(summaries, cs)
	}

	var overallPct float64
	if totalSessions > 0 {
		overallPct = float64(totalPresent) / float64(totalSessions) * 100
	}

	return summaries, overallPct, rows.Err()
}

// ════════════════════════════════════════════════════════════════════
// Course-Level Analytics (for Faculty/Admin)
// ════════════════════════════════════════════════════════════════════

// CourseAnalytics holds aggregate stats for a course.
type CourseAnalytics struct {
	CourseID           string
	CourseName         string
	TotalSessions      int
	AvgAttendancePct   float64
	TotalStudents      int
	StudentsAtRisk     int   // below 75%
	MostAbsentStudents []StudentRisk
	DayWiseBreakdown   []DayStats
}

// StudentRisk represents a student at risk of attendance shortage.
type StudentRisk struct {
	StudentID   string
	StudentName string
	CollegeID   string
	Present     int
	Total       int
	Pct         float64
	Needed      int
}

// DayStats holds per-day attendance stats.
type DayStats struct {
	Date        time.Time
	SessionID   string
	Present     int
	Absent      int
	Flagged     int
	Manual      int
	Total       int
	Pct         float64
}

// GetCourseAnalytics returns full analytics for a course.
func (s *Service) GetCourseAnalytics(ctx context.Context, courseID string) (*CourseAnalytics, error) {
	ca := &CourseAnalytics{CourseID: courseID}

	// Course info
	err := s.db.QueryRow(ctx, `SELECT name FROM courses WHERE id = $1`, courseID).Scan(&ca.CourseName)
	if err != nil {
		return nil, fmt.Errorf("course not found: %w", err)
	}

	// Total enrolled
	s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM enrollments WHERE course_id = $1 AND dropped_at IS NULL`,
		courseID).Scan(&ca.TotalStudents)

	// Total sessions
	s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM attendance_sessions WHERE course_id = $1 AND status IN ('CLOSED', 'EXPIRED')`,
		courseID).Scan(&ca.TotalSessions)

	// Students at risk (below 75%)
	atRiskQuery := `
		WITH student_stats AS (
			SELECT
				al.student_id,
				u.full_name,
				u.college_id,
				COUNT(*) FILTER (WHERE al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'EXCUSED')) AS present,
				COUNT(*) AS total
			FROM attendance_logs al
			JOIN attendance_sessions s ON al.session_id = s.id
			JOIN users u ON al.student_id = u.id
			WHERE s.course_id = $1
			  AND s.status IN ('CLOSED', 'EXPIRED')
			GROUP BY al.student_id, u.full_name, u.college_id
		)
		SELECT student_id, full_name, college_id, present, total
		FROM student_stats
		WHERE CASE WHEN total > 0 THEN (present::float / total * 100) ELSE 100 END < 75
		ORDER BY (present::float / total) ASC
		LIMIT 20`

	rows, err := s.db.Query(ctx, atRiskQuery, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var sr StudentRisk
		if err := rows.Scan(&sr.StudentID, &sr.StudentName, &sr.CollegeID, &sr.Present, &sr.Total); err != nil {
			continue
		}
		if sr.Total > 0 {
			sr.Pct = float64(sr.Present) / float64(sr.Total) * 100
			needed := (0.75*float64(sr.Total) - float64(sr.Present)) / 0.25
			if needed > 0 {
				sr.Needed = int(needed) + 1
			}
		}
		ca.MostAbsentStudents = append(ca.MostAbsentStudents, sr)
	}
	ca.StudentsAtRisk = len(ca.MostAbsentStudents)

	// Day-wise breakdown
	dayQuery := `
		SELECT
			DATE(s.initiated_at) AS session_date,
			s.id,
			COUNT(*) FILTER (WHERE al.status = 'PRESENT') AS present,
			COUNT(*) FILTER (WHERE al.status = 'ABSENT') AS absent,
			COUNT(*) FILTER (WHERE al.status = 'FLAGGED') AS flagged,
			COUNT(*) FILTER (WHERE al.status = 'MANUALLY_MARKED') AS manual,
			COUNT(*) AS total
		FROM attendance_sessions s
		JOIN attendance_logs al ON al.session_id = s.id
		WHERE s.course_id = $1 AND s.status IN ('CLOSED', 'EXPIRED')
		GROUP BY DATE(s.initiated_at), s.id
		ORDER BY session_date DESC
		LIMIT 30`

	dayRows, err := s.db.Query(ctx, dayQuery, courseID)
	if err != nil {
		return nil, err
	}
	defer dayRows.Close()

	var totalPctSum float64
	for dayRows.Next() {
		var ds DayStats
		if err := dayRows.Scan(&ds.Date, &ds.SessionID, &ds.Present, &ds.Absent, &ds.Flagged, &ds.Manual, &ds.Total); err != nil {
			continue
		}
		if ds.Total > 0 {
			ds.Pct = float64(ds.Present+ds.Flagged+ds.Manual) / float64(ds.Total) * 100
			totalPctSum += ds.Pct
		}
		ca.DayWiseBreakdown = append(ca.DayWiseBreakdown, ds)
	}

	if len(ca.DayWiseBreakdown) > 0 {
		ca.AvgAttendancePct = totalPctSum / float64(len(ca.DayWiseBreakdown))
	}

	return ca, nil
}

// ════════════════════════════════════════════════════════════════════
// Trend Detection
// ════════════════════════════════════════════════════════════════════

// CalculateTrend returns "IMPROVING", "DECLINING", or "STABLE" based on
// the last N sessions compared to the overall average.
func CalculateTrend(recentPct, overallPct float64) string {
	delta := recentPct - overallPct
	if delta > 5.0 {
		return "IMPROVING"
	}
	if delta < -5.0 {
		return "DECLINING"
	}
	return "STABLE"
}

// ════════════════════════════════════════════════════════════════════
// Shortage Warning Worker
// ════════════════════════════════════════════════════════════════════

// ShortageWarning represents a student who needs a shortage alert.
type ShortageWarning struct {
	StudentID   string
	CourseName  string
	CurrentPct  float64
	Needed      int
}

// GetShortageWarnings returns all students below the attendance threshold.
func (s *Service) GetShortageWarnings(ctx context.Context, threshold float64) ([]ShortageWarning, error) {
	query := `
		WITH stats AS (
			SELECT
				al.student_id,
				c.name AS course_name,
				COUNT(*) FILTER (WHERE al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'EXCUSED'))::float
					/ NULLIF(COUNT(*), 0) * 100 AS pct,
				COUNT(*) AS total,
				COUNT(*) FILTER (WHERE al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'EXCUSED')) AS present
			FROM attendance_logs al
			JOIN attendance_sessions s ON al.session_id = s.id
			JOIN courses c ON s.course_id = c.id
			WHERE s.status IN ('CLOSED', 'EXPIRED')
			GROUP BY al.student_id, c.name
		)
		SELECT student_id, course_name, pct,
		       CEIL((0.75 * total - present) / 0.25)::int AS needed
		FROM stats
		WHERE pct < $1 AND pct > 0
		ORDER BY pct ASC`

	rows, err := s.db.Query(ctx, query, threshold)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var warnings []ShortageWarning
	for rows.Next() {
		var w ShortageWarning
		if err := rows.Scan(&w.StudentID, &w.CourseName, &w.CurrentPct, &w.Needed); err != nil {
			slog.Warn("failed to scan shortage warning", "error", err)
			continue
		}
		warnings = append(warnings, w)
	}
	return warnings, rows.Err()
}
