// Package attendance implements the AttendanceService gRPC server.
// This is the core of the AttendSync system — it handles session lifecycle,
// attendance marking with the 8-layer anti-spoofing pipeline, manual overrides,
// QR fallback, and real-time streaming.
package attendance

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/attendsync/backend/internal/auth"
	"github.com/attendsync/backend/internal/config"
	"github.com/attendsync/backend/internal/middleware"
	"github.com/attendsync/backend/internal/repository"
	"github.com/attendsync/backend/internal/session"
	"github.com/attendsync/backend/internal/validation"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Service implements the AttendanceService gRPC server.
type Service struct {
	cfg          *config.Config
	sessionRepo  *repository.SessionRepo
	userRepo     *repository.UserRepo
	enrollRepo   *repository.EnrollmentRepo
	scheduleRepo *repository.ScheduleRepo
	sessMgr      *session.Manager
	pipeline     *validation.Pipeline
	rdb          *redis.Client
}

// NewService creates a new AttendanceService.
func NewService(
	cfg *config.Config,
	sessionRepo *repository.SessionRepo,
	userRepo *repository.UserRepo,
	enrollRepo *repository.EnrollmentRepo,
	scheduleRepo *repository.ScheduleRepo,
	sessMgr *session.Manager,
	pipeline *validation.Pipeline,
	rdb *redis.Client,
) *Service {
	return &Service{
		cfg:          cfg,
		sessionRepo:  sessionRepo,
		userRepo:     userRepo,
		enrollRepo:   enrollRepo,
		scheduleRepo: scheduleRepo,
		sessMgr:      sessMgr,
		pipeline:     pipeline,
		rdb:          rdb,
	}
}

// ════════════════════════════════════════════════════════════════════
// StartSession — Phase 1: Professor initiates an attendance session
// ════════════════════════════════════════════════════════════════════

// StartSessionRequest mirrors the proto message.
type StartSessionRequest struct {
	ScheduleID              string
	CourseID                string
	ProfLatitude            float64
	ProfLongitude           float64
	ProfAccuracy            float64
	WindowSeconds           int32
	IsAdhoc                 bool
	AdhocReason             string
	ReverifyEnabled         bool
	ReverifyIntervalMinutes int32
}

// StartSessionResponse mirrors the proto message.
type StartSessionResponse struct {
	SessionID     string    `json:"session_id"`
	SessionToken  string    `json:"session_token"`
	ExpiresAt     time.Time `json:"expires_at"`
	QRPayload     string    `json:"qr_payload"`
	TotalEnrolled int32     `json:"total_enrolled"`
}

