// Package session manages the Redis-backed session state for active attendance windows.
// All hot-path data (active sessions, GPS history, token usage, marks) lives in Redis
// for sub-millisecond access during the attendance burst window.
package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/attendsync/backend/internal/geo"
	"github.com/redis/go-redis/v9"
)

// Manager handles all Redis operations for attendance sessions.
type Manager struct {
	rdb *redis.Client
}

// NewManager creates a new session Manager.
func NewManager(rdb *redis.Client) *Manager {
	return &Manager{rdb: rdb}
}

// SessionData is the Redis-cached session state (hot path).
type SessionData struct {
	SessionID    string    `json:"session_id"`
	CourseID     string    `json:"course_id"`
	ProfessorID  string    `json:"professor_id"`
	ProfLat      float64   `json:"prof_lat"`
	ProfLon      float64   `json:"prof_lon"`
	ProfAccuracy float64   `json:"prof_accuracy"`
	RadiusMetres int       `json:"radius_metres"`
	ExpiresAt    time.Time `json:"expires_at"`
	Token        string    `json:"token"`
	QRPayload    string    `json:"qr_payload"`
}

// ── Session CRUD ────────────────────────────────────────────────────

// StoreSession writes session data to Redis with TTL.
func (m *Manager) StoreSession(ctx context.Context, sd *SessionData, ttl time.Duration) error {
	data, err := json.Marshal(sd)
	if err != nil {
		return fmt.Errorf("marshalling session data: %w", err)
	}

	key := fmt.Sprintf("session:%s", sd.SessionID)
	if err := m.rdb.Set(ctx, key, data, ttl).Err(); err != nil {
		return fmt.Errorf("storing session in Redis: %w", err)
	}
	return nil
}

// GetSession retrieves session data from Redis.
func (m *Manager) GetSession(ctx context.Context, sessionID string) (*SessionData, error) {
	key := fmt.Sprintf("session:%s", sessionID)
	data, err := m.rdb.Get(ctx, key).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, fmt.Errorf("session not found or expired: %s", sessionID)
		}
		return nil, fmt.Errorf("getting session from Redis: %w", err)
	}

	var sd SessionData
	if err := json.Unmarshal(data, &sd); err != nil {
		return nil, fmt.Errorf("unmarshalling session data: %w", err)
	}
	return &sd, nil
}

// DeleteSession removes all Redis keys for a session.
func (m *Manager) DeleteSession(ctx context.Context, sessionID string) error {
	keys := []string{
		fmt.Sprintf("session:%s", sessionID),
		fmt.Sprintf("session:%s:marks", sessionID),
	}

	// Also delete all per-student token-used keys (pattern scan)
	iter := m.rdb.Scan(ctx, 0, fmt.Sprintf("session:%s:used:*", sessionID), 1000).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}

	if len(keys) > 0 {
		m.rdb.Del(ctx, keys...)
	}
	return nil
}

// ── Token Usage (Layer 6 — One-Time Session Token) ──────────────────

// MarkTokenUsed marks a session token as consumed by a specific student.
func (m *Manager) MarkTokenUsed(ctx context.Context, sessionID, studentID string, ttl time.Duration) error {
	key := fmt.Sprintf("session:%s:used:%s", sessionID, studentID)
	return m.rdb.Set(ctx, key, "1", ttl).Err()
}

// IsTokenUsed checks if a student has already used their session token.
func (m *Manager) IsTokenUsed(ctx context.Context, sessionID, studentID string) (bool, error) {
	key := fmt.Sprintf("session:%s:used:%s", sessionID, studentID)
	exists, err := m.rdb.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return exists > 0, nil
}

// ── Mark Tracking ───────────────────────────────────────────────────

// AddMark records a student's attendance mark in the Redis sorted set.
func (m *Manager) AddMark(ctx context.Context, sessionID, studentID string) error {
	key := fmt.Sprintf("session:%s:marks", sessionID)
	return m.rdb.ZAdd(ctx, key, redis.Z{
		Score:  float64(time.Now().UnixMilli()),
		Member: studentID,
	}).Err()
}

// GetMarkedStudentIDs returns all student IDs who marked attendance in this session.
func (m *Manager) GetMarkedStudentIDs(ctx context.Context, sessionID string) ([]string, error) {
	key := fmt.Sprintf("session:%s:marks", sessionID)
	return m.rdb.ZRange(ctx, key, 0, -1).Result()
}

// CountMarks returns the number of students who have marked in this session.
func (m *Manager) CountMarks(ctx context.Context, sessionID string) (int64, error) {
	key := fmt.Sprintf("session:%s:marks", sessionID)
	return m.rdb.ZCard(ctx, key).Result()
}

// ── GPS History (Layer 3 — Velocity + Layer 7 — Jitter) ─────────────

