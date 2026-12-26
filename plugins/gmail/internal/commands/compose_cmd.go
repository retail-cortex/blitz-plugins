package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
)

func runDraft(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("draft", d.Stderr)
	to := fs.String("to", "", "Recipient address")
	cc := fs.String("cc", "", "CC recipient addresses")
	subject := fs.String("subject", "", "Email subject")
	body := fs.String("body", "", "Plain text email body")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if strings.TrimSpace(*to) == "" || strings.TrimSpace(*subject) == "" {
		return ResponseEnvelope{}, fmt.Errorf("missing required flags: --to and --subject are required")
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	draft, err := client.CreateDraft(ctx, gmailapi.SendInput{
		To:      *to,
		Cc:      *cc,
		Subject: *subject,
		Body:    *body,
	})
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return okEnvelope(fmt.Sprintf("Created draft `%s` to %s (subject: %q).", draft.ID, *to, *subject), draft), nil
}

func runReply(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("reply", d.Stderr)
	id := fs.String("id", "", "Message ID to reply to")
	body := fs.String("body", "", "Reply body text")
	replyAll := fs.Bool("reply-all", false, "Include original To/Cc recipients")
	sendNow := fs.Bool("send", false, "Send directly instead of creating a draft (requires allow_direct_send=true)")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*body) == "" {
		return ResponseEnvelope{}, fmt.Errorf("missing required flags: --id and --body are required")
	}

	// Draft-first safety gate: direct send requires BOTH --send AND allow_direct_send=true.
	if *sendNow && !d.Config.AllowDirectSend {
		return ResponseEnvelope{}, fmt.Errorf("direct send blocked by safety gate: set allow_direct_send=true in plugin config to use --send, or omit --send to create a threaded draft")
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	orig, err := client.GetMessage(ctx, *id)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	replyIn, err := gmailapi.BuildReplyInput(orig, *body, *replyAll)
	if err != nil {
		return ResponseEnvelope{}, err
	}

	if *sendNow {
		sent, err := client.SendMessage(ctx, replyIn)
		if err != nil {
			return ResponseEnvelope{}, err
		}
		return okEnvelope(fmt.Sprintf("Sent threaded reply `%s` to %s (thread: `%s`).", sent.ID, replyIn.To, sent.ThreadID), sent), nil
	}

	draft, err := client.CreateDraft(ctx, replyIn)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return okEnvelope(fmt.Sprintf("Created threaded reply draft `%s` to %s (thread: `%s`).", draft.ID, replyIn.To, replyIn.ThreadID), draft), nil
}

func runSendDraft(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("send-draft", d.Stderr)
	id := fs.String("id", "", "Draft ID to send")
	confirm := fs.Bool("confirm", false, "Explicitly confirm sending the draft")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if strings.TrimSpace(*id) == "" {
		return ResponseEnvelope{}, fmt.Errorf("missing required flag --id")
	}

	// Two-key safety gate: send-draft requires BOTH --confirm AND allow_direct_send=true.
	if !*confirm || !d.Config.AllowDirectSend {
		return ResponseEnvelope{}, fmt.Errorf("send-draft blocked by safety gate: requires BOTH --confirm and allow_direct_send=true in plugin config")
	}

	client, err := d.client(ctx, d.Config.Account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	sent, err := client.SendDraft(ctx, *id)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	return okEnvelope(fmt.Sprintf("Sent draft `%s` as message `%s`.", *id, sent.ID), sent), nil
}
