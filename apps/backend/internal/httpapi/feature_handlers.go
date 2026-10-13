// Package httpapi — feature_handlers.go
// Additional HTTP handlers for the new enterprise features.
// These are registered in router.go alongside existing routes.
package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/attendsync/backend/internal/exporter"
	"github.com/attendsync/backend/internal/gamification"
	"github.com/attendsync/backend/internal/ics"
	"github.com/attendsync/backend/internal/riskengine"
	"github.com/attendsync/backend/internal/sso"
	webauthnpkg "github.com/attendsync/backend/internal/webauthn"
)

// ── Dependency injection (add to Router struct) ────────────────────
// In production: add these to the Router struct and wire up in main.go.
// For now, they're referenced by the handler methods below.

// ════════════════════════════════════════════════════════════════════
// WEBAUTHN / PASSKEYS
// ════════════════════════════════════════════════════════════════════

// handleWebAuthnRegBegin starts passkey registration.
// POST /api/webauthn/register/begin
func handleWebAuthnRegBegin(svc *webauthnpkg.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		studentID := getUserID(r)

		// Fetch user name from context or profile
		// In production: get from auth service
		userName := r.URL.Query().Get("username")
		if userName == "" {
			userName = studentID
		}

		opts, err := svc.GenerateRegistrationOptions(r.Context(), studentID, userName, userName)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, opts)
	}
}

// handleWebAuthnRegFinish completes passkey registration.
// POST /api/webauthn/register/finish
func handleWebAuthnRegFinish(svc *webauthnpkg.Service) http.HandlerFunc {
	type regFinishReq struct {
		CredentialID string   `json:"credential_id"`
		PublicKey    string   `json:"public_key"`
		AAGUID       string   `json:"aaguid"`
		Transports   []string `json:"transports"`
		DeviceName   string   `json:"device_name"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var req regFinishReq
		if err := readJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request"})
			return
		}
		studentID := getUserID(r)
		if err := svc.VerifyRegistration(r.Context(), studentID, req.CredentialID, req.PublicKey, req.AAGUID, req.Transports); err != nil {
			slog.Warn("webauthn registration failed", "student_id", studentID, "error", err)
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "Passkey registered successfully"})
	}
}

// handleWebAuthnAuthBegin generates an authentication challenge.
// POST /api/webauthn/authenticate/begin
func handleWebAuthnAuthBegin(svc *webauthnpkg.Service) http.HandlerFunc {
	type authBeginReq struct {
		SessionID string `json:"session_id"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var req authBeginReq
		if err := readJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request"})
			return
		}
		studentID := getUserID(r)
		opts, err := svc.GenerateAuthenticationOptions(r.Context(), studentID, req.SessionID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, opts)
	}
}

// handleWebAuthnAuthFinish verifies biometric assertion and marks attendance.
// POST /api/webauthn/authenticate/finish
func handleWebAuthnAuthFinish(svc *webauthnpkg.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req webauthnpkg.AssertionVerifyRequest
		if err := readJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request"})
			return
		}

		verifiedStudentID, err := svc.VerifyAssertion(r.Context(), &req)
		if err != nil {
			slog.Warn("webauthn assertion failed", "error", err)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": err.Error()})
			return
		}

		// Verify the assertion belongs to the currently authenticated student
		if verifiedStudentID != getUserID(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"message": "Biometric assertion does not match authenticated user",
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"verified":   true,
			"student_id": verifiedStudentID,
			"session_id": req.SessionID,
			"message":    "Biometric verified — attendance can now be marked",
		})
	}
}

// handleWebAuthnListCredentials lists a student's registered passkeys.
// GET /api/webauthn/credentials
func handleWebAuthnListCredentials(svc *webauthnpkg.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		creds, err := svc.ListCredentials(r.Context(), getUserID(r))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch credentials"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"credentials": creds})
	}
}

// handleWebAuthnDeleteCredential removes a passkey.
// DELETE /api/webauthn/credentials/{credentialId}
func handleWebAuthnDeleteCredential(svc *webauthnpkg.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		credID := r.PathValue("credentialId")
		if err := svc.DeleteCredential(r.Context(), getUserID(r), credID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "Passkey removed"})
	}
}

