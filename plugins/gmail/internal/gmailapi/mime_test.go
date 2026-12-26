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

	cases := []struct {
		name string
		in   SendInput
	}{
		{
			name: "CRLF in To",
			in:   SendInput{To: "alice@example.com\r\nBcc: evil@example.com", Subject: "Hi", Body: "Hello"},
		},
		{
			name: "LF in Subject",
			in:   SendInput{To: "alice@example.com", Subject: "Hi\nBcc: evil@example.com", Body: "Hello"},
		},
		{
			name: "NUL byte in To",
			in:   SendInput{To: "alice@example.com\x00Bcc: evil@example.com", Subject: "Hi", Body: "Hello"},
		},
		{
			name: "NUL byte in Subject",
			in:   SendInput{To: "alice@example.com", Subject: "Hi\x00Evil", Body: "Hello"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := BuildRawMessage(tc.in)
			if err == nil || !strings.Contains(err.Error(), "CR/LF or NUL") {
				t.Fatalf("expected CR/LF or NUL rejection error, got %v", err)
			}
		})
	}
}

func TestParseMessageDecodingModes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		raw      *apiMessage
		wantBody string
		wantAtt  int
	}{
		{
			name: "quoted-printable plain text",
			raw: &apiMessage{
				ID: "qp1",
				Payload: apiPart{
					MimeType: "text/plain",
					Headers:  []apiHeader{{Name: "Content-Transfer-Encoding", Value: "quoted-printable"}},
					Body: apiBody{
						Data: base64.RawURLEncoding.EncodeToString([]byte("Hello=20World=21\r\nLine=32")),
					},
				},
			},
			wantBody: "Hello World!\r\nLine2",
		},
		{
			name: "base64 url encoded with padding",
			raw: &apiMessage{
				ID: "b64-1",
				Payload: apiPart{
					MimeType: "text/plain",
					Body: apiBody{
						Data: base64.URLEncoding.EncodeToString([]byte("Padded body text")),
					},
				},
			},
			wantBody: "Padded body text",
		},
		{
			name: "multipart plain text wins over html with attachment",
			raw: &apiMessage{
				ID: "mp1",
				Payload: apiPart{
					MimeType: "multipart/mixed",
					Parts: []apiPart{
						{
							MimeType: "text/plain",
							Body:     apiBody{Data: base64.RawURLEncoding.EncodeToString([]byte("Plain wins"))},
						},
						{
							MimeType: "text/html",
							Body:     apiBody{Data: base64.RawURLEncoding.EncodeToString([]byte("<p>HTML fallback</p>"))},
						},
						{
							MimeType: "application/zip",
							Filename: "archive.zip",
							PartID:   "3",
							Body:     apiBody{Size: 2048},
						},
					},
				},
			},
			wantBody: "Plain wins",
			wantAtt:  1,
		},
		{
			name: "html-only fallback strips scripts and tags",
			raw: &apiMessage{
				ID: "html1",
				Payload: apiPart{
					MimeType: "text/html",
					Body:     apiBody{Data: base64.RawURLEncoding.EncodeToString([]byte("<script>alert(1)</script><p>Only <b>HTML</b></p>"))},
				},
			},
			wantBody: "Only HTML",
		},
		{
			name:     "nil message returns zero value",
			raw:      nil,
			wantBody: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			msg := ParseMessage(tc.raw)
			if msg.BodyText != tc.wantBody {
				t.Fatalf("BodyText = %q, want %q", msg.BodyText, tc.wantBody)
			}
			if len(msg.Attachments) != tc.wantAtt {
				t.Fatalf("len(Attachments) = %d, want %d", len(msg.Attachments), tc.wantAtt)
			}
		})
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
