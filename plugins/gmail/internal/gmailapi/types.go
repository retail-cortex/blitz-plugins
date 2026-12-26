// Package gmailapi provides a lightweight Gmail REST API v1 client and MIME codec.
package gmailapi

import "time"

// Profile holds basic metadata about the authenticated Gmail account.
type Profile struct {
	EmailAddress  string `json:"emailAddress"`
	MessagesTotal int64  `json:"messagesTotal"`
	ThreadsTotal  int64  `json:"threadsTotal"`
	HistoryID     string `json:"historyId"`
}

// Label represents a Gmail system or user label.
type Label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// AttachmentMeta describes an attachment without downloading its binary content.
type AttachmentMeta struct {
	Filename string `json:"filename"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	PartID   string `json:"partId"`
}

// Message is the decoded domain representation of a Gmail message.
type Message struct {
	ID           string            `json:"id"`
	ThreadID     string            `json:"threadId"`
	LabelIDs     []string          `json:"labelIds"`
	Snippet      string            `json:"snippet"`
	InternalDate time.Time         `json:"internalDate"`
	From         string            `json:"from"`
	To           string            `json:"to"`
	Cc           string            `json:"cc"`
	ReplyTo      string            `json:"replyTo"`
	Subject      string            `json:"subject"`
	DateHeader   string            `json:"date"`
	MessageIDHdr string            `json:"messageId"`
	References   string            `json:"references"`
	Headers      map[string]string `json:"-"`
	BodyText     string            `json:"bodyText"`
	BodyHTML     string            `json:"-"`
	HasCalendar  bool              `json:"hasCalendar"`
	Attachments  []AttachmentMeta  `json:"attachments,omitempty"`
}

// HasLabel reports whether labelID is currently attached to the message.
func (m Message) HasLabel(labelID string) bool {
	for _, id := range m.LabelIDs {
		if id == labelID {
			return true
		}
	}
	return false
}

// Thread represents a Gmail conversation thread.
type Thread struct {
	ID       string    `json:"id"`
	Messages []Message `json:"messages"`
}

// Draft represents a Gmail draft message.
type Draft struct {
	ID      string  `json:"id"`
	Message Message `json:"message"`
}

// SendInput specifies an outgoing email or draft.
type SendInput struct {
	To         string
	Cc         string
	Subject    string
	Body       string
	ThreadID   string
	InReplyTo  string
	References string
}

// MessageListResult holds paginated message IDs returned by ListMessages.
type MessageListResult struct {
	IDs       []string
	Truncated bool
}

// Wire structs for Gmail REST API v1.

type apiHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type apiBody struct {
	AttachmentID string `json:"attachmentId"`
	Size         int64  `json:"size"`
	Data         string `json:"data"`
}

type apiPart struct {
	PartID   string      `json:"partId"`
	MimeType string      `json:"mimeType"`
	Filename string      `json:"filename"`
	Headers  []apiHeader `json:"headers"`
	Body     apiBody     `json:"body"`
	Parts    []apiPart   `json:"parts"`
}

type apiMessage struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	Snippet      string   `json:"snippet"`
	InternalDate string   `json:"internalDate"`
	Payload      apiPart  `json:"payload"`
}

type apiMessageList struct {
	Messages []struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	} `json:"messages"`
	NextPageToken string `json:"nextPageToken"`
}

type apiThread struct {
	ID       string       `json:"id"`
	Messages []apiMessage `json:"messages"`
}

type apiDraft struct {
	ID      string     `json:"id"`
	Message apiMessage `json:"message"`
}

type apiLabelsResponse struct {
	Labels []Label `json:"labels"`
}
