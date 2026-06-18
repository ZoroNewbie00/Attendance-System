// Package validation implements the 8-layer GPS anti-spoofing pipeline.
//
// Each layer runs sequentially inside MarkAttendance. If ANY layer returns
// a hard-reject, the pipeline stops immediately. Soft-flags accumulate
// but still allow the student to be marked PRESENT (with FLAGGED status).
//
// Layer 1: Haversine distance check
// Layer 2: GPS accuracy gating
// Layer 3: Velocity impossibility check
// Layer 4: Device fingerprint binding
// Layer 5: Rate limiting
// Layer 6: One-time session token
// Layer 7: Mock location / GPS jitter detection
// Layer 8: IP intelligence + VPN/proxy detection
package validation

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/attendsync/backend/internal/geo"
	"github.com/attendsync/backend/internal/security"
	"github.com/attendsync/backend/internal/session"
	"github.com/redis/go-redis/v9"
)

// Result contains the outcome of the validation pipeline.
type Result struct {
	Allowed        bool
	Status         string   // "PRESENT", "REJECTED", "FLAGGED"
	RejectReason   string   // primary hard-reject reason (if any)
	Flags          []string // accumulated soft-flag reasons
	DistanceMetres float64
	Message        string // human-readable message for the student
}

// Request contains all data needed to run the validation pipeline.
type Request struct {
	SessionID         string
	StudentID         string
	StudentLat        float64
	StudentLon        float64
	StudentAccuracy   float64
	DeviceFingerprint string
	IPAddress         string

	// Session context (from Redis)
	ProfLat      float64
	ProfLon      float64
	RadiusMetres float64

	// Student context (from DB)
	RegisteredFingerprint string // empty if not yet registered
	CourseID              string
}

