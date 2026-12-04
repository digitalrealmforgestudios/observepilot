// Package credential stores CLI tokens in the OS keyring (macOS Keychain,
// Windows Credential Manager, Secret Service on Linux) with a 0600 file
// fallback for headless systems (AGENTS.md §18.1 "Secure OS credential storage").
package credential

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

const service = "observepilot-cli"

// Token is a stored login.
type Token struct {
	APIURL       string    `json:"api_url"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
	Issuer       string    `json:"issuer,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	Mode         string    `json:"mode"` // oidc | dev
}

// ErrNotLoggedIn is returned when no credential exists.
var ErrNotLoggedIn = errors.New("not logged in; run `observe login`")

// Store persists tokens per API URL.
type Store struct {
	dir string
}

// New creates a store with the file fallback in dir.
func New(dir string) *Store { return &Store{dir: dir} }

func (s *Store) file(apiURL string) string {
	return filepath.Join(s.dir, "credentials", sanitize(apiURL)+".json")
}

// Save stores the token, preferring the OS keyring.
func (s *Store) Save(t Token) (string, error) {
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	if err := keyring.Set(service, t.APIURL, string(b)); err == nil {
		_ = os.Remove(s.file(t.APIURL))
		return "OS keyring", nil
	}
	path := s.file(t.APIURL)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, b, 0o600)
}

// Load returns the stored token.
func (s *Store) Load(apiURL string) (Token, error) {
	var t Token
	if v, err := keyring.Get(service, apiURL); err == nil {
		return t, json.Unmarshal([]byte(v), &t)
	}
	b, err := os.ReadFile(s.file(apiURL))
	if errors.Is(err, os.ErrNotExist) {
		return t, ErrNotLoggedIn
	}
	if err != nil {
		return t, err
	}
	return t, json.Unmarshal(b, &t)
}

// Delete removes the stored token.
func (s *Store) Delete(apiURL string) error {
	_ = keyring.Delete(service, apiURL)
	err := os.Remove(s.file(apiURL))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func sanitize(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			out = append(out, r)
		} else {
			out = append(out, '_')
		}
	}
	return string(out)
}
