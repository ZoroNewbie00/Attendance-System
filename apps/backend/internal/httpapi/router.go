// Package httpapi provides the REST HTTP handler layer that bridges
// frontend API calls to the internal gRPC services.
// This runs alongside the gRPC server on the HTTP health port (8081)
// and handles /api/* routes for the SvelteKit frontends.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/attendsync/backend/internal/analytics"
	"github.com/attendsync/backend/internal/auth"
	"github.com/attendsync/backend/internal/leave"
	"github.com/attendsync/backend/internal/middleware"
	"github.com/attendsync/backend/internal/service/attendance"
	"github.com/attendsync/backend/internal/service/authsvc"
	"github.com/attendsync/backend/internal/storage"
)

// Router sets up all HTTP API routes.
type Router struct {
	authSvc       *authsvc.Service
	attendanceSvc *attendance.Service
	analyticsSvc  *analytics.Service
	leaveSvc      *leave.Service
	jwtManager    *auth.JWTManager
	streamHub     *attendance.StreamHub
	storageSvc    *storage.Client
}

// NewRouter creates a new HTTP API router.
func NewRouter(
	authSvc *authsvc.Service,
	attendanceSvc *attendance.Service,
	analyticsSvc *analytics.Service,
	leaveSvc *leave.Service,
	jwtManager *auth.JWTManager,
	streamHub *attendance.StreamHub,
	storageSvc *storage.Client,
) *Router {
	return &Router{
		authSvc:       authSvc,
		attendanceSvc: attendanceSvc,
		analyticsSvc:  analyticsSvc,
		leaveSvc:      leaveSvc,
		jwtManager:    jwtManager,
		streamHub:     streamHub,
		storageSvc:    storageSvc,
	}
}

// Mount registers all routes on the given ServeMux.
func (rt *Router) Mount(mux *http.ServeMux) {
	// Auth
	mux.HandleFunc("POST /api/auth/login", rt.handleLogin)
	mux.HandleFunc("POST /api/auth/refresh", rt.handleRefresh)
	mux.HandleFunc("POST /api/auth/logout", rt.handleLogout)
	mux.HandleFunc("GET /api/auth/profile", rt.withAuth(rt.handleGetProfile))

	// Attendance
	mux.HandleFunc("POST /api/attendance/mark", rt.withAuth(rt.handleMarkAttendance))
	mux.HandleFunc("POST /api/attendance/mark-qr", rt.withAuth(rt.handleMarkViaQR))
	mux.HandleFunc("POST /api/attendance/mark-offline", rt.withAuth(rt.handleMarkOffline))
	mux.HandleFunc("GET /api/attendance/history", rt.withAuth(rt.handleGetHistory))
	mux.HandleFunc("GET /api/attendance/stats", rt.withAuth(rt.handleGetStats))

	// Faculty
	mux.HandleFunc("POST /api/attendance/session/start", rt.withAuth(rt.handleStartSession))
	mux.HandleFunc("POST /api/attendance/session/{sessionId}/close", rt.withAuth(rt.handleCloseSession))
	mux.HandleFunc("POST /api/attendance/manual-mark", rt.withAuth(rt.handleManualMark))
	mux.HandleFunc("GET /api/attendance/session/{sessionId}/stream", rt.withAuth(rt.handleSSEStream))

	// Analytics
	mux.HandleFunc("GET /api/analytics/course/{courseId}", rt.withAuth(rt.handleCourseAnalytics))
	mux.HandleFunc("GET /api/analytics/student", rt.withAuth(rt.handleStudentAnalytics))

	// Leave
	mux.HandleFunc("POST /api/leave/submit", rt.withAuth(rt.handleSubmitLeave))
	mux.HandleFunc("POST /api/leave/{requestId}/approve", rt.withAuth(rt.handleApproveLeave))
	mux.HandleFunc("POST /api/leave/{requestId}/reject", rt.withAuth(rt.handleRejectLeave))
	mux.HandleFunc("GET /api/leave/pending", rt.withAuth(rt.handleGetPendingLeaves))
	mux.HandleFunc("GET /api/leave/my-requests", rt.withAuth(rt.handleGetMyLeaves))
	mux.HandleFunc("POST /api/leave/upload-document", rt.withAuth(rt.handleUploadLeaveDocument))
	mux.HandleFunc("GET /api/leave/document/{key...}", rt.withAuth(rt.handleGetLeaveDocumentURL))

	// Push
	mux.HandleFunc("POST /api/push/register", rt.withAuth(rt.handleRegisterPush))
}