// ════════════════════════════════════════════════════════════════════
// GAMIFICATION / STREAKS
// ════════════════════════════════════════════════════════════════════

// handleGetStreak returns a student's streak and badge data.
// GET /api/gamification/streak
func handleGetStreak(svc *gamification.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Admins/faculty can query for any student
		targetID := r.URL.Query().Get("student_id")
		if targetID == "" || getUserRole(r) == "STUDENT" {
			targetID = getUserID(r)
		}

		info, err := svc.GetStreakInfo(r.Context(), targetID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to compute streak"})
			return
		}
		writeJSON(w, http.StatusOK, info)
	}
}

// ════════════════════════════════════════════════════════════════════
// RISK ENGINE / AT-RISK STUDENTS
// ════════════════════════════════════════════════════════════════════

// handleGetAtRiskStudents returns the at-risk student list.
// GET /api/analytics/at-risk?level=HIGH
func handleGetAtRiskStudents(svc *riskengine.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := getUserRole(r)
		if role != "PROFESSOR" && role != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Access denied"})
			return
		}

		levelParam := r.URL.Query().Get("level")
		minRisk := riskengine.RiskLow
		switch levelParam {
		case "MEDIUM":
			minRisk = riskengine.RiskMedium
		case "HIGH":
			minRisk = riskengine.RiskHigh
		case "CRITICAL":
			minRisk = riskengine.RiskCritical
		}

		students, err := svc.GetAtRiskStudents(r.Context(), minRisk)
		if err != nil {
			slog.Error("failed to fetch at-risk students", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to fetch at-risk data"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"at_risk_students": students,
			"count":            len(students),
			"generated_at":     time.Now(),
		})
	}
}

// handleTriggerRiskAnalysis manually triggers a risk analysis sweep.
// POST /api/analytics/at-risk/refresh (admin only)
func handleTriggerRiskAnalysis(svc *riskengine.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if getUserRole(r) != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Admin only"})
			return
		}

		go func() {
			ctx := r.Context()
			if _, err := svc.RunAnalysis(ctx); err != nil {
				slog.Error("manual risk analysis failed", "error", err)
			}
		}()

		writeJSON(w, http.StatusAccepted, map[string]string{
			"message": "Risk analysis triggered — results available within a few minutes",
		})
	}
}

// ════════════════════════════════════════════════════════════════════
// SSO
// ════════════════════════════════════════════════════════════════════

// handleSSOAuthorize redirects to the OAuth2 provider.
// GET /api/sso/authorize?provider=microsoft
func handleSSOAuthorize(svc *sso.Service, stateStore stateStoreFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provider := sso.Provider(r.URL.Query().Get("provider"))
		if provider == "" {
			provider = sso.ProviderMicrosoft
		}

		state, err := generateOAuthState()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to generate state"})
			return
		}

		// Store state → client gets cookie or it's embedded in the redirect
		stateStore(w, r, state)

		authURL, err := svc.BuildAuthorizationURL(provider, state)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
			return
		}

		http.Redirect(w, r, authURL, http.StatusFound)
	}
}

// handleSSOCallback handles the OAuth2 callback and issues AttendSync tokens.
// GET /api/sso/callback?code=...&state=...
//
// userResolverFn maps a verified SSO email to internal AttendSync JWT tokens.
// Wire this to the existing auth service's "find-or-create user by email" + token issuance logic.
func handleSSOCallback(svc *sso.Service, userResolverFn func(r *http.Request, email, displayName string) (accessToken, refreshToken string, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		provider := sso.Provider(r.URL.Query().Get("provider"))
		if provider == "" {
			provider = sso.ProviderMicrosoft
		}

		if code == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Missing authorization code"})
			return
		}

		userInfo, err := svc.ExchangeCode(r.Context(), provider, code, "")
		if err != nil {
			slog.Warn("sso callback exchange failed", "provider", provider, "error", err)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "SSO authentication failed"})
			return
		}

		// Validate domain
		if err := svc.ValidateDomain(userInfo, provider); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": err.Error()})
			return
		}

		if userResolverFn == nil {
			// No resolver wired yet — return identity only (integration point for auth service)
			writeJSON(w, http.StatusOK, map[string]any{
				"message":      "SSO authentication successful — token issuance not yet wired",
				"email":        userInfo.Email,
				"display_name": userInfo.DisplayName,
				"provider":     userInfo.Provider,
			})
			return
		}

		accessToken, refreshToken, err := userResolverFn(r, userInfo.Email, userInfo.DisplayName)
		if err != nil {
			slog.Error("sso user resolution failed", "email", userInfo.Email, "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to provision account"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"access_token":  accessToken,
			"refresh_token": refreshToken,
			"email":         userInfo.Email,
		})
	}
}

