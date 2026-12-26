package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

func runList(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("list", d.Stderr)
	query := fs.String("query", "", "Gmail search query")
	label := fs.String("label", "", "Filter by label name or ID")
	maxResults := fs.Int("max", d.Config.MaxResults, "Maximum messages to return")
	format := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	return listAndRender(ctx, d, *query, *label, resolveMax(*maxResults, d.Config.MaxResults), *format)
}

func runSearch(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("search", d.Stderr)
	maxResults := fs.Int("max", d.Config.MaxResults, "Maximum messages to return")
	format := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return ResponseEnvelope{}, fmt.Errorf("usage: gmail search <query> [--max <n>] [--format markdown|json]")
	}
	return listAndRender(ctx, d, query, "", resolveMax(*maxResults, d.Config.MaxResults), *format)
}

func listAndRender(ctx context.Context, d Deps, query, label string, maxResults int, formatFlag string) (ResponseEnvelope, error) {
	format, err := resolveFormat(formatFlag, d.Config.DefaultFormat)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	labelID := ""
	if strings.TrimSpace(label) != "" {
		labels, err := client.ListLabels(ctx)
		if err != nil {
			return ResponseEnvelope{}, err
		}
		lbl, ok := findLabelID(labels, label)
		if !ok {
			return ResponseEnvelope{}, fmt.Errorf("label %q not found", label)
		}
		labelID = lbl.ID
	}

	res, err := client.ListMessages(ctx, query, labelID, maxResults)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	msgs, err := client.GetMessagesBatch(ctx, res.IDs)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	if format == "json" {
		b, err := json.MarshalIndent(msgs, "", "  ")
		if err != nil {
			return ResponseEnvelope{}, err
		}
		return okEnvelope(string(b), map[string]any{"messages": msgs, "truncated": res.Truncated}), nil
	}
	return okEnvelope(formatMessageListMarkdown(msgs, res.Truncated), map[string]any{"messages": msgs, "truncated": res.Truncated}), nil
}

func runRead(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("read", d.Stderr)
	id := fs.String("id", "", "Message or thread ID")
	asThread := fs.Bool("thread", false, "Read full thread instead of single message")
	formatFlag := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if strings.TrimSpace(*id) == "" {
		return ResponseEnvelope{}, fmt.Errorf("missing required flag --id")
	}
	format, err := resolveFormat(*formatFlag, d.Config.DefaultFormat)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	if *asThread {
		th, err := client.GetThread(ctx, *id)
		if err != nil {
			return ResponseEnvelope{}, err
		}
		if format == "json" {
			b, err := json.MarshalIndent(th, "", "  ")
			if err != nil {
				return ResponseEnvelope{}, err
			}
			return okEnvelope(string(b), th), nil
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "# Thread `%s` (%d messages)\n\n", th.ID, len(th.Messages))
		for i, m := range th.Messages {
			if i > 0 {
				sb.WriteString("\n---\n\n")
			}
			sb.WriteString(formatMessageMarkdown(m))
		}
		return okEnvelope(sb.String(), th), nil
	}

	msg, err := client.GetMessage(ctx, *id)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	if format == "json" {
		b, err := json.MarshalIndent(msg, "", "  ")
		if err != nil {
			return ResponseEnvelope{}, err
		}
		return okEnvelope(string(b), msg), nil
	}
	return okEnvelope(formatMessageMarkdown(msg), msg), nil
}

func runLabels(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("labels", d.Stderr)
	formatFlag := fs.String("format", d.Config.DefaultFormat, "Output format (markdown|json)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	format, err := resolveFormat(*formatFlag, d.Config.DefaultFormat)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	labels, err := client.ListLabels(ctx)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	if format == "json" {
		b, err := json.MarshalIndent(labels, "", "  ")
		if err != nil {
			return ResponseEnvelope{}, err
		}
		return okEnvelope(string(b), labels), nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Gmail Labels (%d)\n\n", len(labels))
	for _, l := range labels {
		fmt.Fprintf(&sb, "- **%s** (`%s`, %s)\n", l.Name, l.ID, l.Type)
	}
	return okEnvelope(sb.String(), labels), nil
}

func formatMessageListMarkdown(msgs []gmailapi.Message, truncated bool) string {
	if len(msgs) == 0 {
		return "No messages found."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Messages (%d)\n\n", len(msgs))
	for _, m := range msgs {
		unread := ""
		if m.HasLabel("UNREAD") {
			unread = " [UNREAD]"
		}
		fmt.Fprintf(&sb, "- **%s**%s — %s (`%s`, %s)\n", m.Subject, unread, m.From, m.ID, m.DateHeader)
		if m.Snippet != "" {
			fmt.Fprintf(&sb, "  > %s\n", m.Snippet)
		}
	}
	if truncated {
		sb.WriteString("\n*Results truncated; increase `--max` to see more.*\n")
	}
	return sb.String()
}

func formatMessageMarkdown(m gmailapi.Message) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## %s\n", m.Subject)
	fmt.Fprintf(&sb, "- **ID:** `%s` (thread: `%s`)\n", m.ID, m.ThreadID)
	fmt.Fprintf(&sb, "- **From:** %s\n", m.From)
	if m.To != "" {
		fmt.Fprintf(&sb, "- **To:** %s\n", m.To)
	}
	if m.Cc != "" {
		fmt.Fprintf(&sb, "- **Cc:** %s\n", m.Cc)
	}
	if m.DateHeader != "" {
		fmt.Fprintf(&sb, "- **Date:** %s\n", m.DateHeader)
	}
	if len(m.Attachments) > 0 {
		names := make([]string, len(m.Attachments))
		for i, a := range m.Attachments {
			names[i] = a.Filename
		}
		fmt.Fprintf(&sb, "- **Attachments:** %s\n", strings.Join(names, ", "))
	}
	sb.WriteString("\n")
	if m.BodyText != "" {
		sb.WriteString(m.BodyText)
	} else {
		sb.WriteString(m.Snippet)
	}
	return sb.String()
}