// GPSRecord is a timestamped GPS reading stored in Redis.
type GPSRecord struct {
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	Accuracy  float64   `json:"acc"`
	Timestamp time.Time `json:"ts"`
}

// StoreGPSReading appends a GPS reading to the student's history in Redis.
// Keeps the last 5 readings with a 10-minute TTL.
func (m *Manager) StoreGPSReading(ctx context.Context, studentID string, reading GPSRecord) error {
	key := fmt.Sprintf("student:gps:%s", studentID)

	data, err := json.Marshal(reading)
	if err != nil {
		return err
	}

	pipe := m.rdb.Pipeline()
	pipe.RPush(ctx, key, data)
	pipe.LTrim(ctx, key, -5, -1) // keep only last 5
	pipe.Expire(ctx, key, 10*time.Minute)
	_, err = pipe.Exec(ctx)
	return err
}

// GetGPSHistory retrieves the student's recent GPS readings from Redis.
func (m *Manager) GetGPSHistory(ctx context.Context, studentID string) ([]geo.GPSReading, error) {
	key := fmt.Sprintf("student:gps:%s", studentID)
	data, err := m.rdb.LRange(ctx, key, 0, -1).Result()
	if err != nil {
		return nil, err
	}

	var readings []geo.GPSReading
	for _, d := range data {
		var r GPSRecord
		if err := json.Unmarshal([]byte(d), &r); err != nil {
			slog.Warn("failed to unmarshal GPS record", "error", err)
			continue
		}
		readings = append(readings, geo.GPSReading{
			Lat:       r.Lat,
			Lon:       r.Lon,
			Accuracy:  r.Accuracy,
			Timestamp: r.Timestamp,
		})
	}
	return readings, nil
}

// GetLastGPSReading returns the most recent GPS reading for a student.
func (m *Manager) GetLastGPSReading(ctx context.Context, studentID string) (*geo.GPSReading, error) {
	key := fmt.Sprintf("student:gps:%s", studentID)
	data, err := m.rdb.LIndex(ctx, key, -1).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil // no history
		}
		return nil, err
	}

	var r GPSRecord
	if err := json.Unmarshal([]byte(data), &r); err != nil {
		return nil, err
	}

	return &geo.GPSReading{
		Lat:       r.Lat,
		Lon:       r.Lon,
		Accuracy:  r.Accuracy,
		Timestamp: r.Timestamp,
	}, nil
}

// ── Mock Location Strike Counter (Layer 7) ──────────────────────────

// IncrementMockLocationStrike increments the mock-location flag counter for a student.
// Returns the new count.
func (m *Manager) IncrementMockLocationStrike(ctx context.Context, studentID string, windowDays int) (int64, error) {
	key := fmt.Sprintf("student:mock_strikes:%s", studentID)
	pipe := m.rdb.Pipeline()
	incrCmd := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, time.Duration(windowDays)*24*time.Hour)
	_, err := pipe.Exec(ctx)
	if err != nil {
		return 0, err
	}
	return incrCmd.Val(), nil
}

// ── Pub/Sub ─────────────────────────────────────────────────────────

// PublishSessionEvent publishes an event to the course's Pub/Sub channel.
func (m *Manager) PublishSessionEvent(ctx context.Context, courseID string, event interface{}) error {
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshalling event: %w", err)
	}
	channel := fmt.Sprintf("course:%s", courseID)
	return m.rdb.Publish(ctx, channel, data).Err()
}

// SubscribeToCourse subscribes to a course's Pub/Sub channel.
func (m *Manager) SubscribeToCourse(ctx context.Context, courseID string) *redis.PubSub {
	channel := fmt.Sprintf("course:%s", courseID)
	return m.rdb.Subscribe(ctx, channel)
}

// ── Rate Limiting (Layer 5) ─────────────────────────────────────────

// CheckRateLimit implements a sliding window rate limiter.
// Returns (allowed, attemptsUsed, error).
func (m *Manager) CheckRateLimit(ctx context.Context, key string, maxAttempts int, window time.Duration) (bool, int, error) {
	now := time.Now()
	windowStart := now.Add(-window)

	pipe := m.rdb.Pipeline()
	pipe.ZRemRangeByScore(ctx, key, "0", fmt.Sprintf("%d", windowStart.UnixNano()))
	countCmd := pipe.ZCard(ctx, key)
	pipe.ZAdd(ctx, key, redis.Z{
		Score:  float64(now.UnixNano()),
		Member: fmt.Sprintf("%d", now.UnixNano()),
	})
	pipe.Expire(ctx, key, window)
	_, err := pipe.Exec(ctx)
	if err != nil {
		return false, 0, err
	}

	count := int(countCmd.Val())
	if count >= maxAttempts {
		return false, count, nil
	}
	return true, count, nil
}
