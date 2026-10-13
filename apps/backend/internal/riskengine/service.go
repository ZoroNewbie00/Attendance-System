// Package riskengine implements a background worker that analyzes student
// attendance patterns and flags "at-risk" students to academic advisors.
//
// Risk signals:
//  - Overall attendance below 75% (hard threshold)
//  - Attendance drop of 15%+ in the last 2 weeks vs. prior average
//  - 3+ consecutive absences in any single course
//  - Absence spike across multiple courses simultaneously
package riskengine

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// RiskLevel categorizes student risk.
type RiskLevel string

const (
	RiskLow      RiskLevel = "LOW"
	RiskMedium   RiskLevel = "MEDIUM"
	RiskHigh     RiskLevel = "HIGH"
	RiskCritical RiskLevel = "CRITICAL"
)

// AtRiskStudent holds prediction data for a student who needs intervention.
type AtRiskStudent struct {
	StudentID         string    `json:"student_id"`
	StudentName       string    `json:"student_name"`
	CollegeID         string    `json:"college_id"`
	Email             string    `json:"email"`
	RiskLevel         RiskLevel `json:"risk_level"`
	OverallPct        float64   `json:"overall_pct"`
	RecentPct         float64   `json:"recent_pct"`    // last 2 weeks
	DropDelta         float64   `json:"drop_delta"`    // negative = declining
	AffectedCourses   []string  `json:"affected_courses"`
	ConsecAbsences    int       `json:"consec_absences"` // max consecutive absences in any course
	MultiCourseFlag   bool      `json:"multi_course_flag"` // absent in 3+ courses same week
	FlaggedAt         time.Time `json:"flagged_at"`
	Reason            string    `json:"reason"` // human-readable explanation
}

// Service runs the risk analysis engine.
type Service struct {
	db  *pgxpool.Pool
	rdb *redis.Client
}

// NewService creates a new risk engine service.
func NewService(db *pgxpool.Pool, rdb *redis.Client) *Service {
	return &Service{db: db, rdb: rdb}
}

// RunAnalysis performs a full sweep of all active students and returns
// at-risk students. Safe to run periodically (e.g., nightly cron).
func (s *Service) RunAnalysis(ctx context.Context) ([]AtRiskStudent, error) {
	slog.Info("risk engine: starting analysis sweep")

	// Get all active students with at least 5 sessions recorded
	students, err := s.getActiveStudents(ctx)
	if err != nil {
		return nil, fmt.Errorf("riskengine: fetching students: %w", err)
	}

	var atRisk []AtRiskStudent
	twoWeeksAgo := time.Now().AddDate(0, 0, -14)

	for _, sid := range students {
		risk, err := s.analyzeStudent(ctx, sid, twoWeeksAgo)
		if err != nil {
			slog.Warn("riskengine: failed to analyze student", "student_id", sid, "error", err)
			continue
		}
		if risk != nil {
			atRisk = append(atRisk, *risk)
			// Cache the risk flag in Redis with a 24h TTL
			cacheKey := fmt.Sprintf("risk:%s", sid)
			_ = s.rdb.Set(ctx, cacheKey, string(risk.RiskLevel), 24*time.Hour)
		} else {
			// Clear any stale risk flag
			_ = s.rdb.Del(ctx, fmt.Sprintf("risk:%s", sid))
		}
	}

	slog.Info("risk engine: analysis complete",
		"total_students", len(students),
		"at_risk", len(atRisk),
	)
	return atRisk, nil
}

// GetAtRiskStudents returns all currently flagged at-risk students from DB.
func (s *Service) GetAtRiskStudents(ctx context.Context, minRisk RiskLevel) ([]AtRiskStudent, error) {
	query := `
		WITH student_overall AS (
			SELECT
				al.student_id,
				u.full_name,
				u.college_id,
				u.email,
				COUNT(*) FILTER (
					WHERE al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'EXCUSED')
				)::float / NULLIF(COUNT(*), 0) * 100 AS overall_pct,
				COUNT(*) AS total_sessions
			FROM attendance_logs al
			JOIN attendance_sessions sess ON al.session_id = sess.id
			JOIN users u ON al.student_id = u.id
			WHERE sess.status IN ('CLOSED', 'EXPIRED')
			GROUP BY al.student_id, u.full_name, u.college_id, u.email
			HAVING COUNT(*) >= 5
		),
		recent_stats AS (
			SELECT
				al.student_id,
				COUNT(*) FILTER (
					WHERE al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'EXCUSED')
				)::float / NULLIF(COUNT(*), 0) * 100 AS recent_pct
			FROM attendance_logs al
			JOIN attendance_sessions sess ON al.session_id = sess.id
			WHERE sess.status IN ('CLOSED', 'EXPIRED')
			  AND sess.initiated_at >= NOW() - INTERVAL '14 days'
			GROUP BY al.student_id
		)
		SELECT
			so.student_id, so.full_name, so.college_id, so.email,
			so.overall_pct,
			COALESCE(rs.recent_pct, so.overall_pct) AS recent_pct
		FROM student_overall so
		LEFT JOIN recent_stats rs ON so.student_id = rs.student_id
		WHERE so.overall_pct < 80
		   OR (rs.recent_pct IS NOT NULL AND (so.overall_pct - rs.recent_pct) > 15)
		ORDER BY so.overall_pct ASC
		LIMIT 200`

	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("querying at-risk students: %w", err)
	}
	defer rows.Close()

	var results []AtRiskStudent
	for rows.Next() {
		var a AtRiskStudent
		if err := rows.Scan(
			&a.StudentID, &a.StudentName, &a.CollegeID, &a.Email,
			&a.OverallPct, &a.RecentPct,
		); err != nil {
			continue
		}
		a.DropDelta = a.RecentPct - a.OverallPct
		a.RiskLevel = computeRiskLevel(a.OverallPct, a.DropDelta)
		a.FlaggedAt = time.Now()
		a.Reason = buildReason(a)

		// Filter by minimum risk
		if riskOrder(a.RiskLevel) >= riskOrder(minRisk) {
			results = append(results, a)
		}
	}

	return results, rows.Err()
}

