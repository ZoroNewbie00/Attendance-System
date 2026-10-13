package session

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func setupTestRedis(t *testing.T) (*Manager, func()) {
	t.Helper()

	rdb := redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
		DB:   14, // use DB 14 for session tests
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available, skipping: %v", err)
	}

	rdb.FlushDB(ctx)
	mgr := NewManager(rdb)

	cleanup := func() {
		rdb.FlushDB(context.Background())
		rdb.Close()
	}

	return mgr, cleanup
}

func TestSessionCRUD(t *testing.T) {
	mgr, cleanup := setupTestRedis(t)
	defer cleanup()
	ctx := context.Background()

	// Store
	sd := &SessionData{
		SessionID:    "test-session-1",
		CourseID:     "course-1",
		ProfessorID:  "prof-1",
		ProfLat:      18.5204,
		ProfLon:      73.8567,
		RadiusMetres: 40,
		ExpiresAt:    time.Now().Add(5 * time.Minute),
		Token:        "jwt-token-abc",
	}
	if err := mgr.StoreSession(ctx, sd, 5*time.Minute); err != nil {
		t.Fatalf("StoreSession failed: %v", err)
	}

	// Get
	retrieved, err := mgr.GetSession(ctx, "test-session-1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if retrieved.CourseID != "course-1" {
		t.Errorf("expected course-1, got %s", retrieved.CourseID)
	}
	if retrieved.RadiusMetres != 40 {
		t.Errorf("expected radius 40, got %d", retrieved.RadiusMetres)
	}

	// Delete
	if err := mgr.DeleteSession(ctx, "test-session-1"); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	_, err = mgr.GetSession(ctx, "test-session-1")
	if err == nil {
		t.Error("expected error after delete, got nil")
	}
}

func TestTokenUsage(t *testing.T) {
	mgr, cleanup := setupTestRedis(t)
	defer cleanup()
	ctx := context.Background()

	sessionID := "sess-token-test"
	studentID := "student-1"

	// Not used yet
	used, err := mgr.IsTokenUsed(ctx, sessionID, studentID)
	if err != nil {
		t.Fatalf("IsTokenUsed failed: %v", err)
	}
	if used {
		t.Error("token should not be used yet")
	}

	// Mark as used
	if err := mgr.MarkTokenUsed(ctx, sessionID, studentID, 5*time.Minute); err != nil {
		t.Fatalf("MarkTokenUsed failed: %v", err)
	}

	// Now it should be used
	used, err = mgr.IsTokenUsed(ctx, sessionID, studentID)
	if err != nil {
		t.Fatalf("IsTokenUsed after mark failed: %v", err)
	}
	if !used {
		t.Error("token should be used after marking")
	}
}

func TestMarkTracking(t *testing.T) {
	mgr, cleanup := setupTestRedis(t)
	defer cleanup()
	ctx := context.Background()

	sessionID := "sess-marks-test"

	// Add marks
	mgr.AddMark(ctx, sessionID, "student-1")
	mgr.AddMark(ctx, sessionID, "student-2")
	mgr.AddMark(ctx, sessionID, "student-3")

	// Count
	count, err := mgr.CountMarks(ctx, sessionID)
	if err != nil {
		t.Fatalf("CountMarks failed: %v", err)
	}
	if count != 3 {
		t.Errorf("expected 3 marks, got %d", count)
	}

	// Get IDs
	ids, err := mgr.GetMarkedStudentIDs(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetMarkedStudentIDs failed: %v", err)
	}
	if len(ids) != 3 {
		t.Errorf("expected 3 IDs, got %d", len(ids))
	}
}

func TestGPSHistory(t *testing.T) {
	mgr, cleanup := setupTestRedis(t)
	defer cleanup()
	ctx := context.Background()

	studentID := "student-gps-test"

	// Store 5 readings
	for i := 0; i < 5; i++ {
		r := GPSRecord{
			Lat:       18.5204 + float64(i)*0.00001,
			Lon:       73.8567 + float64(i)*0.00001,
			Accuracy:  5.0,
			Timestamp: time.Now().Add(time.Duration(i) * time.Second),
		}
		if err := mgr.StoreGPSReading(ctx, studentID, r); err != nil {
			t.Fatalf("StoreGPSReading failed: %v", err)
		}
	}

	// Get history
	readings, err := mgr.GetGPSHistory(ctx, studentID)
	if err != nil {
		t.Fatalf("GetGPSHistory failed: %v", err)
	}
	if len(readings) != 5 {
		t.Errorf("expected 5 readings, got %d", len(readings))
	}

	// Get last
	last, err := mgr.GetLastGPSReading(ctx, studentID)
	if err != nil {
		t.Fatalf("GetLastGPSReading failed: %v", err)
	}
	if last == nil {
		t.Fatal("expected non-nil last reading")
	}
	// Last reading should be the 5th one (index 4).
	// Compared with a tolerance: the stored value is computed at runtime and
	// rounded twice, while a constant expression is rounded once, so the two
	// can differ by 1 ULP even though they print identically.
	expectedLat := 18.5204 + 4*0.00001
	if math.Abs(last.Lat-expectedLat) > 1e-9 {
		t.Errorf("expected lat %f, got %f", expectedLat, last.Lat)
	}
}

func TestRateLimit(t *testing.T) {
	mgr, cleanup := setupTestRedis(t)
	defer cleanup()
	ctx := context.Background()

	key := "ratelimit:test-key"
	maxAttempts := 3
	window := 30 * time.Second

	// First 3 should pass
	for i := 0; i < maxAttempts; i++ {
		allowed, _, err := mgr.CheckRateLimit(ctx, key, maxAttempts, window)
		if err != nil {
			t.Fatalf("attempt %d: CheckRateLimit failed: %v", i+1, err)
		}
		if !allowed {
			t.Errorf("attempt %d: should be allowed", i+1)
		}
	}

	// 4th should be rejected
	allowed, _, err := mgr.CheckRateLimit(ctx, key, maxAttempts, window)
	if err != nil {
		t.Fatalf("CheckRateLimit failed: %v", err)
	}
	if allowed {
		t.Error("4th attempt should be rate limited")
	}
}
