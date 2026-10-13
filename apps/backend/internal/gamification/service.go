// Package gamification implements attendance streaks, badges, and
// student engagement metrics for AttendSync.
package gamification

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// StreakInfo holds a student's current streak data.
type StreakInfo struct {
	StudentID      string    `json:"student_id"`
	CurrentStreak  int       `json:"current_streak"`  // consecutive present sessions
	LongestStreak  int       `json:"longest_streak"`
	LastAttendedAt time.Time `json:"last_attended_at"`
	TotalPresent   int       `json:"total_present"`
	Badges         []Badge   `json:"badges"`
	RankLabel      string    `json:"rank_label"`   // "Consistent", "On Fire", "Legend"
	FireEmoji      bool      `json:"fire_emoji"`   // show 🔥 if streak >= 7
}

// Badge represents an achievement earned by a student.
type Badge struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Emoji       string    `json:"emoji"`
	EarnedAt    time.Time `json:"earned_at"`
}

// Service manages gamification logic.
type Service struct {
	db  *pgxpool.Pool
	rdb *redis.Client
}

// NewService creates a new gamification service.
func NewService(db *pgxpool.Pool, rdb *redis.Client) *Service {
	return &Service{db: db, rdb: rdb}
}

// GetStreakInfo returns the current streak and badge info for a student.
func (s *Service) GetStreakInfo(ctx context.Context, studentID string) (*StreakInfo, error) {
	info := &StreakInfo{StudentID: studentID}

	// Try Redis cache first (streak updates are pushed on every mark)
	cacheKey := fmt.Sprintf("streak:%s", studentID)
	cachedStreak, err := s.rdb.HGetAll(ctx, cacheKey).Result()
	if err == nil && len(cachedStreak) > 0 {
		// Parse from cache
		if v, ok := cachedStreak["current"]; ok {
			fmt.Sscanf(v, "%d", &info.CurrentStreak)
		}
		if v, ok := cachedStreak["longest"]; ok {
			fmt.Sscanf(v, "%d", &info.LongestStreak)
		}
		if v, ok := cachedStreak["total"]; ok {
			fmt.Sscanf(v, "%d", &info.TotalPresent)
		}
	} else {
		// Compute from DB
		if err := s.computeStreak(ctx, studentID, info); err != nil {
			slog.Warn("failed to compute streak", "student_id", studentID, "error", err)
		}
		// Cache the result for 10 minutes
		_ = s.rdb.HSet(ctx, cacheKey,
			"current", info.CurrentStreak,
			"longest", info.LongestStreak,
			"total", info.TotalPresent,
		)
		_ = s.rdb.Expire(ctx, cacheKey, 10*time.Minute)
	}

	// Compute badges
	info.Badges = s.computeBadges(info)
	info.RankLabel = rankLabel(info.CurrentStreak)
	info.FireEmoji = info.CurrentStreak >= 7

	return info, nil
}

// computeStreak calculates the current and longest consecutive-present streaks
// from the attendance_logs table. A streak breaks on any ABSENT record.
func (s *Service) computeStreak(ctx context.Context, studentID string, info *StreakInfo) error {
	query := `
		SELECT
			al.status,
			s.initiated_at
		FROM attendance_logs al
		JOIN attendance_sessions s ON al.session_id = s.id
		WHERE al.student_id = $1
		  AND s.status IN ('CLOSED', 'EXPIRED')
		  AND al.status IN ('PRESENT', 'FLAGGED', 'MANUALLY_MARKED', 'ABSENT')
		ORDER BY s.initiated_at DESC`

	rows, err := s.db.Query(ctx, query, studentID)
	if err != nil {
		return fmt.Errorf("querying streak data: %w", err)
	}
	defer rows.Close()

	var current, longest int
	type sessionRecord struct {
		status    string
		sessionAt time.Time
	}
	var records []sessionRecord

	for rows.Next() {
		var r sessionRecord
		if err := rows.Scan(&r.status, &r.sessionAt); err != nil {
			continue
		}
		records = append(records, r)
	}

	// Walk from newest → oldest to compute current streak
	for i, r := range records {
		if r.status == "PRESENT" || r.status == "FLAGGED" || r.status == "MANUALLY_MARKED" {
			info.TotalPresent++
			if i == 0 || records[i-1].status != "ABSENT" {
				current++
			} else {
				if current > longest {
					longest = current
				}
				current = 1
			}
		} else {
			if current > longest {
				longest = current
			}
			if i == 0 {
				// Most recent session is absent — streak broken
				current = 0
			} else {
				current = 0
			}
		}
	}
	if current > longest {
		longest = current
	}

	info.CurrentStreak = current
	info.LongestStreak = longest

	if len(records) > 0 {
		for _, r := range records {
			if r.status == "PRESENT" || r.status == "FLAGGED" || r.status == "MANUALLY_MARKED" {
				info.LastAttendedAt = r.sessionAt
				break
			}
		}
	}

	return rows.Err()
}

// UpdateStreakOnMark is called after a successful attendance mark to
// invalidate the cache so the next read recomputes from DB.
func (s *Service) UpdateStreakOnMark(ctx context.Context, studentID string) {
	cacheKey := fmt.Sprintf("streak:%s", studentID)
	_ = s.rdb.Del(ctx, cacheKey)
}

// computeBadges awards badges based on streak and total attendance.
func (s *Service) computeBadges(info *StreakInfo) []Badge {
	var badges []Badge
	now := time.Now()

	if info.CurrentStreak >= 5 {
		badges = append(badges, Badge{
			ID:          "streak_5",
			Name:        "5-Class Streak",
			Description: "Attended 5 classes in a row",
			Emoji:       "🔥",
			EarnedAt:    now,
		})
	}
	if info.CurrentStreak >= 14 {
		badges = append(badges, Badge{
			ID:          "streak_14",
			Name:        "2-Week Warrior",
			Description: "14 consecutive classes attended",
			Emoji:       "⚡",
			EarnedAt:    now,
		})
	}
	if info.CurrentStreak >= 30 {
		badges = append(badges, Badge{
			ID:          "streak_30",
			Name:        "Month Legend",
			Description: "30 consecutive classes — absolute unit",
			Emoji:       "👑",
			EarnedAt:    now,
		})
	}
	if info.TotalPresent >= 100 {
		badges = append(badges, Badge{
			ID:          "century",
			Name:        "Century Club",
			Description: "100 classes attended",
			Emoji:       "💯",
			EarnedAt:    now,
		})
	}
	if info.LongestStreak >= 20 {
		badges = append(badges, Badge{
			ID:          "iron_attendance",
			Name:        "Iron Attendance",
			Description: "Personal best of 20+ consecutive sessions",
			Emoji:       "🏆",
			EarnedAt:    now,
		})
	}

	return badges
}

func rankLabel(streak int) string {
	switch {
	case streak >= 30:
		return "Legend"
	case streak >= 14:
		return "On Fire"
	case streak >= 7:
		return "Consistent"
	case streak >= 3:
		return "Building Up"
	default:
		return "Getting Started"
	}
}
