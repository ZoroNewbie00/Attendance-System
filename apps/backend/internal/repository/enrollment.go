package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnrollmentRepo handles enrollment queries.
type EnrollmentRepo struct {
	db *pgxpool.Pool
}

func NewEnrollmentRepo(db *pgxpool.Pool) *EnrollmentRepo {
	return &EnrollmentRepo{db: db}
}

// IsStudentEnrolled checks if a student is actively enrolled in a course.
func (r *EnrollmentRepo) IsStudentEnrolled(ctx context.Context, studentID, courseID string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM enrollments
			WHERE student_id = $1 AND course_id = $2 AND dropped_at IS NULL
		)`, studentID, courseID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("checking enrollment: %w", err)
	}
	return exists, nil
}

// CountActiveEnrollments returns the number of active enrollments for a course.
func (r *EnrollmentRepo) CountActiveEnrollments(ctx context.Context, courseID string) (int, error) {
	var count int
	err := r.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM enrollments WHERE course_id = $1 AND dropped_at IS NULL`,
		courseID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting enrollments: %w", err)
	}
	return count, nil
}

// GetEnrolledStudentIDs returns all active student IDs for a course.
func (r *EnrollmentRepo) GetEnrolledStudentIDs(ctx context.Context, courseID string) ([]string, error) {
	rows, err := r.db.Query(ctx,
		`SELECT student_id FROM enrollments WHERE course_id = $1 AND dropped_at IS NULL`,
		courseID)
	if err != nil {
		return nil, fmt.Errorf("querying enrolled students: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ScheduleRepo handles schedule queries.
type ScheduleRepo struct {
	db *pgxpool.Pool
}

func NewScheduleRepo(db *pgxpool.Pool) *ScheduleRepo {
	return &ScheduleRepo{db: db}
}

// ValidateScheduleOwnership checks that the professor owns the given schedule.
func (r *ScheduleRepo) ValidateScheduleOwnership(ctx context.Context, scheduleID, professorID string) (bool, string, error) {
	var courseID string
	err := r.db.QueryRow(ctx,
		`SELECT course_id FROM schedules
		 WHERE id = $1 AND professor_id = $2 AND is_active = TRUE`,
		scheduleID, professorID).Scan(&courseID)
	if err != nil {
		return false, "", fmt.Errorf("validating schedule: %w", err)
	}
	return true, courseID, nil
}

// IsScheduleCancelledToday checks if the schedule has a CANCEL override for today.
func (r *ScheduleRepo) IsScheduleCancelledToday(ctx context.Context, scheduleID string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM schedule_overrides
			WHERE original_schedule_id = $1
			  AND override_date = CURRENT_DATE
			  AND override_type = 'CANCEL'
		)`, scheduleID).Scan(&exists)
	return exists, err
}
