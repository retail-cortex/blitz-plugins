package commands

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/auth"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
	"golang.org/x/oauth2"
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

func TestSuggestTagsCreateLabels(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fc := &fakeClient{
		messages: []gmailapi.Message{
			{
				ID:      "m1",
				From:    "billing@acme.io",
				Subject: "Acme invoice #42",
			},
		},
	}
	d := newTestDeps(t, false, fc)
	d.Config.ParsedRules = []config.TagRule{
		{Label: "Billing", Terms: []string{"invoice"}},
	}

	env, err := Dispatch(ctx, d, "suggest-tags", []string{"--id", "m1", "--apply", "--create-labels"})
	if err != nil {
		t.Fatalf("suggest-tags --apply --create-labels error = %v", err)
	}
	foundBilling := false
	for _, lbl := range fc.labels {
		if lbl.Name == "Billing" && lbl.ID == "lbl-billing" {
			foundBilling = true
		}
	}
	if !foundBilling {
		t.Fatalf("expected Billing label created, got %+v", fc.labels)
	}
	foundApplied := false
	for _, id := range fc.applied["m1"] {
		if id == "lbl-billing" {
			foundApplied = true
		}
	}
	if !foundApplied {
		t.Fatalf("expected lbl-billing applied, got %+v", fc.applied)
	}
	if !strings.Contains(env.Message, "Applied labels to 1 messages") {
		t.Fatalf("unexpected message: %s", env.Message)
	}
}

func TestAuthCommands(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("login succeeds with mock authenticator and oauth config", func(t *testing.T) {
		t.Parallel()
		tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "acc-123",
				"refresh_token": "ref-123",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		}))
		defer tokenSrv.Close()

		store := auth.NewFileTokenStore(t.TempDir())
		a := auth.NewAuthenticator(store)
		a.HTTP = tokenSrv.Client()
		a.Opener = func(authURL string) error {
			u, err := url.Parse(authURL)
			if err != nil {
				return err
			}
			cb := u.Query().Get("redirect_uri") + "?code=testcode&state=" + url.QueryEscape(u.Query().Get("state"))
			go func() {
				resp, err := http.Get(cb) //nolint:noctx
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
			return nil
		}

		d := newTestDeps(t, false, &fakeClient{})
		d.AuthenticatorFactory = func() (*auth.Authenticator, error) { return a, nil }
		d.OAuthConfigLoader = func(_ string, readonly bool) (*oauth2.Config, error) {
			scope := auth.ScopeModify
			if readonly {
				scope = auth.ScopeReadonly
			}
			return &oauth2.Config{
				ClientID:     "cid",
				ClientSecret: "csecret",
				Scopes:       []string{scope},
				Endpoint:     oauth2.Endpoint{AuthURL: tokenSrv.URL + "/auth", TokenURL: tokenSrv.URL + "/token"},
			}, nil
		}

		env, err := Dispatch(ctx, d, "login", []string{"--account", "work", "--readonly"})
		if err != nil {
			t.Fatalf("login error = %v", err)
		}
		if !strings.Contains(env.Message, "work") || !strings.Contains(env.Message, auth.ScopeReadonly) {
			t.Fatalf("unexpected login message: %s", env.Message)
		}
		tok, err := store.Load("work")
		if err != nil || tok.AccessToken != "acc-123" {
			t.Fatalf("expected persisted token, got tok=%+v err=%v", tok, err)
		}
	})

	t.Run("logout without revoke removes local token", func(t *testing.T) {
		t.Parallel()
		store := auth.NewFileTokenStore(t.TempDir())
		if err := store.Save("default", &oauth2.Token{AccessToken: "tok-1"}); err != nil {
			t.Fatalf("seed token: %v", err)
		}
		a := auth.NewAuthenticator(store)
		d := newTestDeps(t, false, &fakeClient{})
		d.AuthenticatorFactory = func() (*auth.Authenticator, error) { return a, nil }

		env, err := Dispatch(ctx, d, "logout", nil)
		if err != nil {
			t.Fatalf("logout error = %v", err)
		}
		if !strings.Contains(env.Message, "Removed local OAuth token") {
			t.Fatalf("unexpected logout message: %s", env.Message)
		}
	})

	t.Run("logout with --revoke revokes and removes token", func(t *testing.T) {
		t.Parallel()
		revoked := false
		revokeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			revoked = true
			w.WriteHeader(http.StatusOK)
		}))
		defer revokeSrv.Close()

		store := auth.NewFileTokenStore(t.TempDir())
		if err := store.Save("default", &oauth2.Token{AccessToken: "tok-1", RefreshToken: "ref-1"}); err != nil {
			t.Fatalf("seed token: %v", err)
		}
		a := auth.NewAuthenticator(store)
		a.HTTP = revokeSrv.Client()
		a.RevokeURL = revokeSrv.URL
		d := newTestDeps(t, false, &fakeClient{})
		d.AuthenticatorFactory = func() (*auth.Authenticator, error) { return a, nil }

		env, err := Dispatch(ctx, d, "logout", []string{"--revoke"})
		if err != nil {
			t.Fatalf("logout --revoke error = %v", err)
		}
		if !revoked {
			t.Fatalf("expected revoke endpoint to be called")
		}
		if !strings.Contains(env.Message, "Revoked and removed") {
			t.Fatalf("unexpected logout message: %s", env.Message)
		}
	})

	t.Run("status reports authenticated profile", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{
			profile: gmailapi.Profile{EmailAddress: "me@example.com", MessagesTotal: 100, ThreadsTotal: 50},
		}
		d := newTestDeps(t, true, fc)

		env, err := Dispatch(ctx, d, "status", nil)
		if err != nil {
			t.Fatalf("status error = %v", err)
		}
		if !strings.Contains(env.Message, "me@example.com") || !strings.Contains(env.Message, "100") {
			t.Fatalf("unexpected status message: %s", env.Message)
		}
	})
}

