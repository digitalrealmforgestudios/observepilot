package system

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
)

// FileCredentialStore stores the agent identity as a 0600 JSON file in the
// agent data directory. The directory itself is created 0700.
type FileCredentialStore struct {
	Path string
}

// NewFileCredentialStore creates the store in dataDir.
func NewFileCredentialStore(dataDir string) *FileCredentialStore {
	return &FileCredentialStore{Path: filepath.Join(dataDir, "credentials.json")}
}

// Load implements CredentialStore. A missing file returns empty credentials.
func (s *FileCredentialStore) Load() (*appcontrol.Credentials, error) {
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return &appcontrol.Credentials{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	var c appcontrol.Credentials
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}
	return &c, nil
}

// Save implements CredentialStore using an atomic rename.
func (s *FileCredentialStore) Save(c appcontrol.Credentials) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// Delete implements CredentialStore.
func (s *FileCredentialStore) Delete() error {
	err := os.Remove(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
