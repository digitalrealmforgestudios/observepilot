package collection

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
)

// Supervisor manages long-running lifecycle collectors (log tailers, event
// watchers). It periodically checks Health and restarts failed collectors
// with exponential backoff. Each collector is fully independent.
type Supervisor struct {
	log           *zap.Logger
	checkInterval time.Duration
	maxBackoff    time.Duration

	mu      sync.Mutex
	items   map[string]*supervised
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
}

type supervised struct {
	c       collector.Collector
	kind    string
	mu      sync.Mutex
	status  collector.Status
	running bool
	backoff time.Duration
	nextTry time.Time
}

// NewSupervisor creates a supervisor.
func NewSupervisor(log *zap.Logger) *Supervisor {
	return &Supervisor{log: log, checkInterval: 15 * time.Second, maxBackoff: 5 * time.Minute, items: map[string]*supervised{}}
}

// Add registers a lifecycle collector. If the supervisor is already running
// the collector is started immediately.
func (s *Supervisor) Add(ctx context.Context, c collector.Collector, kind string) error {
	s.mu.Lock()
	if _, ok := s.items[c.Name()]; ok {
		s.mu.Unlock()
		return fmt.Errorf("collector %q already supervised", c.Name())
	}
	it := &supervised{c: c, kind: kind, status: collector.Status{Name: c.Name(), Kind: kind, State: collector.StateStopped}}
	s.items[c.Name()] = it
	started := s.started
	s.mu.Unlock()
	if started {
		s.startItem(ctx, it)
	}
	return nil
}

// Remove stops and unregisters a collector.
func (s *Supervisor) Remove(ctx context.Context, name string) {
	s.mu.Lock()
	it, ok := s.items[name]
	delete(s.items, name)
	s.mu.Unlock()
	if ok {
		s.stopItem(ctx, it)
	}
}

// Start starts all collectors and the health-check loop.
func (s *Supervisor) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	ctx, s.cancel = context.WithCancel(ctx)
	items := s.snapshot()
	s.mu.Unlock()
	for _, it := range items {
		s.startItem(ctx, it)
	}
	s.wg.Add(1)
	go s.watch(ctx)
}

// Stop stops all collectors.
func (s *Supervisor) Stop(ctx context.Context) {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.started = false
	items := s.snapshot()
	s.mu.Unlock()
	s.wg.Wait()
	for _, it := range items {
		s.stopItem(ctx, it)
	}
}

// Statuses returns the health of all supervised collectors.
func (s *Supervisor) Statuses() []collector.Status {
	s.mu.Lock()
	items := s.snapshot()
	s.mu.Unlock()
	out := make([]collector.Status, 0, len(items))
	for _, it := range items {
		it.mu.Lock()
		out = append(out, it.status)
		it.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Supervisor) snapshot() []*supervised {
	out := make([]*supervised, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it)
	}
	return out
}

func (s *Supervisor) watch(ctx context.Context) {
	defer s.wg.Done()
	t := time.NewTicker(s.checkInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.mu.Lock()
			items := s.snapshot()
			s.mu.Unlock()
			for _, it := range items {
				s.check(ctx, it)
			}
		}
	}
}

func (s *Supervisor) check(ctx context.Context, it *supervised) {
	it.mu.Lock()
	running := it.running
	nextTry := it.nextTry
	it.mu.Unlock()

	if !running {
		if time.Now().After(nextTry) {
			s.startItem(ctx, it)
		}
		return
	}
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := safeHealth(hctx, it.c)
	cancel()
	it.mu.Lock()
	it.status.Runs++
	if err == nil {
		it.status.State = collector.StateRunning
		it.status.LastError = ""
		it.status.LastSuccess = time.Now()
		it.backoff = 0
		it.mu.Unlock()
		return
	}
	it.status.Failures++
	it.status.LastError = err.Error()
	it.status.State = collector.StateFailed
	it.mu.Unlock()
	s.log.Warn("collector unhealthy; restarting", zap.String("collector", it.c.Name()), zap.Error(err))
	s.stopItem(ctx, it)
	s.scheduleRetry(it)
}

func (s *Supervisor) startItem(ctx context.Context, it *supervised) {
	err := safeStart(ctx, it.c)
	it.mu.Lock()
	defer it.mu.Unlock()
	if err != nil {
		it.running = false
		it.status.Failures++
		it.status.LastError = err.Error()
		if errors.Is(err, collector.ErrUnavailable) {
			it.status.State = collector.StateUnavailable
		} else {
			it.status.State = collector.StateFailed
			s.log.Warn("collector failed to start", zap.String("collector", it.c.Name()), zap.Error(err))
		}
		it.backoff = nextBackoff(it.backoff, s.maxBackoff)
		it.nextTry = time.Now().Add(it.backoff)
		return
	}
	it.running = true
	it.status.State = collector.StateRunning
	it.status.LastSuccess = time.Now()
	it.status.LastError = ""
}

func (s *Supervisor) stopItem(ctx context.Context, it *supervised) {
	it.mu.Lock()
	wasRunning := it.running
	it.running = false
	it.mu.Unlock()
	if !wasRunning {
		return
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := safeStop(sctx, it.c); err != nil {
		s.log.Debug("collector stop error", zap.String("collector", it.c.Name()), zap.Error(err))
	}
	it.mu.Lock()
	if it.status.State == collector.StateRunning {
		it.status.State = collector.StateStopped
	}
	it.mu.Unlock()
}

func (s *Supervisor) scheduleRetry(it *supervised) {
	it.mu.Lock()
	defer it.mu.Unlock()
	it.backoff = nextBackoff(it.backoff, s.maxBackoff)
	it.nextTry = time.Now().Add(it.backoff)
}

func nextBackoff(cur, max time.Duration) time.Duration {
	if cur <= 0 {
		return 5 * time.Second
	}
	cur *= 2
	if cur > max {
		return max
	}
	return cur
}

func safeStart(ctx context.Context, c collector.Collector) (err error) {
	defer recoverInto(&err)
	return c.Start(ctx)
}

func safeStop(ctx context.Context, c collector.Collector) (err error) {
	defer recoverInto(&err)
	return c.Stop(ctx)
}

func safeHealth(ctx context.Context, c collector.Collector) (err error) {
	defer recoverInto(&err)
	return c.Health(ctx)
}

func recoverInto(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
	}
}
