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
