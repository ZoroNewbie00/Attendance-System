// Package leave implements the leave/excuse request workflow.
// Students submit leave requests with supporting documents,
// professors approve/reject, and approved leaves are reflected
// as EXCUSED status in attendance records.
package leave

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Service handles leave request operations.
type Service struct {
	db *pgxpool.Pool
}

// NewService creates a new leave service.
func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

// Request represents a leave/excuse request.
type Request struct {
	ID          string     `json:"id"`
	StudentID   string     `json:"student_id"`
	CourseID    string     `json:"course_id"`
	SessionID   *string    `json:"session_id"`   // optional: specific session
	RequestType string     `json:"request_type"` // "MEDICAL", "FAMILY", "ACADEMIC", "OTHER"
	StartDate   time.Time  `json:"start_date"`
	EndDate     time.Time  `json:"end_date"`
	Reason      string     `json:"reason"`
	DocumentURL *string    `json:"document_url"` // uploaded to MinIO
	Status      string     `json:"status"`       // "PENDING", "APPROVED", "REJECTED"
	ReviewedBy  *string    `json:"reviewed_by"`
	ReviewNote  *string    `json:"review_note"`
	ReviewedAt  *time.Time `json:"reviewed_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// SubmitRequest creates a new leave request.
func (s *Service) SubmitRequest(ctx context.Context, req *Request) error {
	req.ID = uuid.NewString()
	req.Status = "PENDING"

	query := `
		INSERT INTO leave_requests (
			id, student_id, course_id, session_id, request_type,
			start_date, end_date, reason, document_url, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'PENDING')`

	_, err := s.db.Exec(ctx, query,
		req.ID, req.StudentID, req.CourseID, req.SessionID, req.RequestType,
		req.StartDate, req.EndDate, req.Reason, req.DocumentURL,
	)
	if err != nil {
		return fmt.Errorf("submitting leave request: %w", err)
	}

	slog.Info("leave request submitted",
		"request_id", req.ID,
		"student_id", req.StudentID,
		"course_id", req.CourseID,
		"type", req.RequestType,
	)
	return nil
}

// ApproveRequest approves a leave request and updates attendance records.
func (s *Service) ApproveRequest(ctx context.Context, requestID, reviewerID, note string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Get the request
	var req Request
	err = tx.QueryRow(ctx,
		`SELECT id, student_id, course_id, session_id, start_date, end_date
		 FROM leave_requests WHERE id = $1 AND status = 'PENDING'`,
		requestID,
	).Scan(&req.ID, &req.StudentID, &req.CourseID, &req.SessionID, &req.StartDate, &req.EndDate)
	if err != nil {
		if err == pgx.ErrNoRows {
			return fmt.Errorf("request not found or already processed")
		}
		return err
	}

	// Update request status
	_, err = tx.Exec(ctx,
		`UPDATE leave_requests
		 SET status = 'APPROVED', reviewed_by = $2, review_note = $3, reviewed_at = NOW()
		 WHERE id = $1`,
		requestID, reviewerID, note,
	)
	if err != nil {
		return err
	}

	// Update attendance logs to EXCUSED for the date range
	if req.SessionID != nil {
		// Specific session excuse
		_, err = tx.Exec(ctx,
			`UPDATE attendance_logs SET status = 'EXCUSED'
			 WHERE session_id = $1 AND student_id = $2 AND status = 'ABSENT'`,
			*req.SessionID, req.StudentID,
		)
	} else {
		// Date range excuse
		_, err = tx.Exec(ctx,
			`UPDATE attendance_logs al SET status = 'EXCUSED'
			 FROM attendance_sessions s
			 WHERE al.session_id = s.id
			   AND al.student_id = $1
			   AND s.course_id = $2
			   AND DATE(s.initiated_at) BETWEEN $3 AND $4
			   AND al.status = 'ABSENT'`,
			req.StudentID, req.CourseID, req.StartDate, req.EndDate,
		)
	}
	if err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	slog.Info("leave request approved",
		"request_id", requestID,
		"reviewer_id", reviewerID,
		"student_id", req.StudentID,
	)
	return nil
}

// RejectRequest rejects a leave request.
func (s *Service) RejectRequest(ctx context.Context, requestID, reviewerID, note string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE leave_requests
		 SET status = 'REJECTED', reviewed_by = $2, review_note = $3, reviewed_at = NOW()
		 WHERE id = $1 AND status = 'PENDING'`,
		requestID, reviewerID, note,
	)
	if err != nil {
		return fmt.Errorf("rejecting leave request: %w", err)
	}

	slog.Info("leave request rejected",
		"request_id", requestID,
		"reviewer_id", reviewerID,
	)
	return nil
}

// GetPendingForProfessor returns pending leave requests for courses the professor teaches.
func (s *Service) GetPendingForProfessor(ctx context.Context, professorID string) ([]Request, error) {
	query := `
		SELECT lr.id, lr.student_id, lr.course_id, lr.session_id, lr.request_type,
		       lr.start_date, lr.end_date, lr.reason, lr.document_url, lr.status,
		       lr.reviewed_by, lr.review_note, lr.reviewed_at, lr.created_at
		FROM leave_requests lr
		JOIN courses c ON lr.course_id = c.id
		JOIN schedules sch ON sch.course_id = c.id AND sch.professor_id = $1
		WHERE lr.status = 'PENDING'
		ORDER BY lr.created_at ASC`

	rows, err := s.db.Query(ctx, query, professorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []Request
	for rows.Next() {
		var r Request
		if err := rows.Scan(
			&r.ID, &r.StudentID, &r.CourseID, &r.SessionID, &r.RequestType,
			&r.StartDate, &r.EndDate, &r.Reason, &r.DocumentURL, &r.Status,
			&r.ReviewedBy, &r.ReviewNote, &r.ReviewedAt, &r.CreatedAt,
		); err != nil {
			continue
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}

// GetByDocumentKey finds the leave request a stored document belongs to,
// so the document-viewing endpoint can check the requester is allowed to
// see it before handing out a presigned URL.
func (s *Service) GetByDocumentKey(ctx context.Context, documentKey string) (*Request, error) {
	query := `
		SELECT id, student_id, course_id, session_id, request_type,
		       start_date, end_date, reason, document_url, status,
		       reviewed_by, review_note, reviewed_at, created_at
		FROM leave_requests
		WHERE document_url = $1`

	var r Request
	err := s.db.QueryRow(ctx, query, documentKey).Scan(
		&r.ID, &r.StudentID, &r.CourseID, &r.SessionID, &r.RequestType,
		&r.StartDate, &r.EndDate, &r.Reason, &r.DocumentURL, &r.Status,
		&r.ReviewedBy, &r.ReviewNote, &r.ReviewedAt, &r.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetStudentRequests returns all leave requests for a student.
func (s *Service) GetStudentRequests(ctx context.Context, studentID string) ([]Request, error) {
	query := `
		SELECT id, student_id, course_id, session_id, request_type,
		       start_date, end_date, reason, document_url, status,
		       reviewed_by, review_note, reviewed_at, created_at
		FROM leave_requests
		WHERE student_id = $1
		ORDER BY created_at DESC
		LIMIT 50`

	rows, err := s.db.Query(ctx, query, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []Request
	for rows.Next() {
		var r Request
		if err := rows.Scan(
			&r.ID, &r.StudentID, &r.CourseID, &r.SessionID, &r.RequestType,
			&r.StartDate, &r.EndDate, &r.Reason, &r.DocumentURL, &r.Status,
			&r.ReviewedBy, &r.ReviewNote, &r.ReviewedAt, &r.CreatedAt,
		); err != nil {
			continue
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}
