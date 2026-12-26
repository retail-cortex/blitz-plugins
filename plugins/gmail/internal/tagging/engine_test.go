package tagging

import (
	"testing"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

func TestEngineSuggest(t *testing.T) {
	t.Parallel()

	existing := []gmailapi.Label{
		{ID: "lbl-clients", Name: "Clients", Type: "user"},
		{ID: "lbl-acme", Name: "Acme", Type: "user"},
		{ID: "SPAM", Name: "SPAM", Type: "system"},
	}
	rules := []config.TagRule{
		{Label: "VIP", Terms: []string{"@vip.example.com"}},
	}
	eng := NewEngine(rules, []string{"SPAM", "TRASH"})

	tests := []struct {
		name      string
		msg       gmailapi.Message
		wantFirst string
		wantNew   bool
	}{
		{
			name: "custom domain rule takes top priority",
			msg: gmailapi.Message{
				ID:      "m1",
				From:    "CEO <ceo@vip.example.com>",
				Subject: "Quick invoice?",
			},
			wantFirst: "VIP",
			wantNew:   true,
		},
		{
			name: "reuses existing user label",
			msg: gmailapi.Message{
				ID:      "m2",
				From:    "ops@acme.io",
				Subject: "Acme status update",
			},
			wantFirst: "Acme",
			wantNew:   false,
		},
		{
			name: "skips already applied existing label",
			msg: gmailapi.Message{
				ID:       "m3",
				From:     "ops@acme.io",
				Subject:  "Acme receipt for order",
				LabelIDs: []string{"lbl-acme"},
			},
			wantFirst: "Receipts-Finance",
			wantNew:   true,
		},
		{
			name: "detects newsletter from List-Unsubscribe header",
			msg: gmailapi.Message{
				ID:      "m4",
				From:    "news@example.org",
				Subject: "Weekly roundup",
				Headers: map[string]string{"list-unsubscribe": "<mailto:unsub@example.org>"},
			},
			wantFirst: "Newsletters",
			wantNew:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := eng.Suggest(tc.msg, existing)
			if len(got.Suggestions) == 0 {
				t.Fatalf("expected suggestions for %s, got none", tc.name)
			}
			first := got.Suggestions[0]
			if first.Label != tc.wantFirst || first.IsNew != tc.wantNew {
				t.Fatalf("first suggestion = %+v, want label=%q isNew=%v", first, tc.wantFirst, tc.wantNew)
			}
			if len(got.Suggestions) > defaultMaxSuggestions {
				t.Fatalf("got %d suggestions, want <= %d", len(got.Suggestions), defaultMaxSuggestions)
			}
		})
	}
}