// ════════════════════════════════════════════════════════════════════
// Middleware
// ════════════════════════════════════════════════════════════════════

type contextKey string

const userIDKey contextKey = "user_id"
const userRoleKey contextKey = "user_role"

// withAuth wraps a handler with JWT authentication.
func (rt *Router) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := extractBearerToken(r)
		if token == "" {
			// Also check query param (for SSE which can't set headers)
			token = r.URL.Query().Get("token")
		}
		if token == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Missing authorization token"})
			return
		}

		claims, err := rt.jwtManager.VerifyAccessToken(token)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid or expired token"})
			return
		}

		// Inject user info into context
		ctx := context.WithValue(r.Context(), userIDKey, claims.UserID)
		ctx = context.WithValue(ctx, userRoleKey, claims.Role)
		// The service layer reads identity via middleware.GetClaims, so the
		// claims must also be stored under the key that helper looks up.
		ctx = context.WithValue(ctx, middleware.UserClaimsKey, claims)
		next(w, r.WithContext(ctx))
	}
}

func extractBearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return h[7:]
	}
	return ""
}

func getUserID(r *http.Request) string {
	if v, ok := r.Context().Value(userIDKey).(string); ok {
		return v
	}
	return ""
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(i *int) int {
	if i == nil {
		return 0
	}
	return *i
}

func getUserRole(r *http.Request) string {
	if v, ok := r.Context().Value(userRoleKey).(string); ok {
		return v
	}
	return ""
}

// ════════════════════════════════════════════════════════════════════
// Auth Handlers
// ════════════════════════════════════════════════════════════════════

type loginRequest struct {
	CollegeID        string `json:"college_id"`
	Password         string `json:"password"`
	DeviceFingerprint string `json:"device_fingerprint"`
}

func (rt *Router) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	if req.CollegeID == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "college_id and password are required"})
		return
	}

	result, err := rt.authSvc.Login(r.Context(), &authsvc.LoginRequest{
		CollegeID:         req.CollegeID,
		Password:          req.Password,
		DeviceFingerprint: req.DeviceFingerprint,
	})
	if err != nil {
		slog.Warn("login failed", "college_id", req.CollegeID, "error", err)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid credentials"})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (rt *Router) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	result, err := rt.authSvc.RefreshToken(r.Context(), &authsvc.RefreshTokenRequest{
		RefreshToken: req.RefreshToken,
	})
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (rt *Router) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	rt.authSvc.Logout(r.Context(), req.RefreshToken)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Logged out"})
}

func (rt *Router) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := rt.authSvc.GetProfile(r.Context())
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "User not found"})
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

// ════════════════════════════════════════════════════════════════════
// Attendance Handlers
// ════════════════════════════════════════════════════════════════════

type markRequest struct {
	SessionToken      string  `json:"session_token"`
	Latitude          float64 `json:"latitude"`
	Longitude         float64 `json:"longitude"`
	Accuracy          float64 `json:"accuracy"`
	DeviceFingerprint string  `json:"device_fingerprint"`
}

