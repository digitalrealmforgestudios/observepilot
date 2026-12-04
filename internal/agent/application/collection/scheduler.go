// Package collection implements the collector registry and the scheduler that
// runs metric collectors with independent lifecycles (AGENTS.md §9, §20).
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

// Registration describes a schedulable metric collector.
type Registration struct {
	Collector collector.MetricCollector
	Interval  time.Duration
	Enabled   bool
	// Timeout bounds a single Collect call. Defaults to the interval.
	Timeout time.Duration
}

type entry struct {
	reg    Registration
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	status collector.Status
}

// Scheduler runs metric collectors in isolated goroutines. A failing or
// panicking collector is recorded but never affects other collectors.
type Scheduler struct {
	log     *zap.Logger
	mu      sync.Mutex
	entries map[string]*entry
	parent  context.Context
	running bool

	onSuccess func(name string, at time.Time)
}

// NewScheduler creates an empty scheduler.
func NewScheduler(log *zap.Logger) *Scheduler {
	return &Scheduler{log: log, entries: map[string]*entry{}}
}

// OnSuccess registers a callback invoked after every successful collection.
func (s *Scheduler) OnSuccess(fn func(name string, at time.Time)) { s.onSuccess = fn }

// Register adds a collector. Registering a duplicate name returns an error.
func (s *Scheduler) Register(reg Registration) error {
	if reg.Collector == nil {
		return errors.New("nil collector")
	}
	if reg.Interval <= 0 {
		reg.Interval = 30 * time.Second
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name := reg.Collector.Name()
	if _, ok := s.entries[name]; ok {
		return fmt.Errorf("collector %q already registered", name)
	}
	e := &entry{reg: reg, status: collector.Status{Name: name, Kind: "metric", Interval: reg.Interval, State: collector.StateStopped}}
	if !reg.Enabled {
		e.status.State = collector.StateDisabled
	}
	s.entries[name] = e
	if s.running && reg.Enabled {
		s.startLocked(e)
	}
	return nil
}

// Start launches all enabled collectors.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parent = ctx
	s.running = true
	for _, e := range s.entries {
		if e.reg.Enabled {
			s.startLocked(e)
		}
	}
}

// Stop stops all collectors and waits for them to exit.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	s.running = false
	var waits []chan struct{}
	for _, e := range s.entries {
		if e.cancel != nil {
			e.cancel()
			waits = append(waits, e.done)
			e.cancel = nil
		}
	}
	s.mu.Unlock()
	for _, w := range waits {
		<-w
	}
}

// StartCollector starts a single collector independently.
func (s *Scheduler) StartCollector(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[name]
	if !ok {
		return fmt.Errorf("unknown collector %q", name)
	}
	e.reg.Enabled = true
	if s.running && e.cancel == nil {
		s.startLocked(e)
	}
	return nil
}

// StopCollector stops a single collector independently.
func (s *Scheduler) StopCollector(name string) error {
	s.mu.Lock()
	e, ok := s.entries[name]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("unknown collector %q", name)
	}
	e.reg.Enabled = false
	cancel, done := e.cancel, e.done
	e.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	e.mu.Lock()
	e.status.State = collector.StateDisabled
	e.mu.Unlock()
	return nil
}

// Reconfigure changes enablement and interval of a collector at runtime.
func (s *Scheduler) Reconfigure(name string, enabled bool, interval time.Duration) error {
	s.mu.Lock()
	e, ok := s.entries[name]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("unknown collector %q", name)
	}
	changed := interval > 0 && interval != e.reg.Interval
	if interval > 0 {
		e.reg.Interval = interval
	}
	e.mu.Lock()
	e.status.Interval = e.reg.Interval
	e.mu.Unlock()
	s.mu.Unlock()

	if !enabled {
		return s.StopCollector(name)
	}
	if changed {
		_ = s.StopCollector(name)
	}
	return s.StartCollector(name)
}

// Names returns registered collector names.
func (s *Scheduler) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.entries))
	for n := range s.entries {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Statuses returns a snapshot of all collector statuses.
func (s *Scheduler) Statuses() []collector.Status {
	s.mu.Lock()
	entries := make([]*entry, 0, len(s.entries))
	for _, e := range s.entries {
		entries = append(entries, e)
	}
	s.mu.Unlock()
	out := make([]collector.Status, 0, len(entries))
	for _, e := range entries {
		e.mu.Lock()
		out = append(out, e.status)
		e.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Scheduler) startLocked(e *entry) {
	ctx, cancel := context.WithCancel(s.parent)
	e.cancel = cancel
	e.done = make(chan struct{})
	e.mu.Lock()
	e.status.State = collector.StateRunning
	e.mu.Unlock()
	go s.loop(ctx, e, e.done)
}

func (s *Scheduler) loop(ctx context.Context, e *entry, done chan struct{}) {
	defer close(done)
	interval := e.reg.Interval
	// Spread the first run a little to avoid thundering start-up.
	s.runOnce(ctx, e)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.mu.Lock()
			if e.status.State != collector.StateDisabled {
				e.status.State = collector.StateStopped
			}
			e.mu.Unlock()
			return
		case <-t.C:
			s.runOnce(ctx, e)
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context, e *entry) {
	timeout := e.reg.Timeout
	if timeout <= 0 {
		timeout = e.reg.Interval
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	err := safeCollect(cctx, e.reg.Collector)
	now := time.Now()

	e.mu.Lock()
	e.status.Runs++
	switch {
	case err == nil:
		e.status.State = collector.StateRunning
		e.status.LastError = ""
		e.status.LastSuccess = now
	case errors.Is(err, collector.ErrUnavailable):
		e.status.State = collector.StateUnavailable
		e.status.LastError = err.Error()
	case ctx.Err() != nil:
		// shutting down; not a failure
	default:
		e.status.Failures++
		e.status.LastError = err.Error()
		if e.status.LastSuccess.IsZero() || now.Sub(e.status.LastSuccess) > 3*e.reg.Interval {
			e.status.State = collector.StateFailed
		} else {
			e.status.State = collector.StateDegraded
		}
	}
	e.mu.Unlock()

	if err == nil {
		if s.onSuccess != nil {
			s.onSuccess(e.reg.Collector.Name(), now)
		}
	} else if ctx.Err() == nil && !errors.Is(err, collector.ErrUnavailable) {
		s.log.Warn("collector failed", zap.String("collector", e.reg.Collector.Name()), zap.Error(err))
	}
}

// safeCollect isolates panics so a buggy collector cannot crash the agent.
func safeCollect(ctx context.Context, c collector.MetricCollector) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("collector panic: %v\n%s", r, debug.Stack())
		}
	}()
	return c.Collect(ctx)
}
