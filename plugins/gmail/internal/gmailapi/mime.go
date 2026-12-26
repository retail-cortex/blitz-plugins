package gmailapi

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reScriptStyle  = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reHTMLTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace   = regexp.MustCompile(`[ \t]{2,}`)
	reMultiNewline = regexp.MustCompile(`\n{3,}`)
)

// ParseMessage decodes a wire apiMessage into a domain Message.
func ParseMessage(raw *apiMessage) Message {
	if raw == nil {
		return Message{}
	}
	headers := make(map[string]string, len(raw.Payload.Headers))
	for _, h := range raw.Payload.Headers {
		key := strings.ToLower(strings.TrimSpace(h.Name))
		if key != "" {
			headers[key] = h.Value
		}
	}

	var internalDate time.Time
	if raw.InternalDate != "" {
		if ms, err := strconv.ParseInt(raw.InternalDate, 10, 64); err == nil {
			internalDate = time.UnixMilli(ms)
		}
	}

	msg := Message{
		ID:           raw.ID,
		ThreadID:     raw.ThreadID,
		LabelIDs:     append([]string(nil), raw.LabelIDs...),
		Snippet:      html.UnescapeString(raw.Snippet),
		InternalDate: internalDate,
		From:         headers["from"],
		To:           headers["to"],
		Cc:           headers["cc"],
		ReplyTo:      headers["reply-to"],
		Subject:      headers["subject"],
		DateHeader:   headers["date"],
		MessageIDHdr: headers["message-id"],
		References:   headers["references"],
		Headers:      headers,
	}

	var plainParts []string
	var htmlParts []string
	walkPart(&raw.Payload, &plainParts, &htmlParts, &msg.Attachments, &msg.HasCalendar)

	if len(plainParts) > 0 {
		msg.BodyText = strings.TrimSpace(strings.Join(plainParts, "\n\n"))
	}
	if len(htmlParts) > 0 {
		msg.BodyHTML = strings.TrimSpace(strings.Join(htmlParts, "\n\n"))
		if msg.BodyText == "" {
			msg.BodyText = stripHTML(msg.BodyHTML)
		}
	}
	return msg
}

func walkPart(p *apiPart, plainParts, htmlParts *[]string, attachments *[]AttachmentMeta, hasCalendar *bool) {
	if p == nil {
		return
	}
	mimeType := strings.ToLower(strings.TrimSpace(p.MimeType))
	if strings.HasPrefix(mimeType, "text/calendar") {
		*hasCalendar = true
	}

	if p.Filename != "" {
		*attachments = append(*attachments, AttachmentMeta{
			Filename: p.Filename,
			MimeType: p.MimeType,
			Size:     p.Body.Size,
			PartID:   p.PartID,
		})
	} else if p.Body.Data != "" {
		decoded := decodePartBody(p)
		switch {
		case strings.HasPrefix(mimeType, "text/plain"):
			*plainParts = append(*plainParts, decoded)
		case strings.HasPrefix(mimeType, "text/html"):
			*htmlParts = append(*htmlParts, decoded)
		}
	}

	for i := range p.Parts {
		walkPart(&p.Parts[i], plainParts, htmlParts, attachments, hasCalendar)
	}
}

func decodePartBody(p *apiPart) string {
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(p.Body.Data)
		if err != nil {
			return ""
		}
	}
	cte := ""
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, "Content-Transfer-Encoding") {
			cte = strings.ToLower(strings.TrimSpace(h.Value))
			break
		}
	}
	if cte == "quoted-printable" {
		qpReader := quotedprintable.NewReader(bytes.NewReader(data))
		if out, err := io.ReadAll(qpReader); err == nil {
			return string(out)
		}
	}
	return string(data)
}

func stripHTML(in string) string {
	s := reScriptStyle.ReplaceAllString(in, " ")
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n\n", "</div>", "\n").Replace(s)
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = reMultiNewline.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// sanitizeHeader rejects CRLF and NUL byte injection in RFC 2822 headers.
func sanitizeHeader(name, value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("header %s contains illegal CR/LF or NUL characters", name)
	}
	return strings.TrimSpace(value), nil
}

// BuildRawMessage builds a base64url-encoded RFC 2822 message for Gmail API.
func BuildRawMessage(in SendInput) (string, error) {
	to, err := sanitizeHeader("To", in.To)
	if err != nil {
		return "", err
	}
	if to == "" {
		return "", fmt.Errorf("recipient 'To' is required")
	}
	cc, err := sanitizeHeader("Cc", in.Cc)
	if err != nil {
		return "", err
	}
	subject, err := sanitizeHeader("Subject", in.Subject)
	if err != nil {
		return "", err
	}
	inReplyTo, err := sanitizeHeader("In-Reply-To", in.InReplyTo)
	if err != nil {
		return "", err
	}
	refs, err := sanitizeHeader("References", in.References)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "To: %s\r\n", to)
	if cc != "" {
		fmt.Fprintf(&buf, "Cc: %s\r\n", cc)
	}
	if subject != "" {
		encodedSubj := mime.QEncoding.Encode("utf-8", subject)
		fmt.Fprintf(&buf, "Subject: %s\r\n", encodedSubj)
	}
	if inReplyTo != "" {
		fmt.Fprintf(&buf, "In-Reply-To: %s\r\n", inReplyTo)
	}
	if refs != "" {
		fmt.Fprintf(&buf, "References: %s\r\n", refs)
	}
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
	buf.WriteString("\r\n")
	buf.WriteString(strings.ReplaceAll(in.Body, "\r\n", "\n"))

	return base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// BuildReplyInput constructs a threaded SendInput replying to orig.
func BuildReplyInput(orig Message, body string, replyAll bool) (SendInput, error) {
	target := strings.TrimSpace(orig.ReplyTo)
	if target == "" {
		target = strings.TrimSpace(orig.From)
	}
	if target == "" {
		return SendInput{}, fmt.Errorf("original message %s has no sender or Reply-To address", orig.ID)
	}

	var cc string
	if replyAll {
		seen := make(map[string]struct{})
		addSeen := func(raw string) {
			if addrs, err := mail.ParseAddressList(raw); err == nil {
				for _, a := range addrs {
					seen[strings.ToLower(a.Address)] = struct{}{}
				}
			}
		}
		addSeen(target)
		var ccList []string
		for _, field := range []string{orig.To, orig.Cc} {
			if strings.TrimSpace(field) == "" {
				continue
			}
			addrs, err := mail.ParseAddressList(field)
			if err != nil {
				continue
			}
			for _, a := range addrs {
				key := strings.ToLower(a.Address)
				if _, exists := seen[key]; !exists {
					seen[key] = struct{}{}
					ccList = append(ccList, a.String())
				}
			}
		}
		cc = strings.Join(ccList, ", ")
	}

	subject := strings.TrimSpace(orig.Subject)
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}

	refs := strings.TrimSpace(orig.References)
	if orig.MessageIDHdr != "" {
		if refs == "" {
			refs = orig.MessageIDHdr
		} else if !strings.Contains(refs, orig.MessageIDHdr) {
			refs = refs + " " + orig.MessageIDHdr
		}
	}

	return SendInput{
		To:         target,
		Cc:         cc,
		Subject:    subject,
		Body:       body,
		ThreadID:   orig.ThreadID,
		InReplyTo:  orig.MessageIDHdr,
		References: refs,
	}, nil
}
