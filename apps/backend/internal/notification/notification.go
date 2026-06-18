// Package notification handles Web Push notifications (VAPID) and
// in-app notification delivery.
package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/redis/go-redis/v9"
	webpush "github.com/SherClockHolmes/webpush-go"
)

// Service handles push notification delivery.
type Service struct {
	rdb            *redis.Client
	vapidPublicKey  string
	vapidPrivateKey string
	vapidSubject    string
}

// NewService creates a new notification service.
func NewService(rdb *redis.Client, vapidPublic, vapidPrivate, vapidSubject string) *Service {
	return &Service{
		rdb:            rdb,
		vapidPublicKey:  vapidPublic,
		vapidPrivateKey: vapidPrivate,
		vapidSubject:    vapidSubject,
	}
}

// PushPayload is the notification body sent to the browser.
type PushPayload struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	Icon    string `json:"icon,omitempty"`
	URL     string `json:"url,omitempty"`
	Tag     string `json:"tag,omitempty"`
	Actions []struct {
		Action string `json:"action"`
		Title  string `json:"title"`
	} `json:"actions,omitempty"`
}

// SendToUser sends a push notification to a specific user.
func (s *Service) SendToUser(ctx context.Context, userID string, payload *PushPayload) error {
	if s.vapidPublicKey == "" || s.vapidPrivateKey == "" {
		slog.Debug("VAPID keys not configured, skipping push notification")
		return nil
	}

	// Get stored subscription from Redis
	key := fmt.Sprintf("push:subscription:%s", userID)
	subData, err := s.rdb.Get(ctx, key).Result()
	if err != nil {
		if err == redis.Nil {
			slog.Debug("no push subscription found", "user_id", userID)
			return nil // student hasn't subscribed — not an error
		}
		return fmt.Errorf("fetching subscription: %w", err)
	}

	var subscription webpush.Subscription
	if err := json.Unmarshal([]byte(subData), &subscription); err != nil {
		return fmt.Errorf("parsing subscription: %w", err)
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshalling payload: %w", err)
	}

	resp, err := webpush.SendNotification(payloadJSON, &subscription, &webpush.Options{
		VAPIDPublicKey:  s.vapidPublicKey,
		VAPIDPrivateKey: s.vapidPrivateKey,
		Subscriber:      s.vapidSubject,
		TTL:             60,
	})
	if err != nil {
		slog.Warn("push notification failed", "user_id", userID, "error", err)
		return fmt.Errorf("sending push: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 410 { // Gone — subscription expired
		_ = s.rdb.Del(ctx, key).Err()
		slog.Info("push subscription expired, removed", "user_id", userID)
	}

	slog.Debug("push notification sent", "user_id", userID, "status", resp.StatusCode)
	return nil
}

// NotifySessionOpened sends a push notification to all enrolled students.
func (s *Service) NotifySessionOpened(ctx context.Context, studentIDs []string, courseName string, sessionID string, windowSeconds int) {
	payload := &PushPayload{
		Title: "📍 Attendance Open",
		Body:  fmt.Sprintf("%s — Mark your attendance now! Window: %ds", courseName, windowSeconds),
		Icon:  "/icons/icon-192.png",
		URL:   fmt.Sprintf("/attend/%s", sessionID),
		Tag:   sessionID,
	}

	for _, studentID := range studentIDs {
		go func(id string) {
			if err := s.SendToUser(ctx, id, payload); err != nil {
				slog.Debug("failed to notify student", "student_id", id, "error", err)
			}
		}(studentID)
	}
}

// NotifyShortageWarning sends attendance shortage warnings.
func (s *Service) NotifyShortageWarning(ctx context.Context, studentID, courseName string, currentPct float64, sessionsNeeded int) {
	payload := &PushPayload{
		Title: "⚠️ Attendance Shortage",
		Body:  fmt.Sprintf("%s: %.1f%% — you need %d more classes to reach 75%%", courseName, currentPct, sessionsNeeded),
		Icon:  "/icons/icon-192.png",
		URL:   "/courses",
		Tag:   "shortage-" + courseName,
	}
	_ = s.SendToUser(ctx, studentID, payload)
}
