package gmailapi

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestParseMessageMultipartAndHTMLFallback(t *testing.T) {
	t.Parallel()

	htmlEncoded := base64.RawURLEncoding.EncodeToString([]byte("<html><style>.a{color:red}</style><body><p>Hello <b>World</b></p></body></html>"))
	raw := &apiMessage{
		ID:       "m1",
		ThreadID: "t1",
		LabelIDs: []string{"INBOX", "UNREAD"},
		Snippet:  "Hello &amp; World",
		Payload: apiPart{
			MimeType: "multipart/mixed",
			Headers: []apiHeader{
				{Name: "From", Value: "Alice <alice@example.com>"},
				{Name: "Subject", Value: "Quarterly Report"},
				{Name: "Message-ID", Value: "<abc@example.com>"},
			},
			Parts: []apiPart{
				{MimeType: "text/html", Body: apiBody{Data: htmlEncoded}},
				{MimeType: "application/pdf", Filename: "report.pdf", PartID: "2", Body: apiBody{Size: 1024}},
				{MimeType: "text/calendar"},
			},
		},
	}

	msg := ParseMessage(raw)
	if msg.Subject != "Quarterly Report" || msg.Snippet != "Hello & World" {
		t.Fatalf("unexpected headers/snippet: %+v", msg)
	}
	if !strings.Contains(msg.BodyText, "Hello") || !strings.Contains(msg.BodyText, "World") {
		t.Fatalf("expected stripped HTML in BodyText, got %q", msg.BodyText)
	}
	if strings.Contains(msg.BodyText, "color:red") {
		t.Fatalf("style tag should be stripped from BodyText, got %q", msg.BodyText)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].Filename != "report.pdf" {
		t.Fatalf("unexpected attachments: %+v", msg.Attachments)
	}
	if !msg.HasCalendar {
		t.Fatalf("expected HasCalendar=true")
	}
}

func TestBuildRawMessageHeaderInjection(t *testing.T) {
	t.Parallel()

	_, err := BuildRawMessage(SendInput{
		To:      "alice@example.com\r\nBcc: evil@example.com",
		Subject: "Hi",
		Body:    "Hello",
	})
	if err == nil || !strings.Contains(err.Error(), "CR/LF") {
		t.Fatalf("expected CR/LF rejection error, got %v", err)
	}
}

func TestBuildReplyInput(t *testing.T) {
	t.Parallel()

	orig := Message{
		ID:           "m1",
		ThreadID:     "t1",
		From:         "Alice <alice@example.com>",
		To:           "me@example.com",
		Cc:           "Bob <bob@example.com>, alice@example.com",
		Subject:      "Project update",
		MessageIDHdr: "<msg-1@example.com>",
		References:   "<msg-0@example.com>",
	}

	in, err := BuildReplyInput(orig, "Thanks!", true)
	if err != nil {
		t.Fatalf("BuildReplyInput() error = %v", err)
	}
	if in.Subject != "Re: Project update" {
		t.Fatalf("Subject = %q, want Re: Project update", in.Subject)
	}
	if in.ThreadID != "t1" || in.InReplyTo != "<msg-1@example.com>" {
		t.Fatalf("unexpected threading headers: %+v", in)
	}
	if !strings.Contains(in.References, "<msg-0@example.com>") || !strings.Contains(in.References, "<msg-1@example.com>") {
		t.Fatalf("References missing chain: %q", in.References)
	}
	if !strings.Contains(in.Cc, "bob@example.com") {
		t.Fatalf("expected bob in Cc, got %q", in.Cc)
	}
}