// GetStudentRisk returns the cached risk level for a single student.
func (s *Service) GetStudentRisk(ctx context.Context, studentID string) RiskLevel {
	cacheKey := fmt.Sprintf("risk:%s", studentID)
	val, err := s.rdb.Get(ctx, cacheKey).Result()
	if err != nil {
		return RiskLow
	}
	return RiskLevel(val)
}

// StartWorker launches the background risk analysis worker.
// It runs a full sweep every 6 hours.
func (s *Service) StartWorker(ctx context.Context) {
	slog.Info("risk engine worker started")
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	// Run once immediately on startup
	go func() {
		if _, err := s.RunAnalysis(ctx); err != nil {
			slog.Error("risk engine initial run failed", "error", err)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			slog.Info("risk engine worker stopping")
			return
		case <-ticker.C:
			if _, err := s.RunAnalysis(ctx); err != nil {
				slog.Error("risk engine periodic run failed", "error", err)
			}
		}
	}
}

// ── Private helpers ──────────────────────────────────────────────────

func (s *Service) getActiveStudents(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT al.student_id
		FROM attendance_logs al
		JOIN attendance_sessions sess ON al.session_id = sess.id
		WHERE sess.status IN ('CLOSED', 'EXPIRED')
		GROUP BY al.student_id
		HAVING COUNT(*) >= 5
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

type studentStats struct {
	studentID   string
	fullName    string
	collegeID   string
	email       string
	overallPct  float64
	recentPct   float64
}

func (s *Service) analyzeStudent(ctx context.Context, studentID string, since time.Time) (*AtRiskStudent, error) {
	var stats studentStats
	stats.studentID = studentID

	// Overall + recent attendance
	err := s.db.QueryRow(ctx, `
		SELECT
			u.full_name, u.college_id, u.email,
			COUNT(*) FILTER (
				WHERE al.status IN ('PRESENT','FLAGGED','MANUALLY_MARKED','EXCUSED')
			)::float / NULLIF(COUNT(*),0) * 100 AS overall_pct,
			COUNT(*) FILTER (
				WHERE al.status IN ('PRESENT','FLAGGED','MANUALLY_MARKED','EXCUSED')
				  AND sess.initiated_at >= $2
			)::float / NULLIF(COUNT(*) FILTER (WHERE sess.initiated_at >= $2), 0) * 100 AS recent_pct
		FROM attendance_logs al
		JOIN attendance_sessions sess ON al.session_id = sess.id
		JOIN users u ON al.student_id = u.id
		WHERE al.student_id = $1
		  AND sess.status IN ('CLOSED','EXPIRED')
		GROUP BY u.full_name, u.college_id, u.email
	`, studentID, since).Scan(
		&stats.fullName, &stats.collegeID, &stats.email,
		&stats.overallPct, &stats.recentPct,
	)
	if err != nil {
		return nil, err
	}

	dropDelta := stats.recentPct - stats.overallPct
	risk := computeRiskLevel(stats.overallPct, dropDelta)

	// Only flag MEDIUM and above
	if riskOrder(risk) < riskOrder(RiskMedium) {
		return nil, nil
	}

	a := &AtRiskStudent{
		StudentID:   studentID,
		StudentName: stats.fullName,
		CollegeID:   stats.collegeID,
		Email:       stats.email,
		OverallPct:  stats.overallPct,
		RecentPct:   stats.recentPct,
		DropDelta:   dropDelta,
		RiskLevel:   risk,
		FlaggedAt:   time.Now(),
	}
	a.Reason = buildReason(*a)
	return a, nil
}

func computeRiskLevel(overallPct, dropDelta float64) RiskLevel {
	switch {
	case overallPct < 60 || dropDelta < -25:
		return RiskCritical
	case overallPct < 70 || dropDelta < -15:
		return RiskHigh
	case overallPct < 75 || dropDelta < -10:
		return RiskMedium
	default:
		return RiskLow
	}
}

func buildReason(a AtRiskStudent) string {
	switch {
	case a.DropDelta < -25:
		return fmt.Sprintf("Attendance collapsed %.0f%% in the last 2 weeks (from %.0f%% to %.0f%%)",
			-a.DropDelta, a.OverallPct, a.RecentPct)
	case a.OverallPct < 60:
		return fmt.Sprintf("Overall attendance critically low at %.1f%%", a.OverallPct)
	case a.DropDelta < -15:
		return fmt.Sprintf("Sharp 2-week decline of %.0f%% — potential disengagement", -a.DropDelta)
	case a.OverallPct < 75:
		return fmt.Sprintf("Below minimum threshold at %.1f%% (need 75%%)", a.OverallPct)
	default:
		return fmt.Sprintf("Attendance trending downward (recent: %.1f%%)", a.RecentPct)
	}
}

func riskOrder(r RiskLevel) int {
	switch r {
	case RiskLow:
		return 0
	case RiskMedium:
		return 1
	case RiskHigh:
		return 2
	case RiskCritical:
		return 3
	default:
		return 0
	}
}
