package gmailapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPClientEndpointsAndRetry(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/users/me/profile":
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_ = json.NewEncoder(w).Encode(Profile{EmailAddress: "me@example.com", MessagesTotal: 42})
		case "/users/me/messages":
			if r.URL.Query().Get("pageToken") == "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"messages":      []map[string]string{{"id": "m1"}, {"id": "m2"}},
					"nextPageToken": "p2",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]string{{"id": "m3"}},
			})
		case "/users/me/messages/m1", "/users/me/messages/m2", "/users/me/messages/m3":
			id := strings.TrimPrefix(r.URL.Path, "/users/me/messages/")
			_ = json.NewEncoder(w).Encode(apiMessage{
				ID:       id,
				ThreadID: "t-" + id,
				Payload:  apiPart{Headers: []apiHeader{{Name: "Subject", Value: "Subj " + id}}},
			})
		case "/users/me/labels":
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(Label{ID: "lbl-new", Name: "Clients", Type: "user"})
				return
			}
			_ = json.NewEncoder(w).Encode(apiLabelsResponse{Labels: []Label{{ID: "INBOX", Name: "INBOX"}}})
		case "/users/me/drafts":
			_ = json.NewEncoder(w).Encode(apiDraft{ID: "d1", Message: apiMessage{ID: "dm1", ThreadID: "t1"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.Client(), srv.URL)
	c.sleep = func(time.Duration) {}
	ctx := context.Background()

	prof, err := c.GetProfile(ctx)
	if err != nil {
		t.Fatalf("GetProfile() error = %v", err)
	}
	if prof.EmailAddress != "me@example.com" || attempts.Load() != 2 {
		t.Fatalf("prof=%+v attempts=%d", prof, attempts.Load())
	}

	list, err := c.ListMessages(ctx, "in:inbox", "", 5)
	if err != nil {
		t.Fatalf("ListMessages() error = %v", err)
	}
	if len(list.IDs) != 3 || list.Truncated {
		t.Fatalf("unexpected list result: %+v", list)
	}

	msgs, err := c.GetMessagesBatch(ctx, list.IDs)
	if err != nil {
		t.Fatalf("GetMessagesBatch() error = %v", err)
	}
	if len(msgs) != 3 || msgs[0].ID != "m1" || msgs[1].ID != "m2" || msgs[2].ID != "m3" {
		t.Fatalf("batch order not preserved: %+v", msgs)
	}

	labels, err := c.ListLabels(ctx)
	if err != nil || len(labels) != 1 {
		t.Fatalf("ListLabels() = %+v, err=%v", labels, err)
	}

	created, err := c.CreateLabel(ctx, "Clients")
	if err != nil || created.ID != "lbl-new" {
		t.Fatalf("CreateLabel() = %+v, err=%v", created, err)
	}

	draft, err := c.CreateDraft(ctx, SendInput{To: "a@b.com", Subject: "Hi", Body: "Test", ThreadID: "t1"})
	if err != nil || draft.ID != "d1" {
		t.Fatalf("CreateDraft() = %+v, err=%v", draft, err)
	}
}

func TestHTTPClientThreadModifyAndSend(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users/me/threads/t1":
			_ = json.NewEncoder(w).Encode(apiThread{
				ID: "t1",
				Messages: []apiMessage{
					{ID: "m1", ThreadID: "t1", Payload: apiPart{Headers: []apiHeader{{Name: "Subject", Value: "Hello"}}}},
					{ID: "m2", ThreadID: "t1", Payload: apiPart{Headers: []apiHeader{{Name: "Subject", Value: "Re: Hello"}}}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users/me/messages/m1/modify":
			var body map[string][]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode modify body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(apiMessage{
				ID:       "m1",
				ThreadID: "t1",
				LabelIDs: body["addLabelIds"],
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users/me/drafts/send":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode send-draft body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(apiMessage{
				ID:       "sent-" + body["id"],
				ThreadID: "t1",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users/me/messages/send":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode send-message body: %v", err)
			}
			if body["raw"] == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(apiMessage{
				ID:       "sent-direct-1",
				ThreadID: body["threadId"],
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.Client(), srv.URL)
	c.sleep = func(time.Duration) {}
	ctx := context.Background()

	th, err := c.GetThread(ctx, "t1")
	if err != nil {
		t.Fatalf("GetThread() error = %v", err)
	}
	if th.ID != "t1" || len(th.Messages) != 2 || th.Messages[1].Subject != "Re: Hello" {
		t.Fatalf("unexpected thread: %+v", th)
	}

	mod, err := c.ModifyMessageLabels(ctx, "m1", []string{"lbl-a", "lbl-b"}, []string{"UNREAD"})
	if err != nil {
		t.Fatalf("ModifyMessageLabels() error = %v", err)
	}
	if !mod.HasLabel("lbl-a") || !mod.HasLabel("lbl-b") || mod.HasLabel("UNREAD") {
		t.Fatalf("unexpected labels after modify: %+v", mod.LabelIDs)
	}

	sentDraft, err := c.SendDraft(ctx, "d1")
	if err != nil {
		t.Fatalf("SendDraft() error = %v", err)
	}
	if sentDraft.ID != "sent-d1" {
		t.Fatalf("SendDraft() ID = %q, want sent-d1", sentDraft.ID)
	}

	sentMsg, err := c.SendMessage(ctx, SendInput{
		To:       "bob@example.com",
		Subject:  "Status",
		Body:     "All good",
		ThreadID: "t9",
	})
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	if sentMsg.ID != "sent-direct-1" || sentMsg.ThreadID != "t9" {
		t.Fatalf("SendMessage() = %+v", sentMsg)
	}
}

func TestMessageHasLabel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		labels []string
		query  string
		want   bool
	}{
		{name: "present", labels: []string{"INBOX", "UNREAD"}, query: "UNREAD", want: true},
		{name: "absent", labels: []string{"INBOX"}, query: "STARRED", want: false},
		{name: "empty labels", labels: nil, query: "INBOX", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := Message{LabelIDs: tc.labels}
			if got := m.HasLabel(tc.query); got != tc.want {
				t.Fatalf("HasLabel(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}
