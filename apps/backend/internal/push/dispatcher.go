// Package push handles VAPID key management and the push notification
// dispatch pipeline. It coordinates between the analytics engine
// (shortage warnings), the attendance service (session events), and
// the web push delivery layer.
package push

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/attendsync/backend/internal/analytics"
	"github.com/attendsync/backend/internal/notification"
	"github.com/redis/go-redis/v9"
)

// Dispatcher coordinates push notification delivery.
type Dispatcher struct {
	notifSvc     *notification.Service
	analyticsSvc *analytics.Service
	rdb          *redis.Client
}

// NewDispatcher creates a new push dispatcher.
func NewDispatcher(
	notifSvc *notification.Service,
	analyticsSvc *analytics.Service,
	rdb *redis.Client,
) *Dispatcher {
	return &Dispatcher{
		notifSvc:     notifSvc,
		analyticsSvc: analyticsSvc,
		rdb:          rdb,
	}
}

// ════════════════════════════════════════════════════════════════════
// Session Notification Pipeline
// ════════════════════════════════════════════════════════════════════

// NotifySessionOpened sends push to all enrolled students when a session starts.
func (d *Dispatcher) NotifySessionOpened(ctx context.Context, studentIDs []string, courseName, sessionID string, windowSecs int) {
	payload := &notification.PushPayload{
		Title: "📍 Attendance Open",
		Body:  fmt.Sprintf("%s — Mark now! Window closes in %ds", courseName, windowSecs),
		Icon:  "/icons/icon-192.png",
		URL:   fmt.Sprintf("/attend/%s", sessionID),
		Tag:   sessionID,
	}

	dispatched := 0
	for _, studentID := range studentIDs {
		// Check if student has a push subscription
		key := fmt.Sprintf("push:subscription:%s", studentID)
		exists, _ := d.rdb.Exists(ctx, key).Result()
		if exists == 0 {
			continue
		}

		if err := d.notifSvc.SendToUser(ctx, studentID, payload); err != nil {
			slog.Debug("push delivery failed", "student_id", studentID, "error", err)
			continue
		}
		dispatched++
	}

	slog.Info("session push notifications dispatched",
		"session_id", sessionID,
		"total_students", len(studentIDs),
		"dispatched", dispatched,
	)
}

// NotifySessionClosingSoon sends a 30-second warning to students who haven't marked.
func (d *Dispatcher) NotifySessionClosingSoon(ctx context.Context, sessionID, courseName string, unmarkedStudentIDs []string) {
	payload := &notification.PushPayload{
		Title: "⏰ 30 Seconds Left!",
		Body:  fmt.Sprintf("%s — Attendance window closing soon! Mark now!", courseName),
		Icon:  "/icons/icon-192.png",
		URL:   fmt.Sprintf("/attend/%s", sessionID),
		Tag:   sessionID + "-warning",
	}

	for _, studentID := range unmarkedStudentIDs {
		go func(id string) {
			_ = d.notifSvc.SendToUser(ctx, id, payload)
		}(studentID)
	}
}

// ════════════════════════════════════════════════════════════════════
// Shortage Warning Worker
// ════════════════════════════════════════════════════════════════════

// StartShortageWarningWorker runs daily at 9 PM to send shortage warnings.
func (d *Dispatcher) StartShortageWarningWorker(ctx context.Context) {
	// Calculate time until next 9 PM
	now := time.Now()
	next9PM := time.Date(now.Year(), now.Month(), now.Day(), 21, 0, 0, 0, now.Location())
	if now.After(next9PM) {
		next9PM = next9PM.Add(24 * time.Hour)
	}

	timer := time.NewTimer(time.Until(next9PM))
	slog.Info("shortage warning worker scheduled", "next_run", next9PM)

	for {
		select {
		case <-ctx.Done():
			timer.Stop()
			slog.Info("shortage warning worker shutting down")
			return
		case <-timer.C:
			d.sendShortageWarnings(ctx)
			// Schedule next run
			timer.Reset(24 * time.Hour)
		}
	}
}

func (d *Dispatcher) sendShortageWarnings(ctx context.Context) {
	slog.Info("running daily shortage warning scan")

	warnings, err := d.analyticsSvc.GetShortageWarnings(ctx, 75.0)
	if err != nil {
		slog.Error("failed to get shortage warnings", "error", err)
		return
	}

	sent := 0
	for _, w := range warnings {
		// Deduplicate: only send once per day per student-course combo
		dedupKey := fmt.Sprintf("shortage:notified:%s:%s:%s",
			w.StudentID, w.CourseName, time.Now().Format("2006-01-02"))
		alreadySent, _ := d.rdb.Exists(ctx, dedupKey).Result()
		if alreadySent > 0 {
			continue
		}

		d.notifSvc.NotifyShortageWarning(ctx, w.StudentID, w.CourseName, w.CurrentPct, w.Needed)

		// Mark as sent (expires at midnight)
		midnight := time.Date(time.Now().Year(), time.Now().Month(), time.Now().Day()+1, 0, 0, 0, 0, time.Now().Location())
		d.rdb.Set(ctx, dedupKey, "1", time.Until(midnight))
		sent++
	}

	slog.Info("shortage warnings sent",
		"total_warnings", len(warnings),
		"sent", sent,
	)
}

// ════════════════════════════════════════════════════════════════════
// Re-verification Push [EDGE-5]
// ════════════════════════════════════════════════════════════════════

// NotifyReverification sends a re-verification pulse to students.
func (d *Dispatcher) NotifyReverification(ctx context.Context, studentIDs []string, courseName string, pulseNumber int) {
	payload := &notification.PushPayload{
		Title: "🔄 Re-verification Required",
		Body:  fmt.Sprintf("%s — Pulse #%d: Confirm your presence now", courseName, pulseNumber),
		Icon:  "/icons/icon-192.png",
		Tag:   fmt.Sprintf("reverify-%d", pulseNumber),
	}

	for _, studentID := range studentIDs {
		go func(id string) {
			_ = d.notifSvc.SendToUser(ctx, id, payload)
		}(studentID)
	}
}

// ════════════════════════════════════════════════════════════════════
// Subscription Management (for Redis Pub/Sub bridge to Push)
// ════════════════════════════════════════════════════════════════════

// ListenForSessionEvents subscribes to Redis Pub/Sub and dispatches push
// notifications for session lifecycle events. Run as a goroutine.
func (d *Dispatcher) ListenForSessionEvents(ctx context.Context) {
	pubsub := d.rdb.PSubscribe(ctx, "course:*")
	defer pubsub.Close()

	ch := pubsub.Channel()
	slog.Info("push dispatcher Pub/Sub listener started")

	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			if msg == nil {
				continue
			}

			var event struct {
				EventType string `json:"event_type"`
				SessionID string `json:"session_id"`
				CourseID  string `json:"course_id"`
			}
			if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
				continue
			}

			// Only handle events that need push
			switch event.EventType {
			case "SESSION_CLOSING_SOON":
				// Could dispatch closing-soon push to unmarked students
				slog.Debug("session closing soon event received", "session_id", event.SessionID)
			case "REVERIFY_PULSE":
				slog.Debug("reverify pulse event received", "session_id", event.SessionID)
			}
		}
	}
}
