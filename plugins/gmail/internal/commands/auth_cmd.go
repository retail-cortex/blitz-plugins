package commands

import (
	"context"
	"fmt"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/auth"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
)

func runLogin(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("login", d.Stderr)
	account := fs.String("account", d.Config.Account, "Named account profile")
	creds := fs.String("credentials", d.Config.CredentialsPath, "Path to Google OAuth credentials.json")
	readonly := fs.Bool("readonly", false, "Request gmail.readonly scope instead of gmail.modify")
	noBrowser := fs.Bool("no-browser", false, "Do not automatically open the browser")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if err := config.ValidateAccount(*account); err != nil {
		return ResponseEnvelope{}, err
	}

	oauthCfg, err := d.loadOAuthConfig(*creds, *readonly)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	a, err := d.authenticator()
	if err != nil {
		return ResponseEnvelope{}, err
	}
	_, err = a.Login(ctx, auth.LoginOptions{
		Account:   *account,
		Config:    oauthCfg,
		NoBrowser: *noBrowser,
		Output:    d.Stderr,
	})
	if err != nil {
		return ResponseEnvelope{}, err
	}
	scope := auth.ScopeModify
	if *readonly {
		scope = auth.ScopeReadonly
	}
	return okEnvelope(fmt.Sprintf("Authenticated Gmail account %q (scope: %s).", *account, scope), map[string]any{
		"account": *account,
		"scope":   scope,
	}), nil
}

func runLogout(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("logout", d.Stderr)
	account := fs.String("account", d.Config.Account, "Named account profile")
	revoke := fs.Bool("revoke", false, "Revoke token with Google before deleting locally")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if err := config.ValidateAccount(*account); err != nil {
		return ResponseEnvelope{}, err
	}
	a, err := d.authenticator()
	if err != nil {
		return ResponseEnvelope{}, err
	}
	revoked, err := a.Logout(ctx, *account, *revoke)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	msg := fmt.Sprintf("Removed local OAuth token for account %q.", *account)
	if revoked {
		msg = fmt.Sprintf("Revoked and removed OAuth token for account %q.", *account)
	}
	return okEnvelope(msg, map[string]any{
		"account": *account,
		"revoked": revoked,
	}), nil
}

func runStatus(ctx context.Context, d Deps, args []string) (ResponseEnvelope, error) {
	fs := newFlagSet("status", d.Stderr)
	account := fs.String("account", d.Config.Account, "Named account profile")
	if err := fs.Parse(args); err != nil {
		return ResponseEnvelope{}, err
	}
	if err := config.ValidateAccount(*account); err != nil {
		return ResponseEnvelope{}, err
	}

	client, err := d.client(ctx, *account, d.Config.CredentialsPath, false)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	prof, err := client.GetProfile(ctx)
	if err != nil {
		return ResponseEnvelope{}, err
	}
	authSource := auth.BlitzAuthSource(d.Getenv)
	if authSource == "" {
		authSource = "local"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Authenticated as **%s** (account: `%s`, auth: `%s`)\n", prof.EmailAddress, *account, authSource)
	fmt.Fprintf(&sb, "- Total messages: %d\n- Total threads: %d\n- Direct send enabled: %t", prof.MessagesTotal, prof.ThreadsTotal, d.Config.AllowDirectSend)
	return okEnvelope(sb.String(), map[string]any{
		"account":         *account,
		"authSource":      authSource,
		"profile":         prof,
		"allowDirectSend": d.Config.AllowDirectSend,
	}), nil
}