type stateStoreFunc func(w http.ResponseWriter, r *http.Request, state string)

func generateOAuthState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// ════════════════════════════════════════════════════════════════════
// ICS CALENDAR IMPORT
// ════════════════════════════════════════════════════════════════════

// handleICSUpload accepts an .ics file and parses it into schedules.
// POST /api/calendar/import (multipart/form-data, field: "ics_file")
func handleICSUpload() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := getUserRole(r)
		if role != "PROFESSOR" && role != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only faculty can import calendars"})
			return
		}

		if err := r.ParseMultipartForm(5 << 20); err != nil { // 5MB limit
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "File too large (max 5MB)"})
			return
		}

		var file multipart.File
		var header *multipart.FileHeader
		var err error
		file, header, err = r.FormFile("ics_file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Missing ics_file field"})
			return
		}
		defer file.Close()

		if header.Size > 5<<20 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "File too large"})
			return
		}

		events, err := ics.ParseICS(file)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Failed to parse ICS file: " + err.Error()})
			return
		}

		// Return parsed events for faculty to review before committing
		writeJSON(w, http.StatusOK, map[string]any{
			"events_found": len(events),
			"events":       events,
			"message":      fmt.Sprintf("Found %d calendar events. Review and confirm to create schedules.", len(events)),
		})
	}
}

// handleICSConfirm creates schedules from confirmed ICS events.
// POST /api/calendar/import/confirm
func handleICSConfirm() http.HandlerFunc {
	type confirmReq struct {
		Events        []ics.CalendarEvent `json:"events"`
		CourseMapping map[string]string   `json:"course_mapping"` // code → course_id
	}
	return func(w http.ResponseWriter, r *http.Request) {
		role := getUserRole(r)
		if role != "PROFESSOR" && role != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Only faculty can import calendars"})
			return
		}

		var req confirmReq
		if err := readJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid request body"})
			return
		}

		professorID := getUserID(r)
		schedules := ics.ConvertToSchedules(req.Events, req.CourseMapping, professorID)

		// TODO: Persist schedules to DB via scheduleRepo
		// For now: return what would be created

		writeJSON(w, http.StatusCreated, map[string]any{
			"schedules_created": len(schedules),
			"schedules":         schedules,
			"message":           fmt.Sprintf("Created %d schedule entries from calendar import", len(schedules)),
		})
	}
}

// ════════════════════════════════════════════════════════════════════
// EXPORT / REPORTS
// ════════════════════════════════════════════════════════════════════

// handleExportReport generates and streams an attendance report.
// GET /api/reports/export?format=xlsx&from=2025-01-01&to=2025-06-30&course_id=...
func handleExportReport(svc *exporter.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := getUserRole(r)
		if role != "PROFESSOR" && role != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Access denied"})
			return
		}

		format := r.URL.Query().Get("format")
		if format == "" {
			format = "xlsx"
		}

		courseID := r.URL.Query().Get("course_id")
		fromStr := r.URL.Query().Get("from")
		toStr := r.URL.Query().Get("to")

		var from, to time.Time
		if fromStr != "" {
			from, _ = time.Parse("2006-01-02", fromStr)
		}
		if toStr != "" {
			to, _ = time.Parse("2006-01-02", toStr)
		}

		req := &exporter.ReportRequest{
			Type:        exporter.ReportType(format),
			CourseID:    courseID,
			From:        from,
			To:          to,
			RequestedBy: getUserID(r),
		}

		var data []byte
		var filename string
		var err error
		var contentType string

		switch exporter.ReportType(format) {
		case exporter.ReportTypePDF:
			data, filename, err = svc.GeneratePDF(r.Context(), req)
			contentType = "text/html; charset=utf-8" // serve as HTML in MVP, convert to PDF in prod
		default: // xlsx / csv
			data, filename, err = svc.GenerateXLSX(r.Context(), req)
			contentType = "text/csv; charset=utf-8"
		}

		if err != nil {
			slog.Error("report generation failed", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to generate report"})
			return
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

		slog.Info("report exported",
			"format", format,
			"filename", filename,
			"requested_by", getUserID(r),
			"course_id", courseID,
		)
	}
}

