package discovery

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
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Publisher is the port used to publish inventory changes to the platform.
type Publisher interface {
	PublishInventory(ctx context.Context, full bool, changed []resource.Resource, removed []string) error
}

// Module is a registered discovery module.
type Module struct {
	Discovery collector.Discovery
	Interval  time.Duration
	Enabled   bool
}

type moduleState struct {
	mod     Module
	trigger chan string
	mu      sync.Mutex
	status  collector.Status
}

// Manager orchestrates discovery modules.
type Manager struct {
	log       *zap.Logger
	inv       *Inventory
	publisher Publisher

	publishInterval time.Duration
	fullInterval    time.Duration

	mu        sync.Mutex
	modules   map[string]*moduleState
	listeners []event.Listener
	wg        sync.WaitGroup
	cancel    context.CancelFunc

	lastFull    time.Time
	needFull    bool
	pubMu       sync.Mutex
	lastPublish time.Time
	lastPubErr  error
}

// Options configure the manager.
type Options struct {
	PublishInterval     time.Duration
	FullPublishInterval time.Duration
}

// NewManager creates a discovery manager.
func NewManager(log *zap.Logger, inv *Inventory, pub Publisher, opts Options) *Manager {
	if opts.PublishInterval <= 0 {
		opts.PublishInterval = 15 * time.Second
	}
	if opts.FullPublishInterval <= 0 {
		opts.FullPublishInterval = 10 * time.Minute
	}
	return &Manager{
		log: log, inv: inv, publisher: pub,
		publishInterval: opts.PublishInterval, fullInterval: opts.FullPublishInterval,
		modules: map[string]*moduleState{}, needFull: true,
	}
}

// Inventory exposes the inventory (read-only use).
func (m *Manager) Inventory() *Inventory { return m.inv }

// Register adds a discovery module. Must be called before Start.
func (m *Manager) Register(mod Module) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	name := mod.Discovery.Name()
	if _, ok := m.modules[name]; ok {
		return fmt.Errorf("discovery module %q already registered", name)
	}
	if mod.Interval <= 0 {
		mod.Interval = time.Minute
	}
	st := collector.StateStopped
	if !mod.Enabled {
		st = collector.StateDisabled
	}
	m.modules[name] = &moduleState{mod: mod, trigger: make(chan string, 1),
		status: collector.Status{Name: name, Kind: "discovery", Interval: mod.Interval, State: st}}
	return nil
}

// Subscribe registers a resource event listener.
func (m *Manager) Subscribe(l event.Listener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners = append(m.listeners, l)
}

// Ordered is implemented by modules that must run after others in the
// initial pass (e.g. application detection depends on containers).
type Ordered interface {
	Order() int
}

func order(d collector.Discovery) int {
	if o, ok := d.(Ordered); ok {
		return o.Order()
	}
	return 0
}

// RunInitial performs one synchronous discovery pass over all enabled
// modules in a deterministic order honouring Ordered.
func (m *Manager) RunInitial(ctx context.Context) {
	mods := m.sortedModules()
	sort.SliceStable(mods, func(i, j int) bool { return order(mods[i].mod.Discovery) < order(mods[j].mod.Discovery) })
	for _, st := range mods {
		if st.mod.Enabled {
			m.discover(ctx, st, "startup")
		}
	}
}

// Start launches periodic + event-driven discovery and the publish loop.
func (m *Manager) Start(ctx context.Context) {
	ctx, m.cancel = context.WithCancel(ctx)
	for _, st := range m.sortedModules() {
		if !st.mod.Enabled {
			continue
		}
		m.wg.Add(1)
		go m.runModule(ctx, st)
		if w, ok := st.mod.Discovery.(collector.WatchableDiscovery); ok {
			m.wg.Add(1)
			go m.runWatch(ctx, st, w)
		}
	}
	if m.publisher != nil {
		m.wg.Add(1)
		go m.publishLoop(ctx)
	}
}

// Stop stops discovery and waits for goroutines.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
}

// Trigger requests an immediate discovery run for the module.
func (m *Manager) Trigger(module, reason string) {
	m.mu.Lock()
	st, ok := m.modules[module]
	m.mu.Unlock()
	if !ok {
		return
	}
	select {
	case st.trigger <- reason:
	default: // a run is already pending
	}
}

// RequestFullPublish forces the next publish to be a full snapshot (e.g.
// after re-enrollment or reconnect).
func (m *Manager) RequestFullPublish() {
	m.pubMu.Lock()
	m.needFull = true
	m.pubMu.Unlock()
}

// Statuses returns discovery module statuses.
func (m *Manager) Statuses() []collector.Status {
	out := []collector.Status{}
	for _, st := range m.sortedModules() {
		st.mu.Lock()
		out = append(out, st.status)
		st.mu.Unlock()
	}
	return out
}

