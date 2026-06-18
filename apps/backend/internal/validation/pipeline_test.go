package validation

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/attendsync/backend/internal/session"
	"github.com/redis/go-redis/v9"
)

// ═══════════════════════════════════════════════════════════════════
// Validation Pipeline Unit Tests
//
// These tests use a real Redis instance. Set REDIS_URL env var or
// default to localhost:6379. Tests are skipped if Redis is unavailable.
// ═══════════════════════════════════════════════════════════════════

func setupTestRedis(t *testing.T) (*redis.Client, *session.Manager, func()) {
	t.Helper()

	rdb := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
		DB:   15, // use DB 15 for tests
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available, skipping: %v", err)
	}

	// Flush test DB
	rdb.FlushDB(ctx)

	mgr := session.NewManager(rdb)

	cleanup := func() {
		rdb.FlushDB(context.Background())
		rdb.Close()
	}

	return rdb, mgr, cleanup
}

func TestPipeline_Layer1_DistanceCheck(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 100 // don't rate limit in tests
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	tests := []struct {
		name       string
		studentLat float64
		studentLon float64
		expectPass bool
	}{
		{
			name:       "student at professor location",
			studentLat: 18.5204, studentLon: 73.8567,
			expectPass: true,
		},
		{
			name:       "student 25m away (within 40m radius)",
			studentLat: 18.52063, studentLon: 73.8567,
			expectPass: true,
		},
		{
			name:       "student 55m away (outside 40m radius)",
			studentLat: 18.5209, studentLon: 73.8567,
			expectPass: false,
		},
		{
			name:       "student 1km away",
			studentLat: 18.5300, studentLon: 73.8567,
			expectPass: false,
		},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sessionID := fmt.Sprintf("test-session-dist-%d", i)
			studentID := fmt.Sprintf("test-student-dist-%d", i)

			req := &Request{
				SessionID:       sessionID,
				StudentID:       studentID,
				StudentLat:      tt.studentLat,
				StudentLon:      tt.studentLon,
				StudentAccuracy: 5.0,
				ProfLat:         18.5204,
				ProfLon:         73.8567,
				RadiusMetres:    40.0,
			}

			result := pipeline.Validate(ctx, req)
			if result.Allowed != tt.expectPass {
				t.Errorf("expected Allowed=%v, got %v (distance=%.1fm, reject=%s)",
					tt.expectPass, result.Allowed, result.DistanceMetres, result.RejectReason)
			}
		})
	}
}

func TestPipeline_Layer2_GPSAccuracy(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.GPSAccuracyThreshold = 30.0
	cfg.MaxAttemptsPerSession = 100
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	tests := []struct {
		name       string
		accuracy   float64
		expectPass bool
		rejectCode string
	}{
		{"excellent GPS (5m)", 5.0, true, ""},
		{"good GPS (15m)", 15.0, true, ""},
		{"threshold GPS (30m)", 30.0, true, ""},
		{"weak GPS (35m)", 35.0, false, "GPS_ACCURACY_WEAK"},
		{"very weak GPS (100m)", 100.0, false, "GPS_ACCURACY_WEAK"},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &Request{
				SessionID:       fmt.Sprintf("test-session-acc-%d", i),
				StudentID:       fmt.Sprintf("test-student-acc-%d", i),
				StudentLat:      18.5204,
				StudentLon:      73.8567,
				StudentAccuracy: tt.accuracy,
				ProfLat:         18.5204,
				ProfLon:         73.8567,
				RadiusMetres:    40.0,
			}

			result := pipeline.Validate(ctx, req)
			if result.Allowed != tt.expectPass {
				t.Errorf("accuracy=%.0f: expected Allowed=%v, got %v (reject=%s)",
					tt.accuracy, tt.expectPass, result.Allowed, result.RejectReason)
			}
			if !tt.expectPass && result.RejectReason != tt.rejectCode {
				t.Errorf("expected reject=%s, got %s", tt.rejectCode, result.RejectReason)
			}
		})
	}
}

func TestPipeline_Layer4_DeviceFingerprint(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 100
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	t.Run("matching fingerprint passes", func(t *testing.T) {
		req := &Request{
			SessionID:             "test-session-fp-1",
			StudentID:             "test-student-fp-1",
			StudentLat:            18.5204,
			StudentLon:            73.8567,
			StudentAccuracy:       5.0,
			ProfLat:               18.5204,
			ProfLon:               73.8567,
			RadiusMetres:          40.0,
			DeviceFingerprint:     "abc123def456",
			RegisteredFingerprint: "abc123def456",
		}
		result := pipeline.Validate(ctx, req)
		if !result.Allowed {
			t.Errorf("expected pass with matching fingerprint, got reject: %s", result.RejectReason)
		}
	})

	t.Run("mismatched fingerprint rejects", func(t *testing.T) {
		req := &Request{
			SessionID:             "test-session-fp-2",
			StudentID:             "test-student-fp-2",
			StudentLat:            18.5204,
			StudentLon:            73.8567,
			StudentAccuracy:       5.0,
			ProfLat:               18.5204,
			ProfLon:               73.8567,
			RadiusMetres:          40.0,
			DeviceFingerprint:     "DIFFERENT_DEVICE",
			RegisteredFingerprint: "abc123def456",
		}
		result := pipeline.Validate(ctx, req)
		if result.Allowed {
			t.Error("expected reject with mismatched fingerprint")
		}
		if result.RejectReason != "DEVICE_MISMATCH" {
			t.Errorf("expected DEVICE_MISMATCH, got %s", result.RejectReason)
		}
	})

	t.Run("no registered fingerprint passes (first login)", func(t *testing.T) {
		req := &Request{
			SessionID:             "test-session-fp-3",
			StudentID:             "test-student-fp-3",
			StudentLat:            18.5204,
			StudentLon:            73.8567,
			StudentAccuracy:       5.0,
			ProfLat:               18.5204,
			ProfLon:               73.8567,
			RadiusMetres:          40.0,
			DeviceFingerprint:     "new_device_123",
			RegisteredFingerprint: "", // not yet registered
		}
		result := pipeline.Validate(ctx, req)
		if !result.Allowed {
			t.Errorf("expected pass for unregistered device, got reject: %s", result.RejectReason)
		}
	})
}