func (s *Service) StartSession(ctx context.Context, req *StartSessionRequest) (*StartSessionResponse, error) {
	// Extract professor identity from JWT
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, status.Error(codes.Unauthenticated, "not authenticated")
	}
	if claims.Role != "PROFESSOR" {
		return nil, status.Error(codes.PermissionDenied, "only professors can start sessions")
	}

	professorID := claims.UserID

	// Rate limit: max 5 sessions per professor per hour
	rateLimitKey := fmt.Sprintf("ratelimit:startsession:%s", professorID)
	allowed, _, err := s.sessMgr.CheckRateLimit(ctx, rateLimitKey, 5, 1*time.Hour)
	if err != nil {
		slog.Error("rate limit check failed", "error", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
	if !allowed {
		return nil, status.Error(codes.ResourceExhausted,
			"You've opened too many sessions this hour. Please wait before trying again.")
	}

	// Resolve course ID
	courseID := req.CourseID
	var scheduleIDPtr *string

	if !req.IsAdhoc {
		// Validate schedule ownership
		if req.ScheduleID == "" {
			return nil, status.Error(codes.InvalidArgument, "schedule_id is required for scheduled sessions")
		}
		valid, resolvedCourseID, err := s.scheduleRepo.ValidateScheduleOwnership(ctx, req.ScheduleID, professorID)
		if err != nil || !valid {
			return nil, status.Error(codes.PermissionDenied, "this schedule does not belong to you")
		}
		courseID = resolvedCourseID
		scheduleIDPtr = &req.ScheduleID

		// Check for cancel overrides [EDGE-4]
		cancelled, _ := s.scheduleRepo.IsScheduleCancelledToday(ctx, req.ScheduleID)
		if cancelled {
			return nil, status.Error(codes.FailedPrecondition,
				"this lecture has been cancelled for today via a schedule override")
		}

		// Check for duplicate open sessions
		hasOpen, _ := s.sessionRepo.HasOpenSessionForScheduleToday(ctx, req.ScheduleID, professorID)
		if hasOpen {
			return nil, status.Error(codes.AlreadyExists,
				"an attendance session is already open for this schedule today")
		}
	} else {
		// Ad-hoc session [EDGE-4]
		if courseID == "" {
			return nil, status.Error(codes.InvalidArgument, "course_id is required for ad-hoc sessions")
		}
	}

	// Validate window duration [EDGE-2]
	windowSecs := int(req.WindowSeconds)
	if windowSecs == 0 {
		windowSecs = 300 // default 5 minutes
	}
	if windowSecs < 180 || windowSecs > 600 {
		return nil, status.Error(codes.InvalidArgument,
			"attendance window must be between 3 and 10 minutes")
	}

	// Generate IDs and tokens
	sessionID := uuid.NewString()
	now := time.Now()
	expiresAt := now.Add(time.Duration(windowSecs) * time.Second)

	sessionToken, err := auth.GenerateSessionToken(s.cfg.JWTPrivateKey, sessionID, windowSecs)
	if err != nil {
		slog.Error("failed to generate session token", "error", err)
		return nil, status.Error(codes.Internal, "failed to generate session token")
	}

	// Generate QR payload [EDGE-1]
	qrPayload := s.generateQRPayload(sessionID, sessionToken, expiresAt)

	// Count enrolled students
	enrolledCount, _ := s.enrollRepo.CountActiveEnrollments(ctx, courseID)

	// Prepare reverification
	var reverifyIntervalPtr *int
	var nextReverifyAt *time.Time
	reverifyEnabled := req.ReverifyEnabled
	if reverifyEnabled {
		interval := int(req.ReverifyIntervalMinutes)
		if interval == 0 {
			interval = 15
		}
		reverifyIntervalPtr = &interval
		nextTime := expiresAt.Add(time.Duration(interval) * time.Minute)
		nextReverifyAt = &nextTime
	}

	// Create session in DB
	dbSession := &repository.AttendanceSession{
		ID:                      sessionID,
		ScheduleID:              scheduleIDPtr,
		CourseID:                courseID,
		ProfessorID:             professorID,
		ExpiresAt:               expiresAt,
		WindowSeconds:           windowSecs,
		ProfLatitude:            req.ProfLatitude,
		ProfLongitude:           req.ProfLongitude,
		ProfAccuracy:            req.ProfAccuracy,
		RadiusMetres:            40,
		SessionToken:            sessionToken,
		QRPayload:               &qrPayload,
		IsAdhoc:                 req.IsAdhoc,
		ReverifyEnabled:         reverifyEnabled,
		ReverifyIntervalMinutes: reverifyIntervalPtr,
		NextReverifyAt:          nextReverifyAt,
		Status:                  "OPEN",
	}
	if req.IsAdhoc && req.AdhocReason != "" {
		dbSession.AdhocReason = &req.AdhocReason
	}

	if err := s.sessionRepo.CreateSession(ctx, dbSession); err != nil {
		slog.Error("failed to create session in DB", "error", err)
		return nil, status.Error(codes.Internal, "failed to create session")
	}

	// Cache in Redis (hot path)
	redisSession := &session.SessionData{
		SessionID:    sessionID,
		CourseID:     courseID,
		ProfessorID:  professorID,
		ProfLat:      req.ProfLatitude,
		ProfLon:      req.ProfLongitude,
		ProfAccuracy: req.ProfAccuracy,
		RadiusMetres: 40,
		ExpiresAt:    expiresAt,
		Token:        sessionToken,
		QRPayload:    qrPayload,
	}
	ttl := time.Duration(windowSecs+60) * time.Second
	if err := s.sessMgr.StoreSession(ctx, redisSession, ttl); err != nil {
		slog.Error("failed to cache session in Redis", "error", err)
		// Non-fatal: DB has the canonical state
	}

	// Publish SESSION_OPENED event via Redis Pub/Sub
	event := SessionEvent{
		EventType:        "SESSION_OPENED",
		SessionID:        sessionID,
		CourseID:         courseID,
		Timestamp:        now,
		SecondsRemaining: int32(windowSecs),
		StudentsMarked:   0,
		TotalEnrolled:    int32(enrolledCount),
		QRPayload:        qrPayload,
	}
	if err := s.sessMgr.PublishSessionEvent(ctx, courseID, event); err != nil {
		slog.Error("failed to publish session event", "error", err)
	}

	slog.Info("attendance session started",
		"session_id", sessionID,
		"course_id", courseID,
		"professor_id", professorID,
		"window_seconds", windowSecs,
		"is_adhoc", req.IsAdhoc,
		"enrolled_count", enrolledCount,
	)

	return &StartSessionResponse{
		SessionID:     sessionID,
		SessionToken:  sessionToken,
		ExpiresAt:     expiresAt,
		QRPayload:     qrPayload,
		TotalEnrolled: int32(enrolledCount),
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// MarkAttendance — Phase 3: Student marks their attendance
// ════════════════════════════════════════════════════════════════════

type MarkAttendanceRequest struct {
	SessionToken      string
	StudentID         string
	StudentLatitude   float64
	StudentLongitude  float64
	StudentAccuracy   float64
	DeviceFingerprint string
}

type MarkAttendanceResponse struct {
	Success        bool     `json:"success"`
	Status         string   `json:"status"`
	Message        string   `json:"message"`
	DistanceMetres float64  `json:"distance_metres"`
	Flags          []string `json:"flags"`
}

func (s *Service) MarkAttendance(ctx context.Context, req *MarkAttendanceRequest) (*MarkAttendanceResponse, error) {
	// Validate claims
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, status.Error(codes.Unauthenticated, "not authenticated")
	}
	if claims.Role != "STUDENT" {
		return nil, status.Error(codes.PermissionDenied, "only students can mark attendance")
	}
	studentID := claims.UserID

	// Validate session token JWT
	tokenClaims, err := auth.ValidateToken(s.cfg.JWTPublicKey, req.SessionToken)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid or expired session token")
	}
	if tokenClaims.TokenType != auth.SessionToken {
		return nil, status.Error(codes.InvalidArgument, "invalid token type")
	}
	sessionID := tokenClaims.SessionID

	// Get session from Redis (hot path)
	sessData, err := s.sessMgr.GetSession(ctx, sessionID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "session not found or has expired")
	}

	// Check session is still open (time-based)
	if time.Now().After(sessData.ExpiresAt) {
		return nil, status.Error(codes.DeadlineExceeded, "attendance window has closed")
	}

	// Idempotency: check if student already marked
	existingLog, err := s.sessionRepo.GetExistingLogForStudent(ctx, sessionID, studentID)
	if err != nil {
		slog.Error("failed to check existing log", "error", err)
	}
	if existingLog != nil {
		// Return the existing result (idempotent)
		return &MarkAttendanceResponse{
			Success:        existingLog.Status == "PRESENT" || existingLog.Status == "FLAGGED",
			Status:         existingLog.Status,
			Message:        "You have already marked attendance for this session.",
			DistanceMetres: derefFloat(existingLog.DistanceMetres),
			Flags:          existingLog.FlagReasons,
		}, nil
	}

	// Check enrollment
	enrolled, err := s.enrollRepo.IsStudentEnrolled(ctx, studentID, sessData.CourseID)
	if err != nil || !enrolled {
		return nil, status.Error(codes.PermissionDenied, "you are not enrolled in this course")
	}

	// Get student's registered device fingerprint
	student, err := s.userRepo.GetByID(ctx, studentID)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to retrieve student record")
	}

	// Extract IP address
	ipAddress := extractIPAddress(ctx)

	// ── Run the 8-layer validation pipeline ─────────────────────
	validationReq := &validation.Request{
		SessionID:             sessionID,
		StudentID:             studentID,
		StudentLat:            req.StudentLatitude,
		StudentLon:            req.StudentLongitude,
		StudentAccuracy:       req.StudentAccuracy,
		DeviceFingerprint:     req.DeviceFingerprint,
		IPAddress:             ipAddress,
		ProfLat:               sessData.ProfLat,
		ProfLon:               sessData.ProfLon,
		RadiusMetres:          float64(sessData.RadiusMetres),
		RegisteredFingerprint: derefString(student.DeviceFingerprint),
		CourseID:              sessData.CourseID,
	}

	result := s.pipeline.Validate(ctx, validationReq)

	// ── Write the result ────────────────────────────────────────
	logID := uuid.NewString()
	lat := req.StudentLatitude
	lon := req.StudentLongitude
	acc := req.StudentAccuracy
	dist := result.DistanceMetres

	logEntry := &repository.AttendanceLog{
		ID:                logID,
		SessionID:         sessionID,
		StudentID:         studentID,
		StudentLatitude:   &lat,
		StudentLongitude:  &lon,
		StudentAccuracy:   &acc,
		DistanceMetres:    &dist,
		ValidationMethod:  "GPS",
		Status:            result.Status,
		FlagReasons:       result.Flags,
		IPAddress:         stringPtr(ipAddress),
		DeviceFingerprint: &req.DeviceFingerprint,
	}

	if !result.Allowed {
		logEntry.RejectionReason = &result.RejectReason
	}

	if err := s.sessionRepo.InsertAttendanceLog(ctx, logEntry); err != nil {
		slog.Error("failed to insert attendance log", "error", err)
		return nil, status.Error(codes.Internal, "failed to record attendance")
	}

	if result.Allowed {
		// Mark token as used (Layer 6)
		_ = s.sessMgr.MarkTokenUsed(ctx, sessionID, studentID,
			time.Duration(sessData.ExpiresAt.Sub(time.Now()).Seconds()+60)*time.Second)

		// Add to marks set in Redis
		_ = s.sessMgr.AddMark(ctx, sessionID, studentID)

		// Publish STUDENT_MARKED event
		marksCount, _ := s.sessMgr.CountMarks(ctx, sessionID)
		enrolledCount, _ := s.enrollRepo.CountActiveEnrollments(ctx, sessData.CourseID)

		event := SessionEvent{
			EventType:        "STUDENT_MARKED",
			SessionID:        sessionID,
			CourseID:         sessData.CourseID,
			Timestamp:        time.Now(),
			SecondsRemaining: int32(time.Until(sessData.ExpiresAt).Seconds()),
			StudentsMarked:   int32(marksCount),
			TotalEnrolled:    int32(enrolledCount),
			StudentName:      student.FullName,
		}
		_ = s.sessMgr.PublishSessionEvent(ctx, sessData.CourseID, event)
	}

	slog.Info("mark attendance result",
		"session_id", sessionID,
		"student_id", studentID,
		"status", result.Status,
		"distance_m", fmt.Sprintf("%.1f", result.DistanceMetres),
		"flags", result.Flags,
		"reject_reason", result.RejectReason,
	)

	return &MarkAttendanceResponse{
		Success:        result.Allowed,
		Status:         result.Status,
		Message:        result.Message,
		DistanceMetres: result.DistanceMetres,
		Flags:          result.Flags,
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// ManualMark — [EDGE-3] Professor manually adds a student
// ════════════════════════════════════════════════════════════════════

type ManualMarkRequest struct {
	SessionID string
	StudentID string
	Reason    string
	MarkedBy  string
}

type ManualMarkResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

func (s *Service) ManualMark(ctx context.Context, req *ManualMarkRequest) (*ManualMarkResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, status.Error(codes.Unauthenticated, "not authenticated")
	}
	if claims.Role != "PROFESSOR" {
		return nil, status.Error(codes.PermissionDenied, "only professors can manually mark attendance")
	}

	// Verify session exists and professor owns it
	sess, err := s.sessionRepo.GetSessionByID(ctx, req.SessionID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "session not found")
	}
	if sess.ProfessorID != claims.UserID {
		return nil, status.Error(codes.PermissionDenied, "you do not own this session")
	}

	// Check if student is enrolled
	enrolled, _ := s.enrollRepo.IsStudentEnrolled(ctx, req.StudentID, sess.CourseID)
	if !enrolled {
		return nil, status.Error(codes.FailedPrecondition, "student is not enrolled in this course")
	}

	// Idempotency check
	existing, _ := s.sessionRepo.GetExistingLogForStudent(ctx, req.SessionID, req.StudentID)
	if existing != nil {
		if existing.Status == "PRESENT" || existing.Status == "MANUALLY_MARKED" {
			return &ManualMarkResponse{Success: true, Message: "Student is already marked present."}, nil
		}
	}

	// Insert manual mark — no GPS validation
	logEntry := &repository.AttendanceLog{
		ID:               uuid.NewString(),
		SessionID:        req.SessionID,
		StudentID:        req.StudentID,
		ValidationMethod: "MANUAL",
		Status:           "MANUALLY_MARKED",
		ManuallyAddedBy:  &claims.UserID,
		ManualAddReason:  &req.Reason,
	}

	if err := s.sessionRepo.InsertAttendanceLog(ctx, logEntry); err != nil {
		slog.Error("failed to insert manual mark", "error", err)
		return nil, status.Error(codes.Internal, "failed to record attendance")
	}

	// Add to Redis marks
	_ = s.sessMgr.AddMark(ctx, req.SessionID, req.StudentID)

	slog.Info("manual attendance mark",
		"session_id", req.SessionID,
		"student_id", req.StudentID,
		"marked_by", claims.UserID,
		"reason", req.Reason,
	)

	return &ManualMarkResponse{
		Success: true,
		Message: "Student manually marked present.",
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// CloseSession — Phase 4: Professor manually closes or session expires
// ════════════════════════════════════════════════════════════════════

type CloseSessionRequest struct {
	SessionID string
}

type CloseSessionResponse struct {
	Success      bool  `json:"success"`
	TotalPresent int32 `json:"total_present"`
	TotalAbsent  int32 `json:"total_absent"`
	TotalFlagged int32 `json:"total_flagged"`
	TotalManual  int32 `json:"total_manual"`
}

func (s *Service) CloseSession(ctx context.Context, req *CloseSessionRequest) (*CloseSessionResponse, error) {
	claims := middleware.GetClaims(ctx)
	if claims == nil {
		return nil, status.Error(codes.Unauthenticated, "not authenticated")
	}

	sess, err := s.sessionRepo.GetSessionByID(ctx, req.SessionID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "session not found")
	}

	// Only the owning professor or an admin can close
	if claims.Role == "PROFESSOR" && sess.ProfessorID != claims.UserID {
		return nil, status.Error(codes.PermissionDenied, "you do not own this session")
	}
	if claims.Role != "PROFESSOR" && claims.Role != "ADMIN" {
		return nil, status.Error(codes.PermissionDenied, "insufficient permissions")
	}

	if sess.Status != "OPEN" {
		return nil, status.Error(codes.FailedPrecondition, "session is already closed")
	}

	return s.finalizeSession(ctx, sess)
}

