package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mapEnv(vals map[string]string) func(string) string {
	return func(k string) string { return vals[k] }
}

func TestBlitzAuthSource(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "none", env: nil, want: ""},
		{name: "static env", env: map[string]string{EnvBlitzOAuthTokens: `{}`}, want: "blitz-env"},
		{name: "broker", env: map[string]string{
			EnvBlitzOAuthTokenURL:    "http://127.0.0.1:1234/oauth/token",
			EnvBlitzOAuthBrokerToken: "lease-123",
		}, want: "blitz-broker"},
		{name: "broker takes precedence", env: map[string]string{
			EnvBlitzOAuthTokens:      `{}`,
			EnvBlitzOAuthTokenURL:    "http://127.0.0.1:1234/oauth/token",
			EnvBlitzOAuthBrokerToken: "lease-123",
		}, want: "blitz-broker"},
		{name: "incomplete broker falls back to static", env: map[string]string{
			EnvBlitzOAuthTokens:   `{}`,
			EnvBlitzOAuthTokenURL: "http://127.0.0.1:1234/oauth/token",
		}, want: "blitz-env"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := BlitzAuthSource(mapEnv(tc.env)); got != tc.want {
				t.Fatalf("BlitzAuthSource() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBlitzTokenSourceStatic(t *testing.T) {
	t.Parallel()
	expiry := time.Date(2026, 12, 26, 22, 0, 0, 0, time.UTC)
	validJSON, _ := json.Marshal(map[string]BlitzToken{
		"google": {
			Provider:    "google",
			AccessToken: "ya29.test",
			TokenType:   "Bearer",
			ExpiresAt:   expiry,
		},
	})

	tests := []struct {
		name      string
		env       map[string]string
		wantOK    bool
		wantErr   string
		wantToken string
	}{
		{name: "unset", env: nil, wantOK: false},
		{name: "valid google token", env: map[string]string{EnvBlitzOAuthTokens: string(validJSON)}, wantOK: true, wantToken: "ya29.test"},
		{name: "invalid json", env: map[string]string{EnvBlitzOAuthTokens: "{bad"}, wantOK: true, wantErr: "parse BLITZ_OAUTH_TOKENS"},
		{name: "missing provider", env: map[string]string{EnvBlitzOAuthTokens: `{"github":{"access_token":"gh"}}`}, wantOK: true, wantErr: "provider \"google\""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ts, ok, err := BlitzTokenSource(context.Background(), mapEnv(tc.env), nil, "")
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.wantOK {
				return
			}
			tok, err := ts.Token()
			if err != nil {
				t.Fatalf("Token() error: %v", err)
			}
			if tok.AccessToken != tc.wantToken {
				t.Fatalf("AccessToken = %q, want %q", tok.AccessToken, tc.wantToken)
			}
			if tok.TokenType != "Bearer" {
				t.Fatalf("TokenType = %q, want Bearer", tok.TokenType)
			}
			if !tok.Expiry.Equal(expiry) {
				t.Fatalf("Expiry = %v, want %v", tok.Expiry, expiry)
			}
		})
	}
}

func TestBlitzTokenSourceBroker(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer lease-xyz" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if got := r.URL.Query().Get("provider"); got != "google" {
			http.Error(w, "bad provider", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(BlitzToken{
			Provider:    "google",
			AccessToken: "ya29.broker",
			TokenType:   "Bearer",
			ExpiresAt:   time.Now().Add(10 * time.Minute),
		})
	}))
	t.Cleanup(srv.Close)

	env := mapEnv(map[string]string{
		EnvBlitzOAuthTokenURL:    srv.URL + "/oauth/token",
		EnvBlitzOAuthBrokerToken: "lease-xyz",
		EnvBlitzOAuthTokens:      `{"google":{"access_token":"ya29.stale"}}`,
	})
	ts, ok, err := BlitzTokenSource(context.Background(), env, srv.Client(), DefaultBlitzProvider)
	if err != nil || !ok {
		t.Fatalf("BlitzTokenSource() = (%v, %v), want ok and nil err", ok, err)
	}

	tok1, err := ts.Token()
	if err != nil {
		t.Fatalf("first Token() error: %v", err)
	}
	if tok1.AccessToken != "ya29.broker" {
		t.Fatalf("AccessToken = %q, want ya29.broker", tok1.AccessToken)
	}
	// Second call should hit cache.
	if _, err := ts.Token(); err != nil {
		t.Fatalf("second Token() error: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("broker calls = %d, want 1 (cached)", got)
	}
}