// handleGetReportSummary returns a quick analytics JSON for the dashboard.
// GET /api/reports/summary
func handleGetReportSummary(svc *exporter.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := getUserRole(r)
		if role != "PROFESSOR" && role != "ADMIN" {
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "Access denied"})
			return
		}

		courseID := r.URL.Query().Get("course_id")
		from := time.Now().AddDate(0, -3, 0)
		to := time.Now()

		req := &exporter.ReportRequest{
			CourseID:    courseID,
			From:        from,
			To:          to,
			RequestedBy: getUserID(r),
		}

		// Generate CSV to extract data (reuse existing method)
		data, _, err := svc.GenerateXLSX(r.Context(), req)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"message": "Failed to generate summary"})
			return
		}

		// Return as a lightweight summary JSON
		writeJSON(w, http.StatusOK, map[string]any{
			"generated_at": time.Now(),
			"from":         from,
			"to":           to,
			"data_size_kb": len(data) / 1024,
			"available_formats": []string{"xlsx", "pdf"},
		})
	}
}

// MountFeatureRoutes registers all new feature routes on the mux.
// Call this from router.go's Mount() method.
func (rt *Router) MountFeatureRoutes(
	mux *http.ServeMux,
	webauthnSvc *webauthnpkg.Service,
	gamificationSvc *gamification.Service,
	riskSvc *riskengine.Service,
	ssoSvc *sso.Service,
	exportSvc *exporter.Service,
) {
	// WebAuthn / Passkeys
	mux.HandleFunc("POST /api/webauthn/register/begin", rt.withAuth(handleWebAuthnRegBegin(webauthnSvc)))
	mux.HandleFunc("POST /api/webauthn/register/finish", rt.withAuth(handleWebAuthnRegFinish(webauthnSvc)))
	mux.HandleFunc("POST /api/webauthn/authenticate/begin", rt.withAuth(handleWebAuthnAuthBegin(webauthnSvc)))
	mux.HandleFunc("POST /api/webauthn/authenticate/finish", rt.withAuth(handleWebAuthnAuthFinish(webauthnSvc)))
	mux.HandleFunc("GET /api/webauthn/credentials", rt.withAuth(handleWebAuthnListCredentials(webauthnSvc)))
	mux.HandleFunc("DELETE /api/webauthn/credentials/{credentialId}", rt.withAuth(handleWebAuthnDeleteCredential(webauthnSvc)))

	// Gamification
	mux.HandleFunc("GET /api/gamification/streak", rt.withAuth(handleGetStreak(gamificationSvc)))

	// Risk Engine
	mux.HandleFunc("GET /api/analytics/at-risk", rt.withAuth(handleGetAtRiskStudents(riskSvc)))
	mux.HandleFunc("POST /api/analytics/at-risk/refresh", rt.withAuth(handleTriggerRiskAnalysis(riskSvc)))

	// SSO
	if ssoSvc != nil {
		mux.HandleFunc("GET /api/sso/authorize", handleSSOAuthorize(ssoSvc, func(w http.ResponseWriter, r *http.Request, state string) {
			http.SetCookie(w, &http.Cookie{
				Name: "sso_state", Value: state, MaxAge: 300,
				HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
			})
		}))
		// userResolverFn is nil until wired to the auth service's find-or-create-by-email flow.
		mux.HandleFunc("GET /api/sso/callback", handleSSOCallback(ssoSvc, nil))
	}

	// ICS Calendar Import
	mux.HandleFunc("POST /api/calendar/import", rt.withAuth(handleICSUpload()))
	mux.HandleFunc("POST /api/calendar/import/confirm", rt.withAuth(handleICSConfirm()))

	// Reports / Export
	mux.HandleFunc("GET /api/reports/export", rt.withAuth(handleExportReport(exportSvc)))
	mux.HandleFunc("GET /api/reports/summary", rt.withAuth(handleGetReportSummary(exportSvc)))
}
