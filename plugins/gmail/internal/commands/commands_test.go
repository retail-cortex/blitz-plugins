package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

type fakeClient struct {
	profile      gmailapi.Profile
	labels       []gmailapi.Label
	messages     []gmailapi.Message
	sentMessages []gmailapi.SendInput
	sentDrafts   []string
	drafts       []gmailapi.SendInput
	applied      map[string][]string
}

func (f *fakeClient) GetProfile(context.Context) (gmailapi.Profile, error) {
	return f.profile, nil
}

func (f *fakeClient) ListMessages(_ context.Context, _, _ string, maxResults int) (gmailapi.MessageListResult, error) {
	ids := make([]string, 0, len(f.messages))
	for _, m := range f.messages {
		ids = append(ids, m.ID)
		if maxResults > 0 && len(ids) >= maxResults {
			break
		}
	}
	return gmailapi.MessageListResult{IDs: ids}, nil
}

func (f *fakeClient) GetMessage(_ context.Context, id string) (gmailapi.Message, error) {
	for _, m := range f.messages {
		if m.ID == id {
			return m, nil
		}
	}
	return gmailapi.Message{ID: id, ThreadID: "t-" + id, From: "alice@example.com", Subject: "Hello"}, nil
}

func (f *fakeClient) GetMessagesBatch(ctx context.Context, ids []string) ([]gmailapi.Message, error) {
	out := make([]gmailapi.Message, 0, len(ids))
	for _, id := range ids {
		m, _ := f.GetMessage(ctx, id)
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeClient) GetThread(_ context.Context, id string) (gmailapi.Thread, error) {
	return gmailapi.Thread{ID: id, Messages: f.messages}, nil
}

func (f *fakeClient) ListLabels(context.Context) ([]gmailapi.Label, error) {
	return f.labels, nil
}

func (f *fakeClient) CreateLabel(_ context.Context, name string) (gmailapi.Label, error) {
	lbl := gmailapi.Label{ID: "lbl-" + strings.ToLower(name), Name: name, Type: "user"}
	f.labels = append(f.labels, lbl)
	return lbl, nil
}

func (f *fakeClient) ModifyMessageLabels(_ context.Context, id string, addIDs, _ []string) (gmailapi.Message, error) {
	if f.applied == nil {
		f.applied = make(map[string][]string)
	}
	f.applied[id] = append(f.applied[id], addIDs...)
	return gmailapi.Message{ID: id, LabelIDs: addIDs}, nil
}

func (f *fakeClient) CreateDraft(_ context.Context, in gmailapi.SendInput) (gmailapi.Draft, error) {
	f.drafts = append(f.drafts, in)
	return gmailapi.Draft{ID: "d-1", Message: gmailapi.Message{ID: "dm-1", ThreadID: in.ThreadID}}, nil
}

func (f *fakeClient) SendDraft(_ context.Context, draftID string) (gmailapi.Message, error) {
	f.sentDrafts = append(f.sentDrafts, draftID)
	return gmailapi.Message{ID: "sent-draft-1"}, nil
}

func (f *fakeClient) SendMessage(_ context.Context, in gmailapi.SendInput) (gmailapi.Message, error) {
	f.sentMessages = append(f.sentMessages, in)
	return gmailapi.Message{ID: "sent-msg-1", ThreadID: in.ThreadID}, nil
}

func newTestDeps(t *testing.T, allowDirectSend bool, fc *fakeClient) Deps {
	t.Helper()
	cfg := config.Defaults()
	cfg.AllowDirectSend = allowDirectSend
	cfg.Timezone = "UTC"
	return Deps{
		WorkspaceDir: t.TempDir(),
		Config:       cfg,
		Clock:        func() time.Time { return time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC) },
		ClientFactory: func(context.Context, string, string, bool) (gmailapi.Client, error) {
			return fc, nil
		},
	}
}

