// Package upgrade implements opt-in agent self-upgrade (AGENTS.md Phase 9).
// The binary is downloaded from the URL advertised by the platform, verified
// against its SHA-256 checksum, atomically swapped in place and the process
// exits so the service manager restarts it with the new version.
package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"go.uber.org/zap"

	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
)

// Upgrader implements runtime.Upgrader.
type Upgrader struct {
	log      *zap.Logger
	enabled  bool
	client   appcontrol.PlatformClient
	identity *appcontrol.Identity
	http     *http.Client
	current  string
	exit     func(code int)

	mu       sync.Mutex
	inFlight bool
}

// New creates the upgrader. When disabled, Check only logs availability.
func New(log *zap.Logger, enabled bool, client appcontrol.PlatformClient, identity *appcontrol.Identity, httpClient *http.Client, current string) *Upgrader {
	return &Upgrader{log: log, enabled: enabled, client: client, identity: identity, http: httpClient, current: current, exit: os.Exit}
}

// Check upgrades to desired if enabled.
func (u *Upgrader) Check(ctx context.Context, desired string) error {
	if desired == "" || desired == u.current {
		return nil
	}
	if !u.enabled {
		u.log.Info("agent upgrade available (auto-upgrade disabled)", zap.String("current", u.current), zap.String("desired", desired))
		return nil
	}
	u.mu.Lock()
	if u.inFlight {
		u.mu.Unlock()
		return nil
	}
	u.inFlight = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.inFlight = false; u.mu.Unlock() }()

	creds, ok := u.identity.Current()
	if !ok {
		return appcontrol.ErrNotEnrolled
	}
	info, err := u.client.UpgradeInfo(ctx, creds)
	if err != nil {
		return err
	}
	if info == nil || info.Version != desired {
		return nil
	}
	if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		return fmt.Errorf("upgrade artifact is for %s/%s", info.OS, info.Arch)
	}
	if len(info.SHA256) != 64 {
		return errors.New("upgrade artifact has no valid sha256 checksum; refusing to install")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	tmp := exe + ".new"
	if err := u.download(ctx, info.URL, tmp, info.SHA256); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace binary: %w (agent may lack write permission to %s)", err, exe)
	}
	u.log.Info("agent upgraded; restarting", zap.String("from", u.current), zap.String("to", info.Version))
	u.exit(0) // service manager restarts the new binary (Restart=always)
	return nil
}

func (u *Upgrader) download(ctx context.Context, url, dst, wantSHA string) error {
	if !strings.HasPrefix(url, "https://") {
		return errors.New("upgrade URL must use https")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := u.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 512<<20)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, wantSHA) {
		return fmt.Errorf("checksum mismatch: got %s want %s", got, wantSHA)
	}
	return nil
}
