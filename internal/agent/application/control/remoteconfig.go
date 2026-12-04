package control

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ConfigApplier applies a remote configuration to the running agent.
type ConfigApplier func(rc contract.RemoteConfig) error

// RemoteConfigService fetches, caches and applies remote configuration.
// The last applied config is cached on disk so it survives restarts while
// the platform is unreachable.
type RemoteConfigService struct {
	log      *zap.Logger
	client   PlatformClient
	identity *Identity
	apply    ConfigApplier
	cache    string

	mu      sync.Mutex
	current *contract.RemoteConfig
}

// NewRemoteConfigService creates the service. cacheFile may be empty.
func NewRemoteConfigService(log *zap.Logger, client PlatformClient, identity *Identity, apply ConfigApplier, cacheFile string) *RemoteConfigService {
	return &RemoteConfigService{log: log, client: client, identity: identity, apply: apply, cache: cacheFile}
}

// Version returns the applied config version (0 if none).
func (s *RemoteConfigService) Version() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return 0
	}
	return s.current.Version
}

// Current returns the applied config.
func (s *RemoteConfigService) Current() *contract.RemoteConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// LoadCached applies the cached configuration, if present.
func (s *RemoteConfigService) LoadCached() {
	if s.cache == "" {
		return
	}
	b, err := os.ReadFile(s.cache)
	if err != nil {
		return
	}
	var rc contract.RemoteConfig
	if json.Unmarshal(b, &rc) != nil {
		return
	}
	if err := s.applyConfig(rc, false); err != nil {
		s.log.Warn("cached remote config invalid", zap.Error(err))
	}
}

// Sync fetches the remote configuration when its version differs from the applied one.
func (s *RemoteConfigService) Sync(ctx context.Context, wantVersion int64) error {
	if wantVersion != 0 && wantVersion == s.Version() {
		return nil
	}
	creds, ok := s.identity.Current()
	if !ok {
		return ErrNotEnrolled
	}
	rc, err := s.client.FetchConfig(ctx, creds)
	if err != nil {
		return err
	}
	if rc.Version == s.Version() {
		return nil
	}
	return s.applyConfig(rc, true)
}

func (s *RemoteConfigService) applyConfig(rc contract.RemoteConfig, persist bool) error {
	if err := s.apply(rc); err != nil {
		return err
	}
	s.mu.Lock()
	s.current = &rc
	s.mu.Unlock()
	s.log.Info("remote configuration applied", zap.Int64("version", rc.Version))
	if persist && s.cache != "" {
		if b, err := json.Marshal(rc); err == nil {
			_ = os.MkdirAll(filepath.Dir(s.cache), 0o750)
			_ = os.WriteFile(s.cache, b, 0o600)
		}
	}
	return nil
}
