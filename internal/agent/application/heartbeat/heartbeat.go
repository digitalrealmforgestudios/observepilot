// Package heartbeat implements the agent heartbeat loop (AGENTS.md §11).
package heartbeat

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// StatusProvider builds the heartbeat payload from the live agent state.
type StatusProvider func() contract.HeartbeatRequest

// ResponseHandler reacts to control-plane instructions in heartbeat responses.
type ResponseHandler func(ctx context.Context, resp contract.HeartbeatResponse)

// Service sends heartbeats periodically.
type Service struct {
	log      *zap.Logger
	client   control.PlatformClient
	identity *control.Identity
	interval time.Duration
	status   StatusProvider
	handle   ResponseHandler

	mu       sync.Mutex
	last     time.Time
	lastErr  error
	failures int
}

// New creates the heartbeat service.
func New(log *zap.Logger, client control.PlatformClient, identity *control.Identity, interval time.Duration, status StatusProvider, handle ResponseHandler) *Service {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &Service{log: log, client: client, identity: identity, interval: interval, status: status, handle: handle}
}

// Run sends heartbeats until ctx is done. It waits for enrollment first.
func (s *Service) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-s.identity.Ready():
	}
	t := time.NewTicker(s.interval)
	defer t.Stop()
	s.beat(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.beat(ctx)
		}
	}
}

// Last returns the time of the last successful heartbeat and the last error.
func (s *Service) Last() (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.lastErr
}

func (s *Service) beat(ctx context.Context) {
	creds, ok := s.identity.Current()
	if !ok {
		return
	}
	req := s.status()
	req.SentAt = time.Now().UTC()
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	resp, err := s.client.Heartbeat(cctx, creds, req)
	cancel()

	s.mu.Lock()
	s.lastErr = err
	if err == nil {
		s.last = time.Now()
		s.failures = 0
	} else {
		s.failures++
	}
	failures := s.failures
	s.mu.Unlock()

	if err != nil {
		if errors.Is(err, control.ErrUnauthorized) {
			s.log.Error("platform rejected agent credential", zap.Error(err))
		} else if failures == 1 || failures%10 == 0 {
			s.log.Warn("heartbeat failed; local collection continues", zap.Error(err), zap.Int("consecutive_failures", failures))
		}
		return
	}
	if s.handle != nil {
		s.handle(ctx, resp)
	}
}
