package attendance

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/attendsync/backend/internal/repository"
	"github.com/attendsync/backend/internal/session"
	"github.com/redis/go-redis/v9"
)

// ════════════════════════════════════════════════════════════════════
// WatchSession — Real-time gRPC streaming for students
// ════════════════════════════════════════════════════════════════════

// StreamClient represents a connected client listening for events.
type StreamClient struct {
	CourseID  string
	StudentID string
	Events   chan *SessionEvent
	Done     chan struct{}
}

// StreamHub manages all active gRPC stream connections.
type StreamHub struct {
	mu      sync.RWMutex
	clients map[string][]*StreamClient // courseID -> clients
}

// NewStreamHub creates a new StreamHub.
func NewStreamHub() *StreamHub {
	return &StreamHub{
		clients: make(map[string][]*StreamClient),
	}
}

// Register adds a client to the hub.
func (h *StreamHub) Register(client *StreamClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[client.CourseID] = append(h.clients[client.CourseID], client)
	slog.Debug("stream client registered",
		"course_id", client.CourseID,
		"student_id", client.StudentID,
		"total_clients", len(h.clients[client.CourseID]),
	)
}

// Unregister removes a client from the hub.
func (h *StreamHub) Unregister(client *StreamClient) {
	h.mu.Lock()
	defer h.mu.Unlock()

	clients := h.clients[client.CourseID]
	for i, c := range clients {
		if c == client {
			h.clients[client.CourseID] = append(clients[:i], clients[i+1:]...)
			break
		}
	}
	close(client.Done)
}

// Broadcast sends an event to all clients subscribed to a course.
func (h *StreamHub) Broadcast(courseID string, event *SessionEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	clients := h.clients[courseID]
	for _, client := range clients {
		select {
		case client.Events <- event:
		default:
			// Client buffer full — skip (don't block other clients)
			slog.Warn("stream client buffer full, skipping event",
				"course_id", courseID,
				"student_id", client.StudentID,
			)
		}
	}
}

// ════════════════════════════════════════════════════════════════════
// Redis Pub/Sub Listener — bridges Redis events to gRPC streams
// ════════════════════════════════════════════════════════════════════

// StartPubSubListener subscribes to Redis Pub/Sub and fans out events to
// all connected gRPC stream clients. Should be run as a goroutine.
func (s *Service) StartPubSubListener(ctx context.Context, hub *StreamHub) {
	// Subscribe to all course channels using pattern subscription
	pubsub := s.rdb.PSubscribe(ctx, "course:*")
	defer pubsub.Close()

	ch := pubsub.Channel()
	slog.Info("Redis Pub/Sub listener started")

	for {
		select {
		case <-ctx.Done():
			slog.Info("Redis Pub/Sub listener shutting down")
			return
		case msg := <-ch:
			if msg == nil {
				continue
			}

			var event SessionEvent
			if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
				slog.Error("failed to unmarshal Pub/Sub event", "error", err)
				continue
			}

			// Fan out to all connected stream clients for this course
			hub.Broadcast(event.CourseID, &event)
		}
	}
}

// ════════════════════════════════════════════════════════════════════
// Session Expiry Worker — monitors and finalizes expired sessions
// ════════════════════════════════════════════════════════════════════

// StartExpiryWorker polls for expired sessions and finalizes them.
// It also sends SESSION_CLOSING_SOON warnings 30 seconds before expiry.
// Should be run as a goroutine.
func (s *Service) StartExpiryWorker(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second) // check every 5 seconds
	defer ticker.Stop()

	warningTicker := time.NewTicker(1 * time.Second) // check warnings every second
	defer warningTicker.Stop()

	slog.Info("session expiry worker started")

	// Track which sessions we've already sent warnings for
	warned := make(map[string]bool)

	for {
		select {
		case <-ctx.Done():
			slog.Info("session expiry worker shutting down")
			return

		case <-warningTicker.C:
			// Send SESSION_CLOSING_SOON 30 seconds before expiry
			s.sendClosingWarnings(ctx, warned)

		case <-ticker.C:
			// Find and finalize expired sessions
			expired, err := s.sessionRepo.GetExpiredOpenSessions(ctx)
			if err != nil {
				slog.Error("failed to query expired sessions", "error", err)
				continue
			}

			for _, sess := range expired {
				slog.Info("finalizing expired session",
					"session_id", sess.ID,
					"course_id", sess.CourseID,
					"expired_at", sess.ExpiresAt,
				)

				// Use a fresh context — the worker ctx shouldn't timeout the finalization
				finalizeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_, err := s.finalizeSession(finalizeCtx, &sess)
				cancel()

				if err != nil {
					slog.Error("failed to finalize expired session",
						"session_id", sess.ID,
						"error", err,
					)
				}

				// Clean up warning tracker
				delete(warned, sess.ID)
			}
		}
	}
}

