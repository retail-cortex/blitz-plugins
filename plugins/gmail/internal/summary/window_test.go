package summary

import (
	"strings"
	"testing"
	"time"
)

func TestDayWindow(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 15, 14, 30, 0, 0, time.UTC)
	tests := []struct {
		name      string
		dateStr   string
		wantLabel string
		wantErr   bool
	}{
		{"empty defaults to today", "", "2026-04-15", false},
		{"today", "today", "2026-04-15", false},
		{"yesterday", "yesterday", "2026-04-14", false},
		{"explicit date", "2026-04-01", "2026-04-01", false},
		{"invalid date", "04/01/2026", "", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, err := DayWindow(tc.dateStr, time.UTC, now)
			if (err != nil) != tc.wantErr {
				t.Fatalf("DayWindow(%q) err=%v, wantErr=%v", tc.dateStr, err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if w.Label != tc.wantLabel {
				t.Fatalf("Label=%q, want %q", w.Label, tc.wantLabel)
			}
			if w.End.Sub(w.Start) != 24*time.Hour {
				t.Fatalf("expected 24h window, got %v", w.End.Sub(w.Start))
			}
		})
	}
}

func TestTimeWindowAndQuery(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 15, 14, 30, 0, 0, time.UTC)
	w, err := TimeWindow("4h", "", "", time.UTC, now)
	if err != nil {
		t.Fatalf("TimeWindow(4h) error = %v", err)
	}
	if w.End.Sub(w.Start) != 4*time.Hour {
		t.Fatalf("expected 4h window, got %v", w.End.Sub(w.Start))
	}

	wDays, err := TimeWindow("7d", "", "", time.UTC, now)
	if err != nil {
		t.Fatalf("TimeWindow(7d) error = %v", err)
	}
	if wDays.End.Sub(wDays.Start) != 7*24*time.Hour {
		t.Fatalf("expected 7d window, got %v", wDays.End.Sub(wDays.Start))
	}

	q := BuildGmailQuery(w, "from:boss", "INBOX", false)
	if !strings.Contains(q, "after:") || !strings.Contains(q, "before:") || !strings.Contains(q, "-in:sent") || !strings.Contains(q, "label:INBOX") {
		t.Fatalf("unexpected query: %q", q)
	}

	if _, err := TimeWindow("", "", "", time.UTC, now); err == nil {
		t.Fatalf("expected error when neither --last nor --since provided")
	}
}
