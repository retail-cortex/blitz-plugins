package summary

import (
	"strings"
	"testing"
	"time"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/tagging"
)

func TestBuildDigestAndRender(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	w := Window{Start: start, End: start.Add(24 * time.Hour), Label: "2026-04-15", Timezone: "UTC"}
	msgs := []gmailapi.Message{
		{
			ID:           "m1",
			ThreadID:     "t1",
			From:         "Alice <alice@example.com>",
			Subject:      "Can you review?",
			Snippet:      "Please check the doc",
			LabelIDs:     []string{"INBOX", "UNREAD"},
			InternalDate: start.Add(9 * time.Hour),
		},
		{
			ID:           "m2",
			ThreadID:     "t1",
			From:         "Bob <bob@example.com>",
			Subject:      "Can you review?",
			Snippet:      "Looks good to me",
			LabelIDs:     []string{"INBOX"},
			InternalDate: start.Add(14 * time.Hour),
		},
		{
			ID:           "outside",
			ThreadID:     "t-old",
			From:         "Old <old@example.com>",
			Subject:      "Yesterday",
			InternalDate: start.Add(-1 * time.Hour),
		},
	}
	labels := []gmailapi.Label{{ID: "INBOX", Name: "INBOX", Type: "system"}}
	tagger := tagging.NewEngine(nil, []string{"SPAM", "TRASH"})

	d := BuildDigest(w, msgs, labels, tagger, "period", false)
	if d.TotalMessages != 2 || d.TotalThreads != 1 || d.UnreadCount != 1 {
		t.Fatalf("unexpected counts: %+v", d)
	}
	if len(d.ActionItems) == 0 {
		t.Fatalf("expected action item for question subject")
	}

	md := RenderMarkdown(d)
	if !strings.Contains(md, "# Gmail Digest: 2026-04-15") || !strings.Contains(md, "Can you review?") {
		t.Fatalf("unexpected markdown:\n%s", md)
	}
	js, err := RenderJSON(d)
	if err != nil || !strings.Contains(js, `"totalMessages": 2`) {
		t.Fatalf("unexpected json (err=%v):\n%s", err, js)
	}
}