func TestReplyAndSendDraftSafetyGates(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	origMsg := gmailapi.Message{
		ID:           "m1",
		ThreadID:     "t1",
		From:         "Alice <alice@example.com>",
		Subject:      "Proposal",
		MessageIDHdr: "<m1@example.com>",
	}

	t.Run("reply defaults to threaded draft", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{messages: []gmailapi.Message{origMsg}}
		d := newTestDeps(t, false, fc)

		env, err := Dispatch(ctx, d, "reply", []string{"--id", "m1", "--body", "Sounds good"})
		if err != nil {
			t.Fatalf("Dispatch(reply) error = %v", err)
		}
		if len(fc.drafts) != 1 || len(fc.sentMessages) != 0 {
			t.Fatalf("expected 1 draft and 0 sends, got drafts=%d sends=%d", len(fc.drafts), len(fc.sentMessages))
		}
		if !strings.Contains(env.Message, "draft") {
			t.Fatalf("expected draft message, got %q", env.Message)
		}
	})

	t.Run("reply --send blocked without allow_direct_send", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{messages: []gmailapi.Message{origMsg}}
		d := newTestDeps(t, false, fc)

		_, err := Dispatch(ctx, d, "reply", []string{"--id", "m1", "--body", "Go", "--send"})
		if err == nil || !strings.Contains(err.Error(), "safety gate") {
			t.Fatalf("expected safety gate error, got %v", err)
		}
		if len(fc.sentMessages) != 0 {
			t.Fatalf("expected 0 sent messages")
		}
	})

	t.Run("reply --send succeeds when allow_direct_send=true", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{messages: []gmailapi.Message{origMsg}}
		d := newTestDeps(t, true, fc)

		_, err := Dispatch(ctx, d, "reply", []string{"--id", "m1", "--body", "Go", "--send"})
		if err != nil {
			t.Fatalf("Dispatch(reply --send) error = %v", err)
		}
		if len(fc.sentMessages) != 1 {
			t.Fatalf("expected 1 sent message, got %d", len(fc.sentMessages))
		}
	})

	t.Run("send-draft requires both --confirm and allow_direct_send", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{}

		if _, err := Dispatch(ctx, newTestDeps(t, true, fc), "send-draft", []string{"--id", "d1"}); err == nil {
			t.Fatalf("expected error without --confirm")
		}
		if _, err := Dispatch(ctx, newTestDeps(t, false, fc), "send-draft", []string{"--id", "d1", "--confirm"}); err == nil {
			t.Fatalf("expected error without allow_direct_send")
		}
		if _, err := Dispatch(ctx, newTestDeps(t, true, fc), "send-draft", []string{"--id", "d1", "--confirm"}); err != nil {
			t.Fatalf("expected success with both keys, got %v", err)
		}
		if len(fc.sentDrafts) != 1 || fc.sentDrafts[0] != "d1" {
			t.Fatalf("unexpected sentDrafts: %+v", fc.sentDrafts)
		}
	})
}

func TestSummarizeWritePathTraversalAndSuccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	fc := &fakeClient{
		labels: []gmailapi.Label{{ID: "INBOX", Name: "INBOX", Type: "system"}},
		messages: []gmailapi.Message{
			{
				ID:           "m1",
				ThreadID:     "t1",
				From:         "alice@example.com",
				Subject:      "Can we sync?",
				LabelIDs:     []string{"INBOX", "UNREAD"},
				InternalDate: now.Add(-2 * time.Hour),
			},
		},
	}
	d := newTestDeps(t, false, fc)

	if _, err := Dispatch(ctx, d, "summarize-day", []string{"--date", "today", "--write", "../outside.md"}); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	if _, err := Dispatch(ctx, d, "summarize-time", []string{"--last", "4h", "--write", "digests/recent.md"}); err != nil {
		t.Fatalf("summarize-time --write error = %v", err)
	}
	content, err := os.ReadFile(filepath.Join(d.WorkspaceDir, "digests", "recent.md"))
	if err != nil {
		t.Fatalf("expected written digest file, got error %v", err)
	}
	if !strings.Contains(string(content), "Can we sync?") {
		t.Fatalf("unexpected written digest content:\n%s", string(content))
	}
}

func TestSuggestTagsAndApply(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fc := &fakeClient{
		labels: []gmailapi.Label{{ID: "lbl-acme", Name: "Acme", Type: "user"}},
		messages: []gmailapi.Message{
			{
				ID:      "m1",
				From:    "billing@acme.io",
				Subject: "Acme invoice #42",
			},
		},
	}
	d := newTestDeps(t, false, fc)

	if _, err := Dispatch(ctx, d, "suggest-tags", []string{"--id", "m1"}); err != nil {
		t.Fatalf("suggest-tags dry-run error = %v", err)
	}
	if len(fc.applied) != 0 {
		t.Fatalf("dry-run should not apply labels, got %+v", fc.applied)
	}

	if _, err := Dispatch(ctx, d, "suggest-tags", []string{"--id", "m1", "--apply"}); err != nil {
		t.Fatalf("suggest-tags --apply error = %v", err)
	}
	if len(fc.applied["m1"]) != 1 || fc.applied["m1"][0] != "lbl-acme" {
		t.Fatalf("expected lbl-acme applied, got %+v", fc.applied)
	}
}
