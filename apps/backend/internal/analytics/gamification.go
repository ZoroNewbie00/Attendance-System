package analytics

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

type GamificationService struct {
	db *pgxpool.Pool
}

func NewGamificationService(db *pgxpool.Pool) *GamificationService {
	return &GamificationService{db: db}
}

// StudentStreak holds the current and max streaks for a student in a course
type StudentStreak struct {
	CourseID      string `json:"course_id"`
	CurrentStreak int    `json:"current_streak"`
	MaxStreak     int    `json:"max_streak"`
}

// GetStreaks retrieves the streaks for all courses for a given student
func (g *GamificationService) GetStreaks(ctx context.Context, studentID string) ([]StudentStreak, error) {
	query := `
		SELECT course_id, current_streak, max_streak 
		FROM gamification_streaks
		WHERE student_id = $1
	`
	rows, err := g.db.Query(ctx, query, studentID)
	if err != nil {
		return nil, fmt.Errorf("failed to query streaks: %w", err)
	}
	defer rows.Close()

	var streaks []StudentStreak
	for rows.Next() {
		var s StudentStreak
		if err := rows.Scan(&s.CourseID, &s.CurrentStreak, &s.MaxStreak); err != nil {
			return nil, err
		}
		streaks = append(streaks, s)
	}

	return streaks, nil
}

// UpdatePlayerStreak is intended to be called asynchronously whenever a student is marked PRESENT.
// It will increment the streak. If they missed the class completely, it should reset the streak to 0.
func (g *GamificationService) UpdatePlayerStreak(ctx context.Context, studentID, courseID string, isPresent bool) error {
	if isPresent {
		query := `
			INSERT INTO gamification_streaks (student_id, course_id, current_streak, max_streak, last_attended_at)
			VALUES ($1, $2, 1, 1, NOW())
			ON CONFLICT (student_id, course_id)
			DO UPDATE SET 
				current_streak = gamification_streaks.current_streak + 1,
				max_streak = GREATEST(gamification_streaks.max_streak, gamification_streaks.current_streak + 1),
				last_attended_at = NOW()
		`
		_, err := g.db.Exec(ctx, query, studentID, courseID)
		if err != nil {
			slog.Error("Failed to increment gamification streak", "error", err)
			return err
		}
	} else {
		// Reset streak to 0 if absent
		query := `
			UPDATE gamification_streaks 
			SET current_streak = 0
			WHERE student_id = $1 AND course_id = $2
		`
		_, err := g.db.Exec(ctx, query, studentID, courseID)
		if err != nil {
			slog.Error("Failed to reset gamification streak", "error", err)
			return err
		}
	}
	return nil
}