// finalizeSession handles the session close/expire logic.
// Called both by manual CloseSession and by the expiry goroutine.
func (s *Service) finalizeSession(ctx context.Context, sess *repository.AttendanceSession) (*CloseSessionResponse, error) {
	// 1. Close the session in DB
	if err := s.sessionRepo.CloseSession(ctx, sess.ID); err != nil {
		slog.Error("failed to close session", "session_id", sess.ID, "error", err)
		return nil, status.Error(codes.Internal, "failed to close session")
	}

	// 2. Insert ABSENT records for all enrolled students who didn't mark
	absentCount, err := s.sessionRepo.BatchInsertAbsentRecords(ctx, sess.ID, sess.CourseID, nil)
	if err != nil {
		slog.Error("failed to batch insert absent records", "error", err)
	}

	// 3. Get summary
	summary, err := s.sessionRepo.GetSessionSummary(ctx, sess.ID)
	if err != nil {
		slog.Error("failed to get session summary", "error", err)
		summary = &repository.SessionSummary{}
	}

	// 4. Publish SESSION_CLOSED event
	event := SessionEvent{
		EventType:      "SESSION_CLOSED",
		SessionID:      sess.ID,
		CourseID:       sess.CourseID,
		Timestamp:      time.Now(),
		StudentsMarked: int32(summary.TotalPresent + summary.TotalFlagged + summary.TotalManual),
	}
	_ = s.sessMgr.PublishSessionEvent(ctx, sess.CourseID, event)

	// 5. Clean up Redis keys
	_ = s.sessMgr.DeleteSession(ctx, sess.ID)

	slog.Info("session finalized",
		"session_id", sess.ID,
		"course_id", sess.CourseID,
		"present", summary.TotalPresent,
		"absent", absentCount,
		"flagged", summary.TotalFlagged,
		"manual", summary.TotalManual,
	)

	return &CloseSessionResponse{
		Success:      true,
		TotalPresent: int32(summary.TotalPresent),
		TotalAbsent:  int32(absentCount),
		TotalFlagged: int32(summary.TotalFlagged),
		TotalManual:  int32(summary.TotalManual),
	}, nil
}

