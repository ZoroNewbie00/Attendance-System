package analytics

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type DropoutRiskWorker struct {
	db *pgxpool.Pool
}

func NewDropoutRiskWorker(db *pgxpool.Pool) *DropoutRiskWorker {
	return &DropoutRiskWorker{db: db}
}

// RunNightly starts the worker loop to analyze dropout risk every 24 hours.
func (w *DropoutRiskWorker) RunNightly(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()

	// Run immediately on boot
	w.AnalyzeAllStudents(ctx)

	for {
		select {
		case <-ctx.Done():
			slog.Info("Dropout risk worker stopping")
			return
		case <-ticker.C:
			w.AnalyzeAllStudents(ctx)
		}
	}
}

func (w *DropoutRiskWorker) AnalyzeAllStudents(ctx context.Context) {
	slog.Info("Starting nightly dropout risk analysis")
	
	// PostgreSQL Query to find students who had a severe drop in attendance
	// comparing the last 14 days vs everything before that.
	query := `
		WITH StudentStats AS (
			SELECT 
				al.student_id,
				COUNT(*) FILTER (WHERE s.initiated_at < NOW() - INTERVAL '14 days' AND al.status = 'PRESENT') * 1.0 / 
					NULLIF(COUNT(*) FILTER (WHERE s.initiated_at < NOW() - INTERVAL '14 days'), 0) AS historical_pct,
				COUNT(*) FILTER (WHERE s.initiated_at >= NOW() - INTERVAL '14 days' AND al.status = 'PRESENT') * 1.0 / 
					NULLIF(COUNT(*) FILTER (WHERE s.initiated_at >= NOW() - INTERVAL '14 days'), 0) AS recent_pct,
				COUNT(*) FILTER (WHERE s.initiated_at >= NOW() - INTERVAL '14 days') as recent_sessions
			FROM attendance_logs al
			JOIN attendance_sessions s ON al.session_id = s.id
			GROUP BY al.student_id
		)
		SELECT student_id 
		FROM StudentStats
		WHERE 
			-- Condition: Historically good (>75%), but recently terrible (<40%) with at least 3 recent sessions
			(historical_pct >= 0.75 AND recent_pct <= 0.40 AND recent_sessions >= 3)
	`

	rows, err := w.db.Query(ctx, query)
	if err != nil {
		slog.Error("Failed to query dropout risks", "error", err)
		return
	}
	defer rows.Close()

	var atRiskStudentIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			continue
		}
		atRiskStudentIDs = append(atRiskStudentIDs, id)
	}

	if len(atRiskStudentIDs) == 0 {
		return
	}

	slog.Info("Identified at-risk students", "count", len(atRiskStudentIDs))

	// Upsert into a risk table or update the users table.
	// We use the student_risk_profiles table
	updateQuery := `
		INSERT INTO student_risk_profiles (student_id, is_at_risk, flagged_at, reason)
		VALUES ($1, TRUE, NOW(), 'Drastic attendance drop in the last 14 days')
		ON CONFLICT (student_id) 
		DO UPDATE SET 
			is_at_risk = TRUE, 
			flagged_at = NOW(), 
			reason = 'Drastic attendance drop in the last 14 days',
			updated_at = NOW()
	`

	tx, err := w.db.Begin(ctx)
	if err != nil {
		slog.Error("Failed to start transaction", "error", err)
		return
	}
	defer tx.Rollback(ctx)

	for _, studentID := range atRiskStudentIDs {
		if _, err := tx.Exec(ctx, updateQuery, studentID); err != nil {
			slog.Error("Failed to flag student", "student_id", studentID, "error", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		slog.Error("Failed to commit dropout risks", "error", err)
	}
}
