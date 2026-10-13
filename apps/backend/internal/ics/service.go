// Package ics implements iCalendar (.ics) file parsing and Google Calendar
// webhook integration so faculty don't have to manually open sessions.
//
// Faculty can:
//  1. Upload a .ics timetable file → system parses recurring events → creates schedules
//  2. Link Google Calendar → system polls for new events each morning
//  3. Auto-open sessions 2 minutes before class time (configurable)
package ics

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
)

// CalendarEvent represents a single recurring class event from a .ics file.
type CalendarEvent struct {
	UID         string
	Summary     string    // "CS301 - Data Structures"
	Location    string    // "LH-204"
	StartTime   time.Time
	EndTime     time.Time
	RRule       string    // "FREQ=WEEKLY;BYDAY=MO,WE;UNTIL=20251130T000000Z"
	Description string
}

// ParsedSchedule is a schedule entry derived from a calendar event.
type ParsedSchedule struct {
	CourseCode  string    // extracted from Summary
	CourseName  string
	RoomLabel   string
	DayOfWeek   int       // 0=Sunday ... 6=Saturday
	StartTime   string    // "HH:MM"
	EndTime     string
	Until       *time.Time
}

// ParseICS parses an iCalendar (.ics) byte stream and returns calendar events.
// Supports VEVENT components with DTSTART, DTEND, RRULE, SUMMARY, LOCATION.
func ParseICS(r io.Reader) ([]CalendarEvent, error) {
	scanner := bufio.NewScanner(r)
	var events []CalendarEvent
	var current *CalendarEvent
	inEvent := false

	for scanner.Scan() {
		line := unfoldLine(scanner.Text())

		switch {
		case line == "BEGIN:VEVENT":
			inEvent = true
			current = &CalendarEvent{}

		case line == "END:VEVENT":
			if current != nil && current.Summary != "" {
				events = append(events, *current)
			}
			inEvent = false
			current = nil

		case inEvent && current != nil:
			parseEventLine(line, current)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading ics: %w", err)
	}

	slog.Info("ics: parsed calendar", "events", len(events))
	return events, nil
}

// ConvertToSchedules transforms parsed calendar events into schedule records.
// courseMapping maps a course code prefix (e.g. "CS301") to a course ID.
func ConvertToSchedules(events []CalendarEvent, courseMapping map[string]string, professorID string) []ParsedSchedule {
	var schedules []ParsedSchedule

	for _, evt := range events {
		courseCode := extractCourseCode(evt.Summary)
		if courseCode == "" {
			continue
		}
		if _, ok := courseMapping[courseCode]; !ok {
			slog.Warn("ics: no course mapping found", "code", courseCode, "summary", evt.Summary)
			continue
		}

		dow := int(evt.StartTime.Weekday())
		start := evt.StartTime.Format("15:04")
		end := evt.EndTime.Format("15:04")

		var untilPtr *time.Time
		if until, ok := parseUntil(evt.RRule); ok {
			untilPtr = &until
		}

		schedules = append(schedules, ParsedSchedule{
			CourseCode: courseCode,
			CourseName: cleanSummary(evt.Summary),
			RoomLabel:  evt.Location,
			DayOfWeek:  dow,
			StartTime:  start,
			EndTime:    end,
			Until:      untilPtr,
		})
	}

	return schedules
}

// ExtractBRuleDays parses RRULE and returns day-of-week numbers.
// e.g. "FREQ=WEEKLY;BYDAY=MO,WE,FR" → [1, 3, 5]
func ExtractRRuleDays(rrule string) []int {
	dayMap := map[string]int{
		"SU": 0, "MO": 1, "TU": 2, "WE": 3, "TH": 4, "FR": 5, "SA": 6,
	}

	var days []int
	for _, part := range strings.Split(rrule, ";") {
		if strings.HasPrefix(part, "BYDAY=") {
			bydays := strings.TrimPrefix(part, "BYDAY=")
			for _, d := range strings.Split(bydays, ",") {
				d = strings.TrimSpace(strings.ToUpper(d))
				// Remove numeric prefix like "1MO" → "MO"
				if len(d) > 2 {
					d = d[len(d)-2:]
				}
				if dow, ok := dayMap[d]; ok {
					days = append(days, dow)
				}
			}
		}
	}
	return days
}

// AutoOpenUpcomingSessions checks all schedules and auto-opens sessions
// for classes starting within the next `leadMinutes` minutes.
// Returns the IDs of sessions that were opened.
func AutoOpenUpcomingSessions(ctx context.Context, scheduleRepo interface {
	GetSchedulesStartingBetween(ctx context.Context, from, to time.Time) ([]ScheduleWindow, error)
}, openFn func(ctx context.Context, scheduleID, professorID string) error, leadMinutes int) ([]string, error) {
	now := time.Now()
	from := now.Add(time.Duration(leadMinutes-1) * time.Minute)
	to := now.Add(time.Duration(leadMinutes+1) * time.Minute)

	windows, err := scheduleRepo.GetSchedulesStartingBetween(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("ics auto-open: fetching schedules: %w", err)
	}

	var opened []string
	for _, w := range windows {
		if err := openFn(ctx, w.ScheduleID, w.ProfessorID); err != nil {
			slog.Warn("ics auto-open: failed to open session",
				"schedule_id", w.ScheduleID,
				"professor_id", w.ProfessorID,
				"error", err)
			continue
		}
		opened = append(opened, w.ScheduleID)
		slog.Info("ics auto-open: session opened",
			"schedule_id", w.ScheduleID,
			"course_code", w.CourseCode,
			"start_time", w.StartTime,
		)
	}
	return opened, nil
}

// ScheduleWindow is a resolved schedule about to start.
type ScheduleWindow struct {
	ScheduleID  string
	ProfessorID string
	CourseCode  string
	StartTime   time.Time
}

// StartAutoOpenWorker runs the auto-session-open ticker every minute.
func StartAutoOpenWorker(ctx context.Context, scheduleRepo interface {
	GetSchedulesStartingBetween(ctx context.Context, from, to time.Time) ([]ScheduleWindow, error)
}, openFn func(ctx context.Context, scheduleID, professorID string) error, leadMinutes int) {
	slog.Info("ics auto-open worker started", "lead_minutes", leadMinutes)
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("ics auto-open worker stopping")
			return
		case <-ticker.C:
			opened, err := AutoOpenUpcomingSessions(ctx, scheduleRepo, openFn, leadMinutes)
			if err != nil {
				slog.Error("ics auto-open tick failed", "error", err)
			} else if len(opened) > 0 {
				slog.Info("ics auto-open: sessions opened this tick", "count", len(opened))
			}
		}
	}
}