// ════════════════════════════════════════════════════════════════════
// SessionEvent — Pub/Sub event structure
// ════════════════════════════════════════════════════════════════════

type SessionEvent struct {
	EventType        string    `json:"event_type"`
	SessionID        string    `json:"session_id"`
	CourseID         string    `json:"course_id"`
	Timestamp        time.Time `json:"timestamp"`
	SecondsRemaining int32     `json:"seconds_remaining"`
	StudentsMarked   int32     `json:"students_marked"`
	TotalEnrolled    int32     `json:"total_enrolled"`
	QRPayload        string    `json:"qr_payload,omitempty"`
	PulseNumber      int32     `json:"pulse_number,omitempty"`
	StudentName      string    `json:"student_name,omitempty"`
}

// ════════════════════════════════════════════════════════════════════
// QR Payload Generation [EDGE-1]
// ════════════════════════════════════════════════════════════════════

func (s *Service) generateQRPayload(sessionID, sessionToken string, expiresAt time.Time) string {
	payload := map[string]interface{}{
		"sid":   sessionID,
		"token": sessionToken,
		"exp":   expiresAt.Unix(),
	}
	data, _ := json.Marshal(payload)

	// Simple base64 encoding for now. In production, use AES-GCM encryption
	// with a server-side key so students can't forge QR codes.
	return base64.URLEncoding.EncodeToString(data)
}

