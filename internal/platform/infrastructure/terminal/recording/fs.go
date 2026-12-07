// Package recording stores terminal session recordings on a filesystem
// (a local disk or a shared volume mounted on every API replica).
package recording

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]{0,255}$`)

// FS is a filesystem RecordingStore rooted at Dir.
type FS struct{ Dir string }

var _ port.RecordingStore = FS{}

func (f FS) path(key string) (string, error) {
	if !keyRe.MatchString(key) || strings.Contains(key, "..") {
		return "", fmt.Errorf("%w: invalid recording key", domain.ErrInvalid)
	}
	return filepath.Join(f.Dir, filepath.FromSlash(key)), nil
}

// Create implements port.RecordingStore.
func (f FS) Create(_ context.Context, key string) (io.WriteCloser, error) {
	p, err := f.path(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return nil, err
	}
	return os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
}

// Open implements port.RecordingStore.
func (f FS) Open(_ context.Context, key string) (io.ReadCloser, int64, error) {
	p, err := f.path(key)
	if err != nil {
		return nil, 0, err
	}
	fh, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, fmt.Errorf("%w: recording file is missing (recordings are stored on the API replica's disk: terminal.recordings_dir)", domain.ErrNotFound)
	}
	if err != nil {
		return nil, 0, err
	}
	st, err := fh.Stat()
	if err != nil {
		_ = fh.Close()
		return nil, 0, err
	}
	return fh, st.Size(), nil
}

// Delete implements port.RecordingStore.
func (f FS) Delete(_ context.Context, key string) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
