// Package messaging provides single-process implementations of the bus,
// presence, rate limiter and locker ports, used when Redis is not configured
// (development / single replica deployments).
package messaging

import (
	"context"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

// Local implements port.Bus, port.Presence, port.RateLimiter and port.Locker in memory.
type Local struct {
	mu       sync.Mutex
	subs     []chan port.AgentCommand
	presence map[string]time.Time
	windows  map[string]windowCount
	locks    map[string]time.Time
}

type windowCount struct {
	sec int64
	n   int
}

// NewLocal creates the in-process implementation.
func NewLocal() *Local {
	return &Local{presence: map[string]time.Time{}, windows: map[string]windowCount{}, locks: map[string]time.Time{}}
}

// Publish implements port.Bus.
func (l *Local) Publish(_ context.Context, msg port.AgentCommand) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.subs {
		select {
		case s <- msg:
		default:
		}
	}
	return nil
}

// Subscribe implements port.Bus.
func (l *Local) Subscribe(ctx context.Context) (<-chan port.AgentCommand, error) {
	ch := make(chan port.AgentCommand, 64)
	l.mu.Lock()
	l.subs = append(l.subs, ch)
	l.mu.Unlock()
	go func() {
		<-ctx.Done()
		l.mu.Lock()
		defer l.mu.Unlock()
		for i, s := range l.subs {
			if s == ch {
				l.subs = append(l.subs[:i], l.subs[i+1:]...)
				close(ch)
				break
			}
		}
	}()
	return ch, nil
}

// Touch implements port.Presence.
func (l *Local) Touch(_ context.Context, agentID string, at time.Time) error {
	l.mu.Lock()
	l.presence[agentID] = at
	l.mu.Unlock()
	return nil
}

// LastSeen implements port.Presence.
func (l *Local) LastSeen(_ context.Context, agentID string) (time.Time, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.presence[agentID]
	return t, ok, nil
}

// Allow implements port.RateLimiter.
func (l *Local) Allow(_ context.Context, key string, perSecond int) (bool, error) {
	now := time.Now().Unix()
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.windows[key]
	if w.sec != now {
		w = windowCount{sec: now}
	}
	w.n++
	l.windows[key] = w
	return w.n <= perSecond, nil
}

// TryLock implements port.Locker (always succeeds within one process).
func (l *Local) TryLock(_ context.Context, name string, ttl time.Duration) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.locks[name] = time.Now().Add(ttl)
	return true, nil
}

// Unlock implements port.Locker.
func (l *Local) Unlock(_ context.Context, name string) error {
	l.mu.Lock()
	delete(l.locks, name)
	l.mu.Unlock()
	return nil
}