// EncryptQRPayload encrypts the QR payload with AES-GCM (production use).
func EncryptQRPayload(plaintext []byte, key []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, aesGCM.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := aesGCM.Seal(nonce, nonce, plaintext, nil)
	return base64.URLEncoding.EncodeToString(ciphertext), nil
}

// ════════════════════════════════════════════════════════════════════
// Helpers
// ════════════════════════════════════════════════════════════════════

func extractIPAddress(ctx context.Context) string {
	// Try gRPC peer first
	if p, ok := peer.FromContext(ctx); ok {
		if addr, ok := p.Addr.(*net.TCPAddr); ok {
			return addr.IP.String()
		}
	}

	// Try X-Forwarded-For (rightmost = real IP, not leftmost)
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		xff := md.Get("x-forwarded-for")
		if len(xff) > 0 {
			parts := strings.Split(xff[0], ",")
			// Use rightmost IP (prevents header spoofing)
			ip := strings.TrimSpace(parts[len(parts)-1])
			return ip
		}
		// Try X-Real-IP
		xri := md.Get("x-real-ip")
		if len(xri) > 0 {
			return strings.TrimSpace(xri[0])
		}
	}

	return ""
}

func derefFloat(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Ensure timestamppb is used (import reference)
var _ = timestamppb.Now
