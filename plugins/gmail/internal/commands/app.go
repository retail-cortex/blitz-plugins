// Package commands implements the CLI subcommand dispatcher for the Gmail plugin.
package commands

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/auth"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/gmailapi"
	"golang.org/x/oauth2"
)

const ProtocolVersion = "blitz-plugin-cli/v1"

// ResponseEnvelope is the stdout JSON payload required by CONT-05.
type ResponseEnvelope struct {
	Protocol string `json:"protocol"`
	Status   string `json:"status"`
	Message  string `json:"message"`
	Reload   bool   `json:"reload"`
	Data     any    `json:"data,omitempty"`
}

// Deps injects runtime dependencies for hermetic testing.
type Deps struct {
	WorkspaceDir         string
	Config               config.PluginConfig
	Getenv               func(string) string
	Clock                func() time.Time
	Stderr               io.Writer
	BrowserOpener        auth.BrowserOpener
	OAuthConfigLoader    func(credentialsPath string, readonly bool) (*oauth2.Config, error)
	AuthenticatorFactory func() (*auth.Authenticator, error)
	ClientFactory        func(ctx context.Context, account, credentialsPath string, readonly bool) (gmailapi.Client, error)
}

func (d *Deps) now() time.Time {
	if d.Clock != nil {
		return d.Clock()
	}
	return time.Now()
}

func (d *Deps) authenticator() (*auth.Authenticator, error) {
	if d.AuthenticatorFactory != nil {
		return d.AuthenticatorFactory()
	}
	dir, err := auth.DefaultTokenDir(d.Getenv)
	if err != nil {
		return nil, err
	}
	a := auth.NewAuthenticator(auth.NewFileTokenStore(dir))
	if d.BrowserOpener != nil {
		a.Opener = d.BrowserOpener
	}
	return a, nil
}

func (d *Deps) loadOAuthConfig(credPath string, readonly bool) (*oauth2.Config, error) {
	if d.OAuthConfigLoader != nil {
		return d.OAuthConfigLoader(credPath, readonly)
	}
	return auth.LoadOAuthConfig(credPath, readonly)
}

func (d *Deps) client(ctx context.Context, account, credPath string, readonly bool) (gmailapi.Client, error) {
	if d.ClientFactory != nil {
		return d.ClientFactory(ctx, account, credPath, readonly)
	}
	if ts, ok, err := auth.BlitzTokenSource(ctx, d.Getenv, nil, auth.DefaultBlitzProvider); err != nil {
		return nil, err
	} else if ok {
		httpClient := oauth2.NewClient(ctx, ts)
		httpClient.Timeout = 30 * time.Second
		return gmailapi.NewHTTPClient(httpClient, gmailapi.DefaultBaseURL), nil
	}
	a, err := d.authenticator()
	if err != nil {
		return nil, err
	}
	oauthCfg, err := d.loadOAuthConfig(credPath, readonly)
	if err != nil {
		return nil, err
	}
	ts, err := a.TokenSource(ctx, account, oauthCfg)
	if err != nil {
		return nil, fmt.Errorf("not authenticated for account %q (run 'gmail login'): %w", account, err)
	}
	httpClient := oauth2.NewClient(ctx, ts)
	httpClient.Timeout = 30 * time.Second
	return gmailapi.NewHTTPClient(httpClient, gmailapi.DefaultBaseURL), nil
}

// Dispatch executes the requested subcommand and returns a ResponseEnvelope.
func Dispatch(ctx context.Context, d Deps, cmd string, args []string) (ResponseEnvelope, error) {
	switch cmd {
	case "login":
		return runLogin(ctx, d, args)
	case "logout":
		return runLogout(ctx, d, args)
	case "status":
		return runStatus(ctx, d, args)
	case "list":
		return runList(ctx, d, args)
	case "read":
		return runRead(ctx, d, args)
	case "search":
		return runSearch(ctx, d, args)
	case "labels":
		return runLabels(ctx, d, args)
	case "draft":
		return runDraft(ctx, d, args)
	case "reply":
		return runReply(ctx, d, args)
	case "send-draft":
		return runSendDraft(ctx, d, args)
	case "suggest-tags":
		return runSuggestTags(ctx, d, args)
	case "apply-label":
		return runApplyLabel(ctx, d, args)
	case "summarize-day":
		return runSummarizeDay(ctx, d, args)
	case "summarize-time":
		return runSummarizeTime(ctx, d, args)
	default:
		return ResponseEnvelope{}, fmt.Errorf("unrecognized command: %s", cmd)
	}
}

func okEnvelope(message string, data any) ResponseEnvelope {
	return ResponseEnvelope{
		Protocol: ProtocolVersion,
		Status:   "ok",
		Message:  message,
		Reload:   false,
		Data:     data,
	}
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	if stderr != nil {
		fs.SetOutput(stderr)
	} else {
		fs.SetOutput(io.Discard)
	}
	return fs
}

func resolveFormat(flagVal, defaultVal string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(flagVal))
	if f == "" {
		f = defaultVal
	}
	if f != "markdown" && f != "json" {
		return "", fmt.Errorf("invalid --format %q (expected markdown or json)", flagVal)
	}
	return f, nil
}

func resolveMax(flagVal, defaultVal int) int {
	if flagVal <= 0 {
		return defaultVal
	}
	if flagVal > config.MaxMaxResults {
		return config.MaxMaxResults
	}
	return flagVal
}

// SafeWorkspacePath ensures relPath resolves strictly within workspaceDir,
// including preventing symlink traversal outside the workspace.
func SafeWorkspacePath(workspaceDir, relPath string) (string, error) {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return "", fmt.Errorf("--write path must not be empty")
	}
	if filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("--write path %q must be relative to workspace", relPath)
	}
	absBase, err := filepath.Abs(workspaceDir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace path: %w", err)
	}
	if resolvedBase, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = resolvedBase
	}
	absTarget, err := filepath.Abs(filepath.Join(absBase, trimmed))
	if err != nil {
		return "", fmt.Errorf("resolve target path: %w", err)
	}
	if !isWithinBase(absBase, absTarget) {
		return "", fmt.Errorf("--write path %q escapes workspace directory", relPath)
	}
	// Resolve symlinks on the deepest existing ancestor to catch symlink escapes
	// even when the target file itself does not yet exist.
	checkPath := absTarget
	for {
		resolved, err := filepath.EvalSymlinks(checkPath)
		if err == nil {
			if !isWithinBase(absBase, resolved) {
				return "", fmt.Errorf("--write path %q escapes workspace directory via symlink", relPath)
			}
			break
		}
		parent := filepath.Dir(checkPath)
		if parent == checkPath {
			break
		}
		checkPath = parent
	}
	return absTarget, nil
}

func isWithinBase(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func findLabelID(labels []gmailapi.Label, nameOrID string) (gmailapi.Label, bool) {
	needle := strings.TrimSpace(nameOrID)
	for _, l := range labels {
		if l.ID == needle || strings.EqualFold(l.Name, needle) {
			return l, true
		}
	}
	return gmailapi.Label{}, false
}
