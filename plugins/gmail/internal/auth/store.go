// Package auth handles Google OAuth 2.0 PKCE authentication and secure token storage.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/retail-cortex/blitz-plugins/plugins/gmail/internal/config"
	"golang.org/x/oauth2"
)

// ErrTokenNotFound is returned when no stored token exists for an account.
var ErrTokenNotFound = errors.New("oauth token not found")

// TokenStore persists OAuth tokens per account outside the workspace.
type TokenStore interface {
	Load(account string) (*oauth2.Token, error)
	Save(account string, tok *oauth2.Token) error
	Delete(account string) error
	Path(account string) (string, error)
}

// FileTokenStore stores OAuth tokens in <baseDir>/<account>.json with 0700 dir
// and atomic 0600 file permissions.
type FileTokenStore struct {
	baseDir string
}

// DefaultTokenDir returns $XDG_CONFIG_HOME/blitz-gmail/tokens, falling back to
// ~/.config/blitz-gmail/tokens.
func DefaultTokenDir(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "blitz-gmail", "tokens"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for token store: %w", err)
	}
	return filepath.Join(home, ".config", "blitz-gmail", "tokens"), nil
}

// NewFileTokenStore creates a FileTokenStore rooted at baseDir.
func NewFileTokenStore(baseDir string) *FileTokenStore {
	return &FileTokenStore{baseDir: baseDir}
}

// Path returns the validated token file path for account.
func (s *FileTokenStore) Path(account string) (string, error) {
	if err := config.ValidateAccount(account); err != nil {
		return "", err
	}
	if strings.TrimSpace(s.baseDir) == "" {
		return "", fmt.Errorf("token store base directory is empty")
	}
	return filepath.Join(s.baseDir, account+".json"), nil
}

// Load reads the OAuth token for account.
func (s *FileTokenStore) Load(account string) (*oauth2.Token, error) {
	p, err := s.Path(account)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrTokenNotFound
		}
		return nil, fmt.Errorf("read token file: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, fmt.Errorf("decode token file: %w", err)
	}
	return &tok, nil
}

// Save writes tok atomically with 0600 permissions inside a 0700 directory.
func (s *FileTokenStore) Save(account string, tok *oauth2.Token) error {
	if tok == nil {
		return fmt.Errorf("cannot save nil token")
	}
	p, err := s.Path(account)
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create token directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("set token directory permissions: %w", err)
	}
	encoded, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return fmt.Errorf("encode token: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".token-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp token file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set temp token permissions: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp token file: %w", err)
	}
	if err := os.Rename(tmpName, p); err != nil {
		return fmt.Errorf("commit token file: %w", err)
	}
	cleanup = false
	return nil
}

// Delete removes the stored token for account if it exists.
func (s *FileTokenStore) Delete(account string) error {
	p, err := s.Path(account)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete token file: %w", err)
	}
	return nil
}