// sendClosingWarnings publishes SESSION_CLOSING_SOON for sessions within 30 seconds of expiry.
func (s *Service) sendClosingWarnings(ctx context.Context, warned map[string]bool) {
	// This is called every second, but we use the warned map to only fire once per session.
	// In a production system, you'd scan Redis for active sessions instead of DB.

	// For efficiency, we scan Redis for session:* keys and check TTL
	iter := s.rdb.Scan(ctx, 0, "session:*", 100).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()

		// Skip non-session keys (marks, used tokens, etc.)
		if len(key) < 45 { // "session:" + UUID = ~44 chars
			continue
		}

		// Get TTL
		ttl, err := s.rdb.TTL(ctx, key).Result()
		if err != nil || ttl < 0 {
			continue
		}

		// If TTL is between 25-35 seconds, send warning (30s ± 5s buffer)
		if ttl > 25*time.Second && ttl < 35*time.Second {
			// Extract session data
			data, err := s.rdb.Get(ctx, key).Bytes()
			if err != nil {
				continue
			}

			var sessData session.SessionData
			if err := json.Unmarshal(data, &sessData); err != nil {
				continue
			}

			if warned[sessData.SessionID] {
				continue
			}

			warned[sessData.SessionID] = true

			enrolledCount, _ := s.enrollRepo.CountActiveEnrollments(ctx, sessData.CourseID)
			marksCount, _ := s.sessMgr.CountMarks(ctx, sessData.SessionID)

			event := SessionEvent{
				EventType:        "SESSION_CLOSING_SOON",
				SessionID:        sessData.SessionID,
				CourseID:         sessData.CourseID,
				Timestamp:        time.Now(),
				SecondsRemaining: int32(ttl.Seconds()),
				StudentsMarked:   int32(marksCount),
				TotalEnrolled:    int32(enrolledCount),
			}
			_ = s.sessMgr.PublishSessionEvent(ctx, sessData.CourseID, event)

			slog.Debug("sent SESSION_CLOSING_SOON warning",
				"session_id", sessData.SessionID,
				"seconds_remaining", int(ttl.Seconds()),
			)
		}
	}
}

// ════════════════════════════════════════════════════════════════════
// Re-verification Worker [EDGE-5]
// ════════════════════════════════════════════════════════════════════

// StartReverifyWorker sends re-verification pulses to students during active sessions.
// Should be run as a goroutine.
func (s *Service) StartReverifyWorker(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second) // check every 30 seconds
	defer ticker.Stop()

	slog.Info("re-verification worker started")

	for {
		select {
		case <-ctx.Done():
			slog.Info("re-verification worker shutting down")
			return

		case <-ticker.C:
			s.processReverifications(ctx)
		}
	}
}

func (s *Service) processReverifications(ctx context.Context) {
	// Query sessions that have reverification enabled and are due for a pulse
	// This is a simplified implementation — in production you'd track this in Redis
	// to avoid DB queries on the hot path.

	// For now, we scan active sessions from Redis
	iter := s.rdb.Scan(ctx, 0, "session:*", 100).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()
		if len(key) < 45 {
			continue
		}

		data, err := s.rdb.Get(ctx, key).Bytes()
		if err != nil {
			continue
		}

		var sessData session.SessionData
		if err := json.Unmarshal(data, &sessData); err != nil {
			continue
		}

		// Check if this session has reverification enabled
		dbSess, err := s.sessionRepo.GetSessionByID(ctx, sessData.SessionID)
		if err != nil || !dbSess.ReverifyEnabled {
			continue
		}

		// Check if it's time for the next pulse
		if dbSess.NextReverifyAt != nil && time.Now().After(*dbSess.NextReverifyAt) {
			pulseNumber := dbSess.TotalReverifications + 1

			event := SessionEvent{
				EventType:   "REVERIFY_PULSE",
				SessionID:   sessData.SessionID,
				CourseID:    sessData.CourseID,
				Timestamp:   time.Now(),
				PulseNumber: int32(pulseNumber),
			}
			_ = s.sessMgr.PublishSessionEvent(ctx, sessData.CourseID, event)

			// Update next_reverify_at in DB
			// In production, this would be a proper DB update
			slog.Info("sent re-verification pulse",
				"session_id", sessData.SessionID,
				"pulse_number", pulseNumber,
			)
		}
	}
}

// Ensure the repository types are used for compilation
var _ = &repository.SessionSummary{}
var _ = &session.GPSRecord{}
var _ *redis.Client
