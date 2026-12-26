package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestFileTokenStorePermissionsAndTraversal(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "tokens")
	store := NewFileTokenStore(dir)

	tok := &oauth2.Token{
		AccessToken:  "access-123",
		RefreshToken: "refresh-456",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour).Truncate(time.Second),
	}
	if err := store.Save("work", tok); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	p, err := store.Path("work")
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token file perm = %o, want 0600", perm)
	}

	got, err := store.Load("work")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.AccessToken != tok.AccessToken || got.RefreshToken != tok.RefreshToken {
		t.Fatalf("Load() mismatch: got %+v, want %+v", got, tok)
	}

	if _, err := store.Path("../escape"); err == nil {
		t.Fatalf("expected path traversal error")
	}

	if err := store.Delete("work"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Load("work"); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("Load() after Delete() err = %v, want ErrTokenNotFound", err)
	}
}

func TestAuthenticatorLoginAndRefreshPersistence(t *testing.T) {
	t.Parallel()

	var gotGrant string
	var gotVerifier string
	var revokedToken string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/token":
			gotGrant = r.Form.Get("grant_type")
			gotVerifier = r.Form.Get("code_verifier")
			w.Header().Set("Content-Type", "application/json")
			access := "tok-initial"
			if gotGrant == "refresh_token" {
				access = "tok-refreshed"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  access,
				"refresh_token": "ref-abc",
				"token_type":    "Bearer",
				"expires_in":    3600,
			})
		case "/revoke":
			revokedToken = r.Form.Get("token")
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	store := NewFileTokenStore(filepath.Join(t.TempDir(), "tokens"))
	a := NewAuthenticator(store)
	a.HTTP = srv.Client()
	a.RevokeURL = srv.URL + "/revoke"

	oauthCfg := &oauth2.Config{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		Scopes:       []string{ScopeModify},
		Endpoint: oauth2.Endpoint{
			AuthURL:  srv.URL + "/auth",
			TokenURL: srv.URL + "/token",
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tok, err := a.Login(ctx, LoginOptions{
		Account:   "default",
		Config:    oauthCfg,
		NoBrowser: true,
		OnListen: func(rawAuthURL string) {
			go func() {
				u, err := url.Parse(rawAuthURL)
				if err != nil {
					return
				}
				q := u.Query()
				redir := q.Get("redirect_uri")
				state := q.Get("state")
				resp, err := http.Get(redir + "?code=auth-code&state=" + url.QueryEscape(state))
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
		},
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if tok.AccessToken != "tok-initial" {
		t.Fatalf("AccessToken = %q, want tok-initial", tok.AccessToken)
	}
	if gotVerifier == "" {
		t.Fatalf("expected PKCE code_verifier to be sent")
	}

	// Expire token to trigger refresh persistence.
	tok.Expiry = time.Now().Add(-time.Hour)
	if err := store.Save("default", tok); err != nil {
		t.Fatalf("Save expired token error = %v", err)
	}
	ts, err := a.TokenSource(ctx, "default", oauthCfg)
	if err != nil {
		t.Fatalf("TokenSource() error = %v", err)
	}
	refreshed, err := ts.Token()
	if err != nil {
		t.Fatalf("ts.Token() error = %v", err)
	}
	if refreshed.AccessToken != "tok-refreshed" {
		t.Fatalf("refreshed AccessToken = %q, want tok-refreshed", refreshed.AccessToken)
	}
	persisted, err := store.Load("default")
	if err != nil {
		t.Fatalf("Load persisted error = %v", err)
	}
	if persisted.AccessToken != "tok-refreshed" {
		t.Fatalf("persisted AccessToken = %q, want tok-refreshed", persisted.AccessToken)
	}

	revoked, err := a.Logout(ctx, "default", true)
	if err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if !revoked || revokedToken != "ref-abc" {
		t.Fatalf("revoked=%v token=%q, want true/ref-abc", revoked, revokedToken)
	}
}

func TestAuthenticatorLoginStateMismatch(t *testing.T) {
	t.Parallel()

	store := NewFileTokenStore(filepath.Join(t.TempDir(), "tokens"))
	a := NewAuthenticator(store)
	oauthCfg := &oauth2.Config{
		ClientID: "id",
		Endpoint: oauth2.Endpoint{AuthURL: "https://example.com/auth", TokenURL: "https://example.com/token"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := a.Login(ctx, LoginOptions{
		Account:   "default",
		Config:    oauthCfg,
		NoBrowser: true,
		OnListen: func(rawAuthURL string) {
			go func() {
				u, _ := url.Parse(rawAuthURL)
				redir := u.Query().Get("redirect_uri")
				resp, err := http.Get(redir + "?code=auth-code&state=wrong-state")
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
		},
	})
	if err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error, got %v", err)
	}
}