func (rt *Router) handleMarkAttendance(w http.ResponseWriter, r *http.Request) {
	var req markRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	result, err := rt.attendanceSvc.MarkAttendance(r.Context(), &attendance.MarkAttendanceRequest{
		SessionToken:      req.SessionToken,
		StudentID:         getUserID(r),
		StudentLatitude:   req.Latitude,
		StudentLongitude:  req.Longitude,
		StudentAccuracy:   req.Accuracy,
		DeviceFingerprint: req.DeviceFingerprint,
	})
	if err != nil {
		slog.Warn("mark attendance failed", "student_id", getUserID(r), "error", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type qrMarkRequest struct {
	QRData            string  `json:"qr_data"`
	Latitude          float64 `json:"latitude"`
	Longitude         float64 `json:"longitude"`
	Accuracy          float64 `json:"accuracy"`
	DeviceFingerprint string  `json:"device_fingerprint"`
}

func (rt *Router) handleMarkViaQR(w http.ResponseWriter, r *http.Request) {
	var req qrMarkRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	result, err := rt.attendanceSvc.MarkViaQR(r.Context(), &attendance.MarkViaQRRequest{
		QRData:            req.QRData,
		StudentLatitude:   req.Latitude,
		StudentLongitude:  req.Longitude,
		StudentAccuracy:   req.Accuracy,
		DeviceFingerprint: req.DeviceFingerprint,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type offlineMarkRequest struct {
	SessionToken      string  `json:"session_token"`
	Latitude          float64 `json:"latitude"`
	Longitude         float64 `json:"longitude"`
	Accuracy          float64 `json:"accuracy"`
	DeviceFingerprint string  `json:"device_fingerprint"`
	QueuedAt          string  `json:"queued_at"`
}

func (rt *Router) handleMarkOffline(w http.ResponseWriter, r *http.Request) {
	var req offlineMarkRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	queuedAt, _ := time.Parse(time.RFC3339, req.QueuedAt)
	result, err := rt.attendanceSvc.MarkAttendanceOffline(r.Context(), &attendance.OfflineMarkRequest{
		SessionToken:      req.SessionToken,
		StudentLatitude:   req.Latitude,
		StudentLongitude:  req.Longitude,
		StudentAccuracy:   req.Accuracy,
		DeviceFingerprint: req.DeviceFingerprint,
		QueuedAt:          queuedAt,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (rt *Router) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	result, err := rt.attendanceSvc.GetAttendanceHistory(r.Context(), &attendance.HistoryRequest{
		CourseID:  r.URL.Query().Get("course_id"),
		PageToken: r.URL.Query().Get("page_token"),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch history"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (rt *Router) handleGetStats(w http.ResponseWriter, r *http.Request) {
	summaries, overallPct, err := rt.analyticsSvc.GetStudentSummary(r.Context(), getUserID(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch stats"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summaries":   summaries,
		"overall_pct": overallPct,
	})
}

// ════════════════════════════════════════════════════════════════════
// Faculty Handlers
// ════════════════════════════════════════════════════════════════════

type startSessionRequest struct {
	ScheduleID              *string `json:"schedule_id"`
	CourseID                string  `json:"course_id"`
	ProfLatitude            float64 `json:"prof_latitude"`
	ProfLongitude           float64 `json:"prof_longitude"`
	ProfAccuracy            float64 `json:"prof_accuracy"`
	WindowSeconds           int     `json:"window_seconds"`
	IsAdhoc                 bool    `json:"is_adhoc"`
	AdhocReason             *string `json:"adhoc_reason"`
	ReverifyEnabled         bool    `json:"reverify_enabled"`
	ReverifyIntervalMinutes *int    `json:"reverify_interval_minutes"`
}

func (rt *Router) handleStartSession(w http.ResponseWriter, r *http.Request) {
	role := getUserRole(r)
	if role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only professors can start sessions"})
		return
	}

	var req startSessionRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	result, err := rt.attendanceSvc.StartSession(r.Context(), &attendance.StartSessionRequest{
		ScheduleID:              derefString(req.ScheduleID),
		CourseID:                req.CourseID,
		ProfLatitude:            req.ProfLatitude,
		ProfLongitude:           req.ProfLongitude,
		ProfAccuracy:            req.ProfAccuracy,
		WindowSeconds:           int32(req.WindowSeconds),
		IsAdhoc:                 req.IsAdhoc,
		AdhocReason:             derefString(req.AdhocReason),
		ReverifyEnabled:         req.ReverifyEnabled,
		ReverifyIntervalMinutes: int32(derefInt(req.ReverifyIntervalMinutes)),
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (rt *Router) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	role := getUserRole(r)
	if role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only professors can close sessions"})
		return
	}

	result, err := rt.attendanceSvc.CloseSession(r.Context(), &attendance.CloseSessionRequest{
		SessionID: r.PathValue("sessionId"),
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type manualMarkRequest struct {
	SessionID string `json:"session_id"`
	StudentID string `json:"student_id"`
	Reason    string `json:"reason"`
}

func (rt *Router) handleManualMark(w http.ResponseWriter, r *http.Request) {
	role := getUserRole(r)
	if role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only professors can manually mark"})
		return
	}

	var req manualMarkRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	_, err := rt.attendanceSvc.ManualMark(r.Context(), &attendance.ManualMarkRequest{
		SessionID: req.SessionID,
		StudentID: req.StudentID,
		Reason:    req.Reason,
		MarkedBy:  getUserID(r),
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"success": "true", "message": "Student marked manually"})
}

// ════════════════════════════════════════════════════════════════════
// SSE Stream Handler (real-time attendance feed)
// ════════════════════════════════════════════════════════════════════

func (rt *Router) handleSSEStream(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionId")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Streaming not supported"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Register as a stream client
	client := &attendance.StreamClient{
		CourseID:  sessionID, // We'll resolve course from session in production
		StudentID: getUserID(r),
		Events:    make(chan *attendance.SessionEvent, 20),
		Done:      make(chan struct{}),
	}

	hub := rt.streamHub
	hub.Register(client)
	defer hub.Unregister(client)

	slog.Info("SSE client connected", "session_id", sessionID, "user_id", getUserID(r))

	for {
		select {
		case <-r.Context().Done():
			return
		case <-client.Done:
			return
		case event := <-client.Events:
			data, _ := json.Marshal(event)
			sseMsg := "event: " + event.EventType + "\ndata: " + string(data) + "\n\n"
			if _, err := w.Write([]byte(sseMsg)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// ════════════════════════════════════════════════════════════════════
// Analytics Handlers
// ════════════════════════════════════════════════════════════════════

func (rt *Router) handleCourseAnalytics(w http.ResponseWriter, r *http.Request) {
	courseID := r.PathValue("courseId")
	result, err := rt.analyticsSvc.GetCourseAnalytics(r.Context(), courseID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch analytics"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (rt *Router) handleStudentAnalytics(w http.ResponseWriter, r *http.Request) {
	summaries, overallPct, err := rt.analyticsSvc.GetStudentSummary(r.Context(), getUserID(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch analytics"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summaries":   summaries,
		"overall_pct": overallPct,
	})
}

// ════════════════════════════════════════════════════════════════════
// Leave Handlers
// ════════════════════════════════════════════════════════════════════

type submitLeaveRequest struct {
	CourseID    string  `json:"course_id"`
	SessionID  *string `json:"session_id"`
	Type       string  `json:"request_type"`
	StartDate  string  `json:"start_date"`
	EndDate    string  `json:"end_date"`
	Reason     string  `json:"reason"`
	DocumentURL *string `json:"document_url"`
}

func (rt *Router) handleSubmitLeave(w http.ResponseWriter, r *http.Request) {
	var req submitLeaveRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	startDate, _ := time.Parse("2006-01-02", req.StartDate)
	endDate, _ := time.Parse("2006-01-02", req.EndDate)

	leaveReq := &leave.Request{
		StudentID:   getUserID(r),
		CourseID:    req.CourseID,
		SessionID:   req.SessionID,
		RequestType: req.Type,
		StartDate:   startDate,
		EndDate:     endDate,
		Reason:      req.Reason,
		DocumentURL: req.DocumentURL,
	}

	if err := rt.leaveSvc.SubmitRequest(r.Context(), leaveReq); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{"message": "Leave request submitted", "id": leaveReq.ID})
}

type reviewLeaveRequest struct {
	Note string `json:"note"`
}

func (rt *Router) handleApproveLeave(w http.ResponseWriter, r *http.Request) {
	role := getUserRole(r)
	if role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only professors can approve leaves"})
		return
	}

	var req reviewLeaveRequest
	readJSON(r, &req)

	requestID := r.PathValue("requestId")
	if err := rt.leaveSvc.ApproveRequest(r.Context(), requestID, getUserID(r), req.Note); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "Leave request approved"})
}

func (rt *Router) handleRejectLeave(w http.ResponseWriter, r *http.Request) {
	role := getUserRole(r)
	if role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only professors can reject leaves"})
		return
	}

	var req reviewLeaveRequest
	readJSON(r, &req)

	requestID := r.PathValue("requestId")
	if err := rt.leaveSvc.RejectRequest(r.Context(), requestID, getUserID(r), req.Note); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "Leave request rejected"})
}

func (rt *Router) handleGetPendingLeaves(w http.ResponseWriter, r *http.Request) {
	requests, err := rt.leaveSvc.GetPendingForProfessor(r.Context(), getUserID(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch leave requests"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": requests})
}

func (rt *Router) handleGetMyLeaves(w http.ResponseWriter, r *http.Request) {
	requests, err := rt.leaveSvc.GetStudentRequests(r.Context(), getUserID(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch leave requests"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": requests})
}

const maxLeaveDocumentSize = 10 << 20 // 10MB

var allowedLeaveDocumentTypes = map[string]bool{
	"application/pdf": true,
	"image/jpeg":      true,
	"image/png":       true,
}

// handleUploadLeaveDocument accepts a multipart file upload and stores it in
// object storage, returning the key to pass as document_url when submitting
// the leave request.
func (rt *Router) handleUploadLeaveDocument(w http.ResponseWriter, r *http.Request) {
	if rt.storageSvc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Document storage is not configured"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLeaveDocumentSize)
	if err := r.ParseMultipartForm(maxLeaveDocumentSize); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "File too large or invalid upload (max 10MB)"})
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Missing file field"})
		return
	}
	defer file.Close()

	contentType := header.Header.Get("Content-Type")
	if !allowedLeaveDocumentTypes[contentType] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Only PDF, JPEG, or PNG files are allowed"})
		return
	}

	objectKey, err := rt.storageSvc.UploadDocument(r.Context(), getUserID(r), header.Filename, file, header.Size, contentType)
	if err != nil {
		slog.Error("leave document upload failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to upload document"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"document_url": objectKey})
}

// handleGetLeaveDocumentURL returns a short-lived presigned link to view a
// leave request's supporting document — only to the student who owns the
// request or a professor/admin reviewing it.
func (rt *Router) handleGetLeaveDocumentURL(w http.ResponseWriter, r *http.Request) {
	if rt.storageSvc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Document storage is not configured"})
		return
	}

	key := r.PathValue("key")
	leaveReq, err := rt.leaveSvc.GetByDocumentKey(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Document not found"})
		return
	}

	role := getUserRole(r)
	if leaveReq.StudentID != getUserID(r) && role != "PROFESSOR" && role != "ADMIN" {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "Not authorized to view this document"})
		return
	}

	url, err := rt.storageSvc.PresignedGetURL(r.Context(), key, 10*time.Minute)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to generate document link"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// ════════════════════════════════════════════════════════════════════
// Push Handlers
// ════════════════════════════════════════════════════════════════════

type registerPushRequest struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

func (rt *Router) handleRegisterPush(w http.ResponseWriter, r *http.Request) {
	var req registerPushRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
		return
	}

	rt.authSvc.RegisterPushSubscription(r.Context(), &authsvc.PushSubscription{
		Endpoint: req.Endpoint,
		P256dh:   req.P256dh,
		Auth:     req.Auth,
	})
	writeJSON(w, http.StatusOK, map[string]string{"message": "Push subscription registered"})
}

// ════════════════════════════════════════════════════════════════════
// Helpers
// ════════════════════════════════════════════════════════════════════

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