// Config holds tunable thresholds for the pipeline.
type Config struct {
	GPSAccuracyThreshold     float64 // metres, default 30
	VelocityThresholdKmh     float64 // km/h, default 15
	MaxAttemptsPerSession    int     // default 3
	MockLocationStrikeLimit  int     // default 2
	MockLocationWindowDays   int     // default 30
	CampusLat                float64
	CampusLon                float64
	IPIntelAPIKey            string
	IPIntelProvider          string
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() *Config {
	return &Config{
		GPSAccuracyThreshold:    30.0,
		VelocityThresholdKmh:    15.0,
		MaxAttemptsPerSession:   3,
		MockLocationStrikeLimit: 2,
		MockLocationWindowDays:  30,
	}
}

// Pipeline orchestrates the 8-layer anti-spoofing validation.
type Pipeline struct {
	sessMgr *session.Manager
	rdb     *redis.Client
	cfg     *Config
}

// NewPipeline creates a new validation pipeline.
func NewPipeline(sessMgr *session.Manager, rdb *redis.Client, cfg *Config) *Pipeline {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	return &Pipeline{sessMgr: sessMgr, rdb: rdb, cfg: cfg}
}

// Validate runs all 8 layers sequentially. Fail-fast on hard rejects.
func (p *Pipeline) Validate(ctx context.Context, req *Request) *Result {
	result := &Result{
		Allowed: true,
		Status:  "PRESENT",
		Flags:   make([]string, 0),
	}

	logger := slog.With(
		"student_id", req.StudentID,
		"session_id", req.SessionID,
	)

	// ── Layer 5: Rate Limiting ──────────────────────────────────
	// Run rate limit FIRST to prevent resource exhaustion from repeated attempts.
	{
		rateLimitKey := fmt.Sprintf("ratelimit:mark:%s:%s", req.StudentID, req.SessionID)
		allowed, attempts, err := p.sessMgr.CheckRateLimit(ctx, rateLimitKey,
			p.cfg.MaxAttemptsPerSession, 30*time.Minute)
		if err != nil {
			logger.Error("rate limiter error", "error", err)
			// Fail closed
			return hardReject(result, "RATE_LIMIT_ERROR",
				"An internal error occurred. Please try again.")
		}
		if !allowed {
			logger.Warn("rate limit exceeded",
				"attempts", attempts,
				"max", p.cfg.MaxAttemptsPerSession)
			return hardReject(result, "RATE_LIMIT_EXCEEDED",
				fmt.Sprintf("Too many attempts (%d/%d). You are locked out of this session.",
					attempts, p.cfg.MaxAttemptsPerSession))
		}
	}

	// ── Layer 6: One-Time Session Token ─────────────────────────
	{
		used, err := p.sessMgr.IsTokenUsed(ctx, req.SessionID, req.StudentID)
		if err != nil {
			logger.Error("token usage check error", "error", err)
			return hardReject(result, "TOKEN_CHECK_ERROR",
				"An internal error occurred. Please try again.")
		}
		if used {
			logger.Warn("token already used")
			return hardReject(result, "TOKEN_ALREADY_USED",
				"You have already marked attendance for this session.")
		}
	}

	// ── Layer 4: Device Fingerprint Binding ─────────────────────
	{
		if req.RegisteredFingerprint != "" && req.DeviceFingerprint != req.RegisteredFingerprint {
			logger.Warn("device fingerprint mismatch",
				"registered", req.RegisteredFingerprint[:8]+"...",
				"submitted", req.DeviceFingerprint[:min(8, len(req.DeviceFingerprint))]+"...",
			)
			return hardReject(result, "DEVICE_MISMATCH",
				"This device is not registered to your account. Contact your admin to update your device.")
		}
	}

	// ── Layer 1: Haversine Distance Check ───────────────────────
	{
		distance, withinRadius := geo.IsWithinRadius(
			req.ProfLat, req.ProfLon,
			req.StudentLat, req.StudentLon,
			req.RadiusMetres, req.StudentAccuracy,
		)
		result.DistanceMetres = distance

		if !withinRadius {
			logger.Warn("student out of range",
				"distance_m", fmt.Sprintf("%.1f", distance),
				"radius_m", req.RadiusMetres,
			)
			return hardReject(result, "OUT_OF_RANGE",
				fmt.Sprintf("You are %.0fm away from the classroom. Move within %dm to mark attendance.",
					distance, int(req.RadiusMetres)))
		}
		logger.Debug("distance check passed", "distance_m", fmt.Sprintf("%.1f", distance))
	}

	// ── Layer 2: GPS Accuracy Gating ────────────────────────────
	{
		if req.StudentAccuracy > p.cfg.GPSAccuracyThreshold {
			logger.Warn("GPS accuracy too weak",
				"accuracy_m", fmt.Sprintf("%.1f", req.StudentAccuracy),
				"threshold_m", p.cfg.GPSAccuracyThreshold,
			)
			return hardReject(result, "GPS_ACCURACY_WEAK",
				"Your GPS signal is too weak to verify your location. Move closer to a window, disable any VPN, and retry.")
		}
	}

	// ── Layer 3: Velocity Impossibility Check ───────────────────
	{
		lastReading, err := p.sessMgr.GetLastGPSReading(ctx, req.StudentID)
		if err != nil {
			logger.Warn("failed to get last GPS reading", "error", err)
			// Non-fatal: skip velocity check if no history
		} else if lastReading != nil {
			speed, isSuspicious := geo.VelocityCheck(
				*lastReading,
				req.StudentLat, req.StudentLon,
				time.Now(),
				p.cfg.VelocityThresholdKmh,
			)
			if isSuspicious {
				logger.Warn("velocity anomaly detected",
					"implied_speed_kmh", fmt.Sprintf("%.1f", speed),
					"threshold_kmh", p.cfg.VelocityThresholdKmh,
				)
				result.Flags = append(result.Flags, "VELOCITY_ANOMALY")
			}
		}
	}

	// ── Layer 7: Mock Location / GPS Jitter Detection ───────────
	{
		// Store the current reading first
		_ = p.sessMgr.StoreGPSReading(ctx, req.StudentID, session.GPSRecord{
			Lat:       req.StudentLat,
			Lon:       req.StudentLon,
			Accuracy:  req.StudentAccuracy,
			Timestamp: time.Now(),
		})

		// Check for static readings (bit-for-bit identical GPS = mocked)
		readings, err := p.sessMgr.GetGPSHistory(ctx, req.StudentID)
		if err == nil && len(readings) >= 3 {
			if geo.IsSuspiciouslyStatic(readings) {
				logger.Warn("suspiciously static GPS readings detected")
				result.Flags = append(result.Flags, "MOCK_LOCATION_SUSPECTED")
			}
		}

		// Check for suspiciously round coordinates
		if geo.HasSuspiciousCoordinates(req.StudentLat, req.StudentLon) {
			logger.Warn("suspiciously round GPS coordinates",
				"lat", req.StudentLat,
				"lon", req.StudentLon,
			)
			result.Flags = append(result.Flags, "MOCK_LOCATION_SUSPECTED")
		}

		// If mock location flagged, increment strike counter
		for _, f := range result.Flags {
			if f == "MOCK_LOCATION_SUSPECTED" {
				strikes, err := p.sessMgr.IncrementMockLocationStrike(
					ctx, req.StudentID, p.cfg.MockLocationWindowDays)
				if err == nil && int(strikes) >= p.cfg.MockLocationStrikeLimit {
					logger.Error("mock location strike threshold reached — account should be suspended",
						"strikes", strikes,
						"threshold", p.cfg.MockLocationStrikeLimit,
					)
					// Don't hard-reject here — flag for admin review
					result.Flags = append(result.Flags, "AUTO_SUSPEND_PENDING")
				}
				break // only count once per attempt
			}
		}
	}

	// ── Layer 8: IP Intelligence + VPN/Proxy Detection ──────────
	{
		if p.cfg.IPIntelAPIKey != "" && req.IPAddress != "" {
			ipResult, err := security.CheckIPIntelligence(
				ctx, p.rdb, req.IPAddress,
				p.cfg.CampusLat, p.cfg.CampusLon,
				p.cfg.IPIntelAPIKey, p.cfg.IPIntelProvider,
			)
			if err != nil {
				logger.Warn("IP intelligence check failed", "error", err)
				// Non-fatal: allow through if API is down
			} else {
				switch ipResult.Action {
				case "HARD_REJECT":
					logger.Warn("IP intelligence hard reject",
						"reason", ipResult.Reason,
						"distance_km", fmt.Sprintf("%.1f", ipResult.DistanceKm),
					)
					msg := "Your network connection appears suspicious. Disable any VPN or proxy and retry."
					if ipResult.Reason == "GEO_IP_MISMATCH" {
						msg = "Your IP address is located too far from campus. Ensure you're on a local network."
					}
					return hardReject(result, ipResult.Reason, msg)
				case "SOFT_FLAG":
					logger.Info("IP intelligence soft flag",
						"reason", ipResult.Reason,
						"distance_km", fmt.Sprintf("%.1f", ipResult.DistanceKm),
					)
					result.Flags = append(result.Flags, ipResult.Reason)
				}
			}
		}
	}

	// ── Final Decision ──────────────────────────────────────────
	if len(result.Flags) > 0 {
		result.Status = "FLAGGED"
		result.Message = "Attendance marked successfully. Some checks were flagged for review."
		logger.Info("attendance marked with flags",
			"flags", result.Flags,
			"distance_m", fmt.Sprintf("%.1f", result.DistanceMetres),
		)
	} else {
		result.Status = "PRESENT"
		result.Message = "Attendance marked successfully!"
		logger.Info("attendance marked clean",
			"distance_m", fmt.Sprintf("%.1f", result.DistanceMetres),
		)
	}

	return result
}

// hardReject sets the result to a hard rejection and returns it.
func hardReject(result *Result, reason, message string) *Result {
	result.Allowed = false
	result.Status = "REJECTED"
	result.RejectReason = reason
	result.Message = message
	return result
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