func TestDraftCommand(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fc := &fakeClient{}
	d := newTestDeps(t, false, fc)

	if _, err := Dispatch(ctx, d, "draft", []string{"--to", "a@b.com"}); err == nil {
		t.Fatalf("expected missing --subject error")
	}
	if _, err := Dispatch(ctx, d, "draft", []string{"--subject", "Hi"}); err == nil {
		t.Fatalf("expected missing --to error")
	}

	env, err := Dispatch(ctx, d, "draft", []string{"--to", "a@b.com", "--cc", "c@d.com", "--subject", "Hello", "--body", "World"})
	if err != nil {
		t.Fatalf("draft error = %v", err)
	}
	if len(fc.drafts) != 1 || fc.drafts[0].To != "a@b.com" || fc.drafts[0].Cc != "c@d.com" {
		t.Fatalf("unexpected drafts: %+v", fc.drafts)
	}
	if !strings.Contains(env.Message, "Created draft") {
		t.Fatalf("unexpected draft message: %s", env.Message)
	}
}

func TestReadListSearchAndLabelsCommands(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fc := &fakeClient{
		labels: []gmailapi.Label{
			{ID: "INBOX", Name: "INBOX", Type: "system"},
			{ID: "lbl-work", Name: "Work", Type: "user"},
		},
		messages: []gmailapi.Message{
			{
				ID:       "m1",
				ThreadID: "t1",
				From:     "alice@example.com",
				To:       "me@example.com",
				Subject:  "Quarterly Sync",
				Snippet:  "Let us meet",
				BodyText: "Full body text",
				LabelIDs: []string{"INBOX", "UNREAD"},
			},
		},
	}
	d := newTestDeps(t, false, fc)

	t.Run("list markdown with query and label", func(t *testing.T) {
		t.Parallel()
		env, err := Dispatch(ctx, d, "list", []string{"--query", "sync", "--label", "Work", "--format", "markdown"})
		if err != nil {
			t.Fatalf("list markdown error = %v", err)
		}
		if !strings.Contains(env.Message, "Quarterly Sync") || !strings.Contains(env.Message, "[UNREAD]") {
			t.Fatalf("unexpected list markdown:\n%s", env.Message)
		}
	})

	t.Run("list json", func(t *testing.T) {
		t.Parallel()
		env, err := Dispatch(ctx, d, "list", []string{"--format", "json"})
		if err != nil {
			t.Fatalf("list json error = %v", err)
		}
		var msgs []gmailapi.Message
		if err := json.Unmarshal([]byte(env.Message), &msgs); err != nil {
			t.Fatalf("invalid json output: %v", err)
		}
		if len(msgs) != 1 || msgs[0].ID != "m1" {
			t.Fatalf("unexpected json messages: %+v", msgs)
		}
	})

	t.Run("search markdown and json", func(t *testing.T) {
		t.Parallel()
		envMD, err := Dispatch(ctx, d, "search", []string{"quarterly"})
		if err != nil || !strings.Contains(envMD.Message, "Quarterly Sync") {
			t.Fatalf("search markdown = %q, err=%v", envMD.Message, err)
		}
		envJSON, err := Dispatch(ctx, d, "search", []string{"--format", "json", "quarterly"})
		if err != nil || !strings.Contains(envJSON.Message, `"id": "m1"`) {
			t.Fatalf("search json = %q, err=%v", envJSON.Message, err)
		}
	})

	t.Run("read single and thread in markdown and json", func(t *testing.T) {
		t.Parallel()
		envMsg, err := Dispatch(ctx, d, "read", []string{"--id", "m1"})
		if err != nil || !strings.Contains(envMsg.Message, "Full body text") {
			t.Fatalf("read markdown = %q, err=%v", envMsg.Message, err)
		}
		envMsgJSON, err := Dispatch(ctx, d, "read", []string{"--id", "m1", "--format", "json"})
		if err != nil || !strings.Contains(envMsgJSON.Message, `"bodyText": "Full body text"`) {
			t.Fatalf("read json = %q, err=%v", envMsgJSON.Message, err)
		}
		envTh, err := Dispatch(ctx, d, "read", []string{"--id", "t1", "--thread"})
		if err != nil || !strings.Contains(envTh.Message, "# Thread `t1`") {
			t.Fatalf("read --thread markdown = %q, err=%v", envTh.Message, err)
		}
		envThJSON, err := Dispatch(ctx, d, "read", []string{"--id", "t1", "--thread", "--format", "json"})
		if err != nil || !strings.Contains(envThJSON.Message, `"id": "t1"`) {
			t.Fatalf("read --thread json = %q, err=%v", envThJSON.Message, err)
		}
	})

	t.Run("labels markdown and json", func(t *testing.T) {
		t.Parallel()
		envMD, err := Dispatch(ctx, d, "labels", nil)
		if err != nil || !strings.Contains(envMD.Message, "Work") {
			t.Fatalf("labels markdown = %q, err=%v", envMD.Message, err)
		}
		envJSON, err := Dispatch(ctx, d, "labels", []string{"--format", "json"})
		if err != nil || !strings.Contains(envJSON.Message, `"id": "lbl-work"`) {
			t.Fatalf("labels json = %q, err=%v", envJSON.Message, err)
		}
	})
}