// Capabilities collects capability reports from modules that implement it.
func (m *Manager) Capabilities(ctx context.Context) []collector.Capability {
	var out []collector.Capability
	for _, st := range m.sortedModules() {
		if cr, ok := st.mod.Discovery.(collector.CapabilityReporter); ok {
			out = append(out, cr.Capabilities(ctx)...)
		}
	}
	return out
}

// LastPublish returns the time and error of the last publish attempt.
func (m *Manager) LastPublish() (time.Time, error) {
	m.pubMu.Lock()
	defer m.pubMu.Unlock()
	return m.lastPublish, m.lastPubErr
}

func (m *Manager) sortedModules() []*moduleState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*moduleState, 0, len(m.modules))
	for _, st := range m.modules {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].mod.Discovery.Name() < out[j].mod.Discovery.Name() })
	return out
}

func (m *Manager) runModule(ctx context.Context, st *moduleState) {
	defer m.wg.Done()
	t := time.NewTicker(st.mod.Interval)
	defer t.Stop()
	var debounce <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.discover(ctx, st, "reconcile")
		case <-st.trigger:
			// Debounce bursts of events (e.g. docker compose up).
			if debounce == nil {
				debounce = time.After(750 * time.Millisecond)
			}
		case <-debounce:
			debounce = nil
			m.discover(ctx, st, "event")
		}
	}
}

func (m *Manager) runWatch(ctx context.Context, st *moduleState, w collector.WatchableDiscovery) {
	defer m.wg.Done()
	backoff := time.Second
	for {
		err := safeWatch(ctx, w, func(reason string) { m.Trigger(w.Name(), reason) })
		if ctx.Err() != nil {
			return
		}
		if err != nil && !errors.Is(err, collector.ErrUnavailable) {
			m.log.Debug("discovery watch ended", zap.String("module", w.Name()), zap.Error(err))
		}
		// Reconcile after a broken watch in case events were missed.
		m.Trigger(w.Name(), "watch-restart")
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 2*time.Minute {
			backoff *= 2
		}
	}
}

func (m *Manager) discover(ctx context.Context, st *moduleState, reason string) {
	timeout := st.mod.Interval
	if timeout > 2*time.Minute {
		timeout = 2 * time.Minute
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	found, err := safeDiscover(cctx, st.mod.Discovery)
	now := time.Now()

	st.mu.Lock()
	st.status.Runs++
	if err != nil {
		st.status.LastError = err.Error()
		if errors.Is(err, collector.ErrUnavailable) {
			st.status.State = collector.StateUnavailable
		} else {
			st.status.Failures++
			st.status.State = collector.StateDegraded
		}
	} else {
		st.status.State = collector.StateRunning
		st.status.LastError = ""
		st.status.LastSuccess = now
	}
	st.mu.Unlock()

	if err != nil {
		if errors.Is(err, collector.ErrUnavailable) {
			// The technology disappeared: its resources are gone.
			found = nil
		} else {
			if ctx.Err() == nil {
				m.log.Warn("discovery failed", zap.String("module", st.mod.Discovery.Name()), zap.String("reason", reason), zap.Error(err))
			}
			// Keep the previous inventory on transient errors.
			return
		}
	}

	events := m.inv.Reconcile(st.mod.Discovery.Name(), found, now)
	if len(events) == 0 {
		return
	}
	m.log.Debug("inventory changed", zap.String("module", st.mod.Discovery.Name()), zap.Int("events", len(events)), zap.String("reason", reason))
	m.mu.Lock()
	listeners := append([]event.Listener(nil), m.listeners...)
	m.mu.Unlock()
	for _, ev := range events {
		for _, l := range listeners {
			l.OnResourceEvent(ev)
		}
	}
}

func (m *Manager) publishLoop(ctx context.Context) {
	defer m.wg.Done()
	t := time.NewTicker(m.publishInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.PublishNow(ctx)
		}
	}
}

// PublishNow publishes pending inventory changes (or a full snapshot when due).
func (m *Manager) PublishNow(ctx context.Context) {
	m.pubMu.Lock()
	full := m.needFull || time.Since(m.lastFull) > m.fullInterval
	m.pubMu.Unlock()
	if !full && !m.inv.HasPending() {
		return
	}
	changed, removed := m.inv.Delta(full)
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err := m.publisher.PublishInventory(pctx, full, changed, removed)
	cancel()

	m.pubMu.Lock()
	m.lastPublish = time.Now()
	m.lastPubErr = err
	if err == nil && full {
		m.needFull = false
		m.lastFull = time.Now()
	}
	m.pubMu.Unlock()
	if err != nil {
		m.log.Debug("inventory publish failed; will retry", zap.Error(err))
		return
	}
	m.inv.MarkPublished(changed, removed)
}

func safeDiscover(ctx context.Context, d collector.Discovery) (res []resource.Resource, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("discovery panic: %v\n%s", r, debug.Stack())
		}
	}()
	return d.Discover(ctx)
}

func safeWatch(ctx context.Context, w collector.WatchableDiscovery, trigger func(string)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("watch panic: %v", r)
		}
	}()
	return w.Watch(ctx, trigger)
}