// ── ICS parsing helpers ───────────────────────────────────────────

// unfoldLine handles iCalendar line folding (continuation lines start with a space/tab).
func unfoldLine(line string) string {
	if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
		return strings.TrimLeft(line, " \t")
	}
	return line
}

func parseEventLine(line string, evt *CalendarEvent) {
	sep := strings.Index(line, ":")
	if sep < 0 {
		return
	}
	prop := line[:sep]
	value := line[sep+1:]

	// Strip property parameters (e.g. "DTSTART;TZID=Asia/Kolkata")
	propName := strings.SplitN(prop, ";", 2)[0]
	params := ""
	if idx := strings.Index(prop, ";"); idx >= 0 {
		params = prop[idx+1:]
	}

	switch propName {
	case "UID":
		evt.UID = value
	case "SUMMARY":
		evt.Summary = unescapeICS(value)
	case "LOCATION":
		evt.Location = unescapeICS(value)
	case "DESCRIPTION":
		evt.Description = unescapeICS(value)
	case "DTSTART":
		evt.StartTime = parseDateTime(value, params)
	case "DTEND":
		evt.EndTime = parseDateTime(value, params)
	case "RRULE":
		evt.RRule = value
	}
}

func parseDateTime(value, params string) time.Time {
	// Extract TZID from params
	var loc *time.Location = time.UTC
	for _, p := range strings.Split(params, ";") {
		if strings.HasPrefix(p, "TZID=") {
			tzid := strings.TrimPrefix(p, "TZID=")
			if l, err := time.LoadLocation(tzid); err == nil {
				loc = l
			}
		}
	}

	formats := []string{
		"20060102T150405Z",
		"20060102T150405",
		"20060102",
	}
	for _, f := range formats {
		if t, err := time.ParseInLocation(f, value, loc); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseUntil(rrule string) (time.Time, bool) {
	for _, part := range strings.Split(rrule, ";") {
		if strings.HasPrefix(part, "UNTIL=") {
			v := strings.TrimPrefix(part, "UNTIL=")
			formats := []string{"20060102T150405Z", "20060102T150405", "20060102"}
			for _, f := range formats {
				if t, err := time.Parse(f, v); err == nil {
					return t, true
				}
			}
		}
	}
	return time.Time{}, false
}

func extractCourseCode(summary string) string {
	// "CS301 - Data Structures" → "CS301"
	parts := strings.Fields(summary)
	if len(parts) == 0 {
		return ""
	}
	code := parts[0]
	// Must be alphanumeric and at least 3 chars
	if len(code) < 3 || !utf8.ValidString(code) {
		return ""
	}
	return strings.ToUpper(strings.TrimRight(code, ":-"))
}

func cleanSummary(summary string) string {
	// Remove course code prefix: "CS301 - Data Structures" → "Data Structures"
	parts := strings.SplitN(summary, " - ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[1])
	}
	parts = strings.SplitN(summary, " ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[1])
	}
	return summary
}

func unescapeICS(s string) string {
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, `\,`, ",")
	s = strings.ReplaceAll(s, `\;`, ";")
	s = strings.ReplaceAll(s, `\\`, "\\")
	return s
}
