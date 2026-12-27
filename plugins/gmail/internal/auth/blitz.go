package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

const (
	// DefaultBlitzProvider is the OAuth provider key used for Gmail in Blitz.
	DefaultBlitzProvider = "google"

	// EnvBlitzOAuthTokens holds a JSON map of provider -> OAuth token.
	EnvBlitzOAuthTokens = "BLITZ_OAUTH_TOKENS"
	// EnvBlitzOAuthTokenURL is the loopback TokenBroker endpoint URL.
	EnvBlitzOAuthTokenURL = "BLITZ_OAUTH_TOKEN_URL"
	// EnvBlitzOAuthBrokerToken is the per-run bearer lease token for the broker.
	EnvBlitzOAuthBrokerToken = "BLITZ_OAUTH_BROKER_TOKEN"

	brokerRefreshSkew = 30 * time.Second
)

// BlitzToken matches the OAuth token JSON payload provided by the Blitz client
// via BLITZ_OAUTH_TOKENS or the loopback TokenBroker endpoint.
type BlitzToken struct {
	Provider    string    `json:"provider"`
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type"`
	ExpiresAt   time.Time `json:"expires_at"`
	Scopes      []string  `json:"scopes"`
}

func (t BlitzToken) toOAuth2Token() *oauth2.Token {
	tokenType := strings.TrimSpace(t.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return &oauth2.Token{
		AccessToken: t.AccessToken,
		TokenType:   tokenType,
		Expiry:      t.ExpiresAt,
	}
}

// BlitzAuthSource returns the active Blitz-managed OAuth source name
// ("blitz-broker" or "blitz-env"), or "" if none is configured.
func BlitzAuthSource(getenv func(string) string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(getenv(EnvBlitzOAuthTokenURL)) != "" &&
		strings.TrimSpace(getenv(EnvBlitzOAuthBrokerToken)) != "" {
		return "blitz-broker"
	}
	if strings.TrimSpace(getenv(EnvBlitzOAuthTokens)) != "" {
		return "blitz-env"
	}
	return ""
}

// BlitzTokenSource returns an oauth2.TokenSource backed by Blitz-managed OAuth
// credentials when present in the environment. The loopback TokenBroker takes
// precedence over the static BLITZ_OAUTH_TOKENS map. When neither is set, ok is
// false and the caller should fall back to local PKCE token storage.
func BlitzTokenSource(ctx context.Context, getenv func(string) string, httpClient *http.Client, provider string) (oauth2.TokenSource, bool, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(provider) == "" {
		provider = DefaultBlitzProvider
	}

	brokerURL := strings.TrimSpace(getenv(EnvBlitzOAuthTokenURL))
	brokerToken := strings.TrimSpace(getenv(EnvBlitzOAuthBrokerToken))
	if brokerURL != "" && brokerToken != "" {
		if httpClient == nil {
			httpClient = &http.Client{Timeout: 15 * time.Second}
		}
		return &brokerTokenSource{
			ctx:         ctx,
			endpoint:    brokerURL,
			brokerToken: brokerToken,
			provider:    provider,
			httpClient:  httpClient,
			now:         time.Now,
		}, true, nil
	}

	rawTokens := strings.TrimSpace(getenv(EnvBlitzOAuthTokens))
	if rawTokens == "" {
		return nil, false, nil
	}

	var tokens map[string]BlitzToken
	if err := json.Unmarshal([]byte(rawTokens), &tokens); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", EnvBlitzOAuthTokens, err)
	}
	tok, ok := tokens[provider]
	if !ok || strings.TrimSpace(tok.AccessToken) == "" {
		return nil, true, fmt.Errorf("%s does not contain an access token for provider %q", EnvBlitzOAuthTokens, provider)
	}
	return oauth2.StaticTokenSource(tok.toOAuth2Token()), true, nil
}

type brokerTokenSource struct {
	ctx         context.Context
	endpoint    string
	brokerToken string
	provider    string
	httpClient  *http.Client
	now         func() time.Time

	mu     sync.Mutex
	cached *oauth2.Token
}

func (b *brokerTokenSource) Token() (*oauth2.Token, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.cached != nil && !b.cached.Expiry.IsZero() && b.now().Add(brokerRefreshSkew).Before(b.cached.Expiry) {
		return b.cached, nil
	}

	u, err := url.Parse(b.endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", EnvBlitzOAuthTokenURL, err)
	}
	q := u.Query()
	q.Set("provider", b.provider)
	u.RawQuery = q.Encode()

	ctx := b.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build token broker request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+b.brokerToken)

	resp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch token from blitz broker: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read token broker response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("blitz token broker returned status %d", resp.StatusCode)
	}

	var bt BlitzToken
	if err := json.Unmarshal(body, &bt); err != nil {
		return nil, fmt.Errorf("decode token broker response: %w", err)
	}
	if strings.TrimSpace(bt.AccessToken) == "" {
		return nil, fmt.Errorf("blitz token broker returned empty access_token for provider %q", b.provider)
	}
	b.cached = bt.toOAuth2Token()
	return b.cached, nil
}