func TestApplyLabelCommand(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("existing label", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{labels: []gmailapi.Label{{ID: "lbl-work", Name: "Work", Type: "user"}}}
		d := newTestDeps(t, false, fc)

		if _, err := Dispatch(ctx, d, "apply-label", []string{"--id", "m1", "--label", "Work"}); err != nil {
			t.Fatalf("apply-label existing error = %v", err)
		}
		if len(fc.applied["m1"]) != 1 || fc.applied["m1"][0] != "lbl-work" {
			t.Fatalf("unexpected applied labels: %+v", fc.applied)
		}
	})

	t.Run("missing label without --create errors", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{}
		d := newTestDeps(t, false, fc)

		if _, err := Dispatch(ctx, d, "apply-label", []string{"--id", "m1", "--label", "Missing"}); err == nil {
			t.Fatalf("expected error for missing label without --create")
		}
	})

	t.Run("missing label with --create succeeds", func(t *testing.T) {
		t.Parallel()
		fc := &fakeClient{}
		d := newTestDeps(t, false, fc)

		if _, err := Dispatch(ctx, d, "apply-label", []string{"--id", "m1", "--label", "Created", "--create"}); err != nil {
			t.Fatalf("apply-label --create error = %v", err)
		}
		if len(fc.applied["m1"]) != 1 || fc.applied["m1"][0] != "lbl-created" {
			t.Fatalf("unexpected applied labels: %+v", fc.applied)
		}
	})
}

func TestReplyAll(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fc := &fakeClient{
		messages: []gmailapi.Message{
			{
				ID:       "m1",
				ThreadID: "t1",
				From:     "Alice <alice@example.com>",
				To:       "me@example.com",
				Cc:       "Bob <bob@example.com>",
				Subject:  "Sync",
			},
		},
	}
	d := newTestDeps(t, false, fc)

	if _, err := Dispatch(ctx, d, "reply", []string{"--id", "m1", "--body", "Noted", "--reply-all"}); err != nil {
		t.Fatalf("reply --reply-all error = %v", err)
	}
	if len(fc.drafts) != 1 || !strings.Contains(fc.drafts[0].Cc, "bob@example.com") {
		t.Fatalf("expected bob in Cc, got drafts=%+v", fc.drafts)
	}
}

func TestInvalidCommandArguments(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	d := newTestDeps(t, false, &fakeClient{})

	cases := []struct {
		name string
		cmd  string
		args []string
	}{
		{name: "unknown command", cmd: "bogus"},
		{name: "read missing --id", cmd: "read"},
		{name: "search missing query", cmd: "search"},
		{name: "list invalid format", cmd: "list", args: []string{"--format", "xml"}},
		{name: "labels invalid format", cmd: "labels", args: []string{"--format", "yaml"}},
		{name: "apply-label missing flags", cmd: "apply-label", args: []string{"--id", "m1"}},
		{name: "reply missing --body", cmd: "reply", args: []string{"--id", "m1"}},
		{name: "send-draft missing --id", cmd: "send-draft", args: []string{"--confirm"}},
		{name: "login invalid account", cmd: "login", args: []string{"--account", "../bad"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Dispatch(ctx, d, tc.cmd, tc.args); err == nil {
				t.Fatalf("expected error for %s %v", tc.cmd, tc.args)
			}
		})
	}
}

func TestSafeWorkspacePathSymlinkEscape(t *testing.T) {
	t.Parallel()

	ws := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(ws, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	if _, err := SafeWorkspacePath(ws, filepath.Join("escape", "pwned.md")); err == nil {
		t.Fatalf("expected symlink traversal rejection")
	}
}
