package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	// ScopeModify grants full read/label/draft/send access without permanent deletion.
	ScopeModify = "https://www.googleapis.com/auth/gmail.modify"
	// ScopeReadonly grants read-only access to Gmail messages and labels.
	ScopeReadonly = "https://www.googleapis.com/auth/gmail.readonly"

	defaultRevokeURL = "https://oauth2.googleapis.com/revoke"
)

// BrowserOpener opens an authorization URL in the user's browser.
type BrowserOpener func(url string) error

// DefaultBrowserOpener opens rawURL using the OS default browser handler.
func DefaultBrowserOpener(rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

// LoadOAuthConfig parses a Google Desktop App credentials.json file.
func LoadOAuthConfig(credentialsPath string, readonly bool) (*oauth2.Config, error) {
	if strings.TrimSpace(credentialsPath) == "" {
		return nil, fmt.Errorf("missing credentials path: set credentials_path in config, pass --credentials, or set GMAIL_CREDENTIALS_PATH")
	}
	data, err := os.ReadFile(credentialsPath)
	if err != nil {
		return nil, fmt.Errorf("read credentials file: %w", err)
	}
	scope := ScopeModify
	if readonly {
		scope = ScopeReadonly
	}
	cfg, err := google.ConfigFromJSON(data, scope)
	if err != nil {
		return nil, fmt.Errorf("parse Google OAuth credentials: %w", err)
	}
	return cfg, nil
}

// LoginOptions configures the loopback PKCE OAuth login flow.
type LoginOptions struct {
	Account   string
	Config    *oauth2.Config
	NoBrowser bool
	// Output receives the auth URL when printed for headless/manual login.
	Output io.Writer
	// OnListen, if set, is invoked with the computed authorization URL right after
	// binding the loopback listener (useful for tests).
	OnListen func(authURL string)
}

// Authenticator manages OAuth 2.0 login, refresh persistence, and logout.
type Authenticator struct {
	Store     TokenStore
	Opener    BrowserOpener
	HTTP      *http.Client
	RevokeURL string
}

// NewAuthenticator creates an Authenticator backed by store.
func NewAuthenticator(store TokenStore) *Authenticator {
	return &Authenticator{
		Store:     store,
		Opener:    DefaultBrowserOpener,
		HTTP:      &http.Client{Timeout: 15 * time.Second},
		RevokeURL: defaultRevokeURL,
	}
}

// Login runs the OAuth 2.0 Desktop PKCE loopback flow and persists the resulting token.
func (a *Authenticator) Login(ctx context.Context, opts LoginOptions) (*oauth2.Token, error) {
	if opts.Config == nil {
		return nil, fmt.Errorf("oauth config is required")
	}
	state, err := randomURLSafe(24)
	if err != nil {
		return nil, err
	}
	verifier := oauth2.GenerateVerifier()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("bind loopback callback listener: %w", err)
	}
	defer ln.Close()

	cfg := *opts.Config
	cfg.RedirectURL = fmt.Sprintf("http://%s/callback", ln.Addr().String())

	authURL := cfg.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "consent"),
		oauth2.S256ChallengeOption(verifier),
	)

	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)
	var once sync.Once
	send := func(res callbackResult) {
		once.Do(func() { resultCh <- res })
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := q.Get("error"); errParam != "" {
			http.Error(w, "Authorization failed. You may close this tab.", http.StatusBadRequest)
			send(callbackResult{err: fmt.Errorf("oauth authorization error: %s", errParam)})
			return
		}
		if q.Get("state") != state {
			http.Error(w, "Invalid OAuth state. You may close this tab.", http.StatusBadRequest)
			send(callbackResult{err: errors.New("oauth state mismatch")})
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code.", http.StatusBadRequest)
			send(callbackResult{err: errors.New("missing authorization code in callback")})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body><h3>Blitz Gmail sign-in complete.</h3><p>You may close this tab.</p></body></html>")
		send(callbackResult{code: code})
	})

	srv := &http.Server{Handler: mux}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	go func() {
		_ = srv.Serve(ln)
	}()

	if opts.Output != nil {
		fmt.Fprintf(opts.Output, "Open this URL to authorize Gmail:\n%s\n", authURL)
	}
	if opts.OnListen != nil {
		opts.OnListen(authURL)
	}
	if !opts.NoBrowser && a.Opener != nil {
		_ = a.Opener(authURL)
	}

	var code string
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("oauth login canceled: %w", ctx.Err())
	case res := <-resultCh:
		if res.err != nil {
			return nil, res.err
		}
		code = res.code
	}

	if a.HTTP != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, a.HTTP)
	}
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange authorization code: %w", err)
	}
	if err := a.Store.Save(opts.Account, tok); err != nil {
		return nil, err
	}
	return tok, nil
}

// TokenSource loads the stored token and wraps oauth2.TokenSource so refreshed
// tokens are persisted automatically.
func (a *Authenticator) TokenSource(ctx context.Context, account string, cfg *oauth2.Config) (oauth2.TokenSource, error) {
	tok, err := a.Store.Load(account)
	if err != nil {
		return nil, err
	}
	if a.HTTP != nil {
		ctx = context.WithValue(ctx, oauth2.HTTPClient, a.HTTP)
	}
	base := cfg.TokenSource(ctx, tok)
	return &persistingTokenSource{
		store:   a.Store,
		account: account,
		base:    base,
		last:    tok.AccessToken,
	}, nil
}

// Logout deletes the local token and optionally revokes it with Google.
func (a *Authenticator) Logout(ctx context.Context, account string, revoke bool) (bool, error) {
	revoked := false
	if revoke {
		tok, err := a.Store.Load(account)
		if err != nil && !errors.Is(err, ErrTokenNotFound) {
			return false, err
		}
		if tok != nil {
			tokenVal := tok.RefreshToken
			if tokenVal == "" {
				tokenVal = tok.AccessToken
			}
			if tokenVal != "" {
				if err := a.revokeToken(ctx, tokenVal); err != nil {
					return false, err
				}
				revoked = true
			}
		}
	}
	if err := a.Store.Delete(account); err != nil {
		return revoked, err
	}
	return revoked, nil
}

func (a *Authenticator) revokeToken(ctx context.Context, token string) error {
	revokeURL := a.RevokeURL
	if revokeURL == "" {
		revokeURL = defaultRevokeURL
	}
	form := url.Values{"token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, revokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("build revoke request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("revoke oauth token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("revoke oauth token failed with status %d", resp.StatusCode)
	}
	return nil
}

type persistingTokenSource struct {
	mu      sync.Mutex
	store   TokenStore
	account string
	base    oauth2.TokenSource
	last    string
}

func (p *persistingTokenSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	tok, err := p.base.Token()
	if err != nil {
		return nil, err
	}
	if tok.AccessToken != p.last {
		if err := p.store.Save(p.account, tok); err != nil {
			return nil, fmt.Errorf("persist refreshed token: %w", err)
		}
		p.last = tok.AccessToken
	}
	return tok, nil
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
