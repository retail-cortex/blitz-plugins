// Package summary parses date/time windows and builds structured Gmail digests.
package summary

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Window describes a half-open [Start, End) time interval in a target timezone.
type Window struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Label    string    `json:"label"`
	Timezone string    `json:"timezone"`
}

// Contains reports whether t falls within [w.Start, w.End).
func (w Window) Contains(t time.Time) bool {
	if t.IsZero() {
		return false
	}
	return !t.Before(w.Start) && t.Before(w.End)
}

// DayWindow computes a full calendar day window for "", "today", "yesterday", or "YYYY-MM-DD".
func DayWindow(dateStr string, loc *time.Location, now time.Time) (Window, error) {
	if loc == nil {
		loc = time.Local
	}
	localNow := now.In(loc)
	startOfToday := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	trimmed := strings.ToLower(strings.TrimSpace(dateStr))
	var start time.Time
	switch trimmed {
	case "", "today":
		start = startOfToday
	case "yesterday":
		start = startOfToday.AddDate(0, 0, -1)
	default:
		parsed, err := time.ParseInLocation("2006-01-02", trimmed, loc)
		if err != nil {
			return Window{}, fmt.Errorf("invalid date %q (use today, yesterday, or YYYY-MM-DD): %w", dateStr, err)
		}
		start = parsed
	}
	end := start.AddDate(0, 0, 1)
	return Window{
		Start:    start,
		End:      end,
		Label:    start.Format("2006-01-02"),
		Timezone: loc.String(),
	}, nil
}

// TimeWindow computes a window from either --last <duration> or --since/--until.
func TimeWindow(lastStr, sinceStr, untilStr string, loc *time.Location, now time.Time) (Window, error) {
	if loc == nil {
		loc = time.Local
	}
	localNow := now.In(loc)
	lastStr = strings.TrimSpace(lastStr)
	sinceStr = strings.TrimSpace(sinceStr)
	untilStr = strings.TrimSpace(untilStr)

	if lastStr != "" {
		dur, err := parseDurationWithDays(lastStr)
		if err != nil {
			return Window{}, fmt.Errorf("invalid --last duration %q: %w", lastStr, err)
		}
		if dur <= 0 {
			return Window{}, fmt.Errorf("--last duration must be positive")
		}
		start := localNow.Add(-dur)
		return Window{
			Start:    start,
			End:      localNow,
			Label:    "last " + lastStr,
			Timezone: loc.String(),
		}, nil
	}

	if sinceStr == "" {
		return Window{}, fmt.Errorf("provide either --last <duration> (e.g. 4h, 7d) or --since <timestamp>")
	}
	start, err := parseTimestamp(sinceStr, loc)
	if err != nil {
		return Window{}, fmt.Errorf("invalid --since timestamp %q: %w", sinceStr, err)
	}
	end := localNow
	if untilStr != "" {
		end, err = parseTimestamp(untilStr, loc)
		if err != nil {
			return Window{}, fmt.Errorf("invalid --until timestamp %q: %w", untilStr, err)
		}
	}
	if !end.After(start) {
		return Window{}, fmt.Errorf("time window end (%s) must be after start (%s)", end.Format(time.RFC3339), start.Format(time.RFC3339))
	}
	return Window{
		Start:    start,
		End:      end,
		Label:    fmt.Sprintf("%s to %s", start.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04")),
		Timezone: loc.String(),
	}, nil
}

// BuildGmailQuery builds a Gmail search query scoped to w using Unix timestamps.
func BuildGmailQuery(w Window, extraQuery, label string, includeSent bool) string {
	parts := []string{
		fmt.Sprintf("after:%d", w.Start.Unix()-1),
		fmt.Sprintf("before:%d", w.End.Unix()+1),
	}
	if !includeSent {
		parts = append(parts, "-in:sent")
	}
	if trimmed := strings.TrimSpace(label); trimmed != "" {
		parts = append(parts, fmt.Sprintf("label:%s", trimmed))
	}
	if trimmed := strings.TrimSpace(extraQuery); trimmed != "" {
		parts = append(parts, trimmed)
	}
	return strings.Join(parts, " ")
}

func parseDurationWithDays(s string) (time.Duration, error) {
	lower := strings.ToLower(strings.TrimSpace(s))
	if strings.HasSuffix(lower, "d") {
		numStr := strings.TrimSuffix(lower, "d")
		days, err := strconv.ParseFloat(numStr, 64)
		if err != nil {
			return 0, err
		}
		return time.Duration(days * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(lower)
}

func parseTimestamp(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(loc), nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", s, loc); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339, YYYY-MM-DD HH:MM, or YYYY-MM-DD")
}
