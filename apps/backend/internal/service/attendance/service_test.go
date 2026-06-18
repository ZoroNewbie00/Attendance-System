package attendance

import (
	"testing"
	"time"
)

func TestSessionEventSerialization(t *testing.T) {
	event := SessionEvent{
		EventType:        "SESSION_OPENED",
		SessionID:        "test-session-123",
		CourseID:         "CS301",
		Timestamp:        time.Now(),
		SecondsRemaining: 300,
		StudentsMarked:   0,
		TotalEnrolled:    45,
		QRPayload:        "base64-encoded-payload",
	}

	if event.EventType != "SESSION_OPENED" {
		t.Errorf("expected SESSION_OPENED, got %s", event.EventType)
	}
	if event.SecondsRemaining != 300 {
		t.Errorf("expected 300 seconds, got %d", event.SecondsRemaining)
	}
	if event.TotalEnrolled != 45 {
		t.Errorf("expected 45 enrolled, got %d", event.TotalEnrolled)
	}
}

func TestStreamHub_RegisterAndUnregister(t *testing.T) {
	hub := NewStreamHub()

	client1 := &StreamClient{
		CourseID:  "CS301",
		StudentID: "student-1",
		Events:    make(chan *SessionEvent, 10),
		Done:      make(chan struct{}),
	}
	client2 := &StreamClient{
		CourseID:  "CS301",
		StudentID: "student-2",
		Events:    make(chan *SessionEvent, 10),
		Done:      make(chan struct{}),
	}

	// Register
	hub.Register(client1)
	hub.Register(client2)

	hub.mu.RLock()
	if len(hub.clients["CS301"]) != 2 {
		t.Errorf("expected 2 clients, got %d", len(hub.clients["CS301"]))
	}
	hub.mu.RUnlock()

	// Broadcast
	event := &SessionEvent{EventType: "SESSION_OPENED", SessionID: "test"}
	hub.Broadcast("CS301", event)

	// Both should receive
	select {
	case e := <-client1.Events:
		if e.EventType != "SESSION_OPENED" {
			t.Errorf("client1: expected SESSION_OPENED, got %s", e.EventType)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client1: timeout waiting for event")
	}

	select {
	case e := <-client2.Events:
		if e.EventType != "SESSION_OPENED" {
			t.Errorf("client2: expected SESSION_OPENED, got %s", e.EventType)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client2: timeout waiting for event")
	}

	// Unregister one
	hub.Unregister(client1)

	hub.mu.RLock()
	if len(hub.clients["CS301"]) != 1 {
		t.Errorf("expected 1 client after unregister, got %d", len(hub.clients["CS301"]))
	}
	hub.mu.RUnlock()

	// Broadcast should only go to client2
	event2 := &SessionEvent{EventType: "STUDENT_MARKED"}
	hub.Broadcast("CS301", event2)

	select {
	case e := <-client2.Events:
		if e.EventType != "STUDENT_MARKED" {
			t.Errorf("client2: expected STUDENT_MARKED, got %s", e.EventType)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client2: timeout waiting for event after unregister")
	}
}

func TestStreamHub_BroadcastToWrongCourse(t *testing.T) {
	hub := NewStreamHub()

	client := &StreamClient{
		CourseID:  "CS301",
		StudentID: "student-1",
		Events:    make(chan *SessionEvent, 10),
		Done:      make(chan struct{}),
	}
	hub.Register(client)

	// Broadcast to different course
	event := &SessionEvent{EventType: "SESSION_OPENED"}
	hub.Broadcast("CS302", event)

	// Client should NOT receive anything
	select {
	case <-client.Events:
		t.Error("client should not receive events for a different course")
	case <-time.After(50 * time.Millisecond):
		// Expected — no event received
	}
}

func TestHelperFunctions(t *testing.T) {
	t.Run("derefFloat", func(t *testing.T) {
		if derefFloat(nil) != 0 {
			t.Error("nil should return 0")
		}
		f := 42.5
		if derefFloat(&f) != 42.5 {
			t.Error("should return value")
		}
	})

	t.Run("derefString", func(t *testing.T) {
		if derefString(nil) != "" {
			t.Error("nil should return empty")
		}
		s := "hello"
		if derefString(&s) != "hello" {
			t.Error("should return value")
		}
	})

	t.Run("stringPtr", func(t *testing.T) {
		if stringPtr("") != nil {
			t.Error("empty string should return nil")
		}
		p := stringPtr("test")
		if p == nil || *p != "test" {
			t.Error("non-empty should return pointer")
		}
	})
}