func TestPipeline_Layer5_RateLimit(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 3
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	sessionID := "test-session-rl"
	studentID := "test-student-rl"

	for i := 0; i < 3; i++ {
		req := &Request{
			SessionID:       sessionID,
			StudentID:       studentID,
			StudentLat:      18.5204,
			StudentLon:      73.8567,
			StudentAccuracy: 5.0,
			ProfLat:         18.5204,
			ProfLon:         73.8567,
			RadiusMetres:    40.0,
		}
		result := pipeline.Validate(ctx, req)
		if !result.Allowed {
			t.Errorf("attempt %d: expected pass, got reject: %s", i+1, result.RejectReason)
		}
	}

	// 4th attempt should be rate limited
	req := &Request{
		SessionID:       sessionID,
		StudentID:       studentID,
		StudentLat:      18.5204,
		StudentLon:      73.8567,
		StudentAccuracy: 5.0,
		ProfLat:         18.5204,
		ProfLon:         73.8567,
		RadiusMetres:    40.0,
	}
	result := pipeline.Validate(ctx, req)
	if result.Allowed {
		t.Error("4th attempt should be rate limited")
	}
	if result.RejectReason != "RATE_LIMIT_EXCEEDED" {
		t.Errorf("expected RATE_LIMIT_EXCEEDED, got %s", result.RejectReason)
	}
}

func TestPipeline_Layer6_OneTimeToken(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 100
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	sessionID := "test-session-token"
	studentID := "test-student-token"

	// First mark — should pass
	req := &Request{
		SessionID:       sessionID,
		StudentID:       studentID,
		StudentLat:      18.5204,
		StudentLon:      73.8567,
		StudentAccuracy: 5.0,
		ProfLat:         18.5204,
		ProfLon:         73.8567,
		RadiusMetres:    40.0,
	}
	result := pipeline.Validate(ctx, req)
	if !result.Allowed {
		t.Errorf("first mark should pass, got reject: %s", result.RejectReason)
	}

	// Simulate token being marked as used (normally done in MarkAttendance)
	mgr.MarkTokenUsed(ctx, sessionID, studentID, 5*time.Minute)

	// Second mark — should be rejected
	result2 := pipeline.Validate(ctx, req)
	if result2.Allowed {
		t.Error("second mark should be rejected (token already used)")
	}
	if result2.RejectReason != "TOKEN_ALREADY_USED" {
		t.Errorf("expected TOKEN_ALREADY_USED, got %s", result2.RejectReason)
	}
}

func TestPipeline_Layer7_MockLocation(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 100
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	t.Run("round number coordinates flagged", func(t *testing.T) {
		req := &Request{
			SessionID:       "test-session-mock-1",
			StudentID:       "test-student-mock-1",
			StudentLat:      18.5200,  // suspiciously round
			StudentLon:      73.8500,  // suspiciously round
			StudentAccuracy: 5.0,
			ProfLat:         18.5200,
			ProfLon:         73.8500,
			RadiusMetres:    40.0,
		}
		result := pipeline.Validate(ctx, req)
		// Should still be allowed but flagged
		if !result.Allowed {
			t.Errorf("round coords should be flagged, not rejected: %s", result.RejectReason)
		}
		if result.Status != "FLAGGED" {
			t.Errorf("expected FLAGGED status, got %s", result.Status)
		}
		found := false
		for _, f := range result.Flags {
			if f == "MOCK_LOCATION_SUSPECTED" {
				found = true
				break
			}
		}
		if !found {
			t.Error("expected MOCK_LOCATION_SUSPECTED flag")
		}
	})
}

func TestPipeline_FullPassClean(t *testing.T) {
	rdb, mgr, cleanup := setupTestRedis(t)
	defer cleanup()

	cfg := DefaultConfig()
	cfg.MaxAttemptsPerSession = 100
	pipeline := NewPipeline(mgr, rdb, cfg)
	ctx := context.Background()

	req := &Request{
		SessionID:             "test-session-clean",
		StudentID:             "test-student-clean",
		StudentLat:            18.52045, // realistic GPS coordinates (not round)
		StudentLon:            73.85673,
		StudentAccuracy:       8.0,
		DeviceFingerprint:     "real_device_hash_abc123",
		RegisteredFingerprint: "real_device_hash_abc123",
		ProfLat:               18.5204,
		ProfLon:               73.8567,
		RadiusMetres:          40.0,
	}

	result := pipeline.Validate(ctx, req)
	if !result.Allowed {
		t.Errorf("clean request should pass, got reject: %s", result.RejectReason)
	}
	if result.Status != "PRESENT" {
		t.Errorf("expected PRESENT status, got %s", result.Status)
	}
	if len(result.Flags) != 0 {
		t.Errorf("expected no flags, got %v", result.Flags)
	}
	if result.DistanceMetres < 0 || result.DistanceMetres > 10 {
		t.Errorf("unexpected distance: %.2fm", result.DistanceMetres)
	}
}
