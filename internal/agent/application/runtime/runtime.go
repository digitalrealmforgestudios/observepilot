// Package runtime is the agent lifecycle manager. It starts and stops the
// discovery manager, collectors, telemetry pipeline and control-plane loops
// in the right order and keeps local collection running regardless of
// platform availability (AGENTS.md §8, §20).
package runtime

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/collection"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/discovery"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/heartbeat"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Upgrader performs agent self-upgrade (optional).
type Upgrader interface {
	Check(ctx context.Context, desiredVersion string) error
}

// TaskRunner executes on-demand tasks from the platform.
type TaskRunner interface {
	Run(ctx context.Context, t contract.AgentTask) contract.AgentTaskResult
}

// SelfStats returns agent process statistics.
type SelfStats func() (cpuPercent float64, rssBytes uint64)

// Components are the wired building blocks of the agent.
type Components struct {
	Log            *zap.Logger
	Version        string
	Mode           string
	Hostname       string
	Discovery      *discovery.Manager
	Scheduler      *collection.Scheduler
	Supervisor     *collection.Supervisor
	Lifecycle      []LifecycleRegistration
	Pipeline       *pipeline.Pipeline
	Identity       *control.Identity
	Client         control.PlatformClient
	RemoteConfig   *control.RemoteConfigService
	Stream         control.ControlStream
	Tasks          TaskRunner
	Capabilities   []collector.CapabilityReporter
	SelfStats      SelfStats
	Upgrader       Upgrader
	HeartbeatEvery time.Duration
	// OnCredentials is invoked whenever the identity changes (exporter target,
	// enrichment attributes).
	OnCredentials func(control.Credentials)
	// OnStarted is invoked after start-up (e.g. to sync log tailers with the inventory).
	OnStarted func(ctx context.Context)
}

// LifecycleRegistration registers a long-running collector with the supervisor.
type LifecycleRegistration struct {
	Collector collector.Collector
	Kind      string
}

// Runtime is the running agent.
type Runtime struct {
	c         Components
	started   time.Time
	heartbeat *heartbeat.Service

	mu            sync.Mutex
	lastCollect   time.Time
	pendingConfig int64
	wg            sync.WaitGroup
}

// New creates the runtime.
func New(c Components) *Runtime {
	r := &Runtime{c: c, started: time.Now()}
	r.heartbeat = heartbeat.New(c.Log, c.Client, c.Identity, c.HeartbeatEvery, r.Status, r.handleHeartbeat)
	c.Scheduler.OnSuccess(func(_ string, at time.Time) {
		r.mu.Lock()
		r.lastCollect = at
		r.mu.Unlock()
	})
	return r
}

// Run starts the agent and blocks until ctx is cancelled, then shuts down gracefully.
func (r *Runtime) Run(ctx context.Context) error {
	log := r.c.Log
	log.Info("starting ObservePilot agent", zap.String("version", r.c.Version), zap.String("mode", r.c.Mode))

	// 1. Telemetry pipeline first so collectors can emit immediately.
	r.c.Pipeline.Start(ctx)

	// 2. Identity (non-blocking enrollment in the background).
	if err := r.c.Identity.Load(); err != nil {
		log.Warn("could not load agent credentials", zap.Error(err))
	}
	r.c.Identity.OnChange(func(creds control.Credentials) {
		if r.c.OnCredentials != nil {
			r.c.OnCredentials(creds)
		}
		r.c.Pipeline.Wake()
		r.c.Discovery.RequestFullPublish()
		go r.c.Discovery.PublishNow(ctx) // make the server visible right after enrollment
	})
	r.c.RemoteConfig.LoadCached()
	// Enroll in parallel with the first discovery pass so the server appears
	// in the platform immediately; collection never waits for the platform.
	r.goLoop(func() {
		if err := r.c.Identity.EnsureEnrolled(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("enrollment loop ended", zap.Error(err))
		}
	})

	// 3. Discovery: initial synchronous pass, then continuous discovery.
	r.c.Discovery.RunInitial(ctx)
	r.c.Discovery.Start(ctx)

	// 4. Collectors.
	r.c.Scheduler.Start(ctx)
	for _, l := range r.c.Lifecycle {
		_ = r.c.Supervisor.Add(ctx, l.Collector, l.Kind)
	}
	r.c.Supervisor.Start(ctx)
	if r.c.OnStarted != nil {
		r.c.OnStarted(ctx)
	}

	// 5. Control plane loops.
	r.goLoop(func() { r.configLoop(ctx) })
	r.goLoop(func() { r.heartbeat.Run(ctx) })
	if r.c.Stream != nil {
		r.goLoop(func() { r.streamLoop(ctx) })
	}
	r.goLoop(func() { r.rotationLoop(ctx) })

	log.Info("agent started", zap.Int("resources", r.c.Discovery.Inventory().Len()))
	<-ctx.Done()
	return r.shutdown()
}

func (r *Runtime) goLoop(fn func()) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		fn()
	}()
}

func (r *Runtime) shutdown() error {
	log := r.c.Log
	log.Info("shutting down agent")
	done := make(chan struct{})
	go func() {
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r.c.Supervisor.Stop(sctx)
		r.c.Scheduler.Stop()
		r.c.Discovery.Stop()
		r.wg.Wait()
		// Publish the final inventory state best-effort.
		pctx, pcancel := context.WithTimeout(sctx, 5*time.Second)
		r.c.Discovery.PublishNow(pctx)
		pcancel()
		r.c.Pipeline.Stop() // persists staged telemetry to the durable queue
		close(done)
	}()
	select {
	case <-done:
		log.Info("agent stopped")
		return nil
	case <-time.After(30 * time.Second):
		return errors.New("graceful shutdown timed out")
	}
}

// configLoop syncs remote configuration once enrolled and whenever requested.
func (r *Runtime) configLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-r.c.Identity.Ready():
	}
	t := time.NewTicker(5 * time.Minute) // fallback poll if the stream is unavailable
	defer t.Stop()
	r.syncConfig(ctx, 0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.mu.Lock()
			want := r.pendingConfig
			r.mu.Unlock()
			r.syncConfig(ctx, want)
		}
	}
}

func (r *Runtime) syncConfig(ctx context.Context, want int64) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := r.c.RemoteConfig.Sync(cctx, want); err != nil && !errors.Is(err, control.ErrNotEnrolled) {
		r.c.Log.Debug("remote config sync failed", zap.Error(err))
	}
}

func (r *Runtime) streamLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-r.c.Identity.Ready():
	}
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		creds, ok := r.c.Identity.Current()
		if ok && creds.ControlGRPCAddress != "" {
			start := time.Now()
			err := r.c.Stream.Run(ctx, creds, r.Status, streamHandler{r: r, ctx: ctx})
			if ctx.Err() != nil {
				return
			}
			if time.Since(start) > time.Minute {
				backoff = 5 * time.Second
			}
			r.c.Log.Debug("control stream disconnected; falling back to polling", zap.Error(err), zap.Duration("retry_in", backoff))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 5*time.Minute {
			backoff *= 2
		}
	}
}

func (r *Runtime) rotationLoop(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if r.c.Identity.NeedsRotation(time.Now()) {
				if err := r.c.Identity.Rotate(ctx); err != nil {
					r.c.Log.Warn("credential rotation failed", zap.Error(err))
				}
			}
		}
	}
}

func (r *Runtime) handleHeartbeat(ctx context.Context, resp contract.HeartbeatResponse) {
	if resp.ConfigVersion != 0 && resp.ConfigVersion != r.c.RemoteConfig.Version() {
		r.mu.Lock()
		r.pendingConfig = resp.ConfigVersion
		r.mu.Unlock()
		go r.syncConfig(ctx, resp.ConfigVersion)
	}
	if resp.RotateCredential {
		go func() {
			if err := r.c.Identity.Rotate(ctx); err != nil {
				r.c.Log.Warn("credential rotation failed", zap.Error(err))
			}
		}()
	}
	if resp.DesiredVersion != "" && resp.DesiredVersion != r.c.Version && r.c.Upgrader != nil {
		go func() {
			if err := r.c.Upgrader.Check(ctx, resp.DesiredVersion); err != nil {
				r.c.Log.Warn("agent upgrade failed", zap.Error(err))
			}
		}()
	}
}

type streamHandler struct {
	r   *Runtime
	ctx context.Context
}

func (h streamHandler) OnConfigChanged(v int64) { go h.r.syncConfig(h.ctx, v) }
func (h streamHandler) OnRotateCredential() {
	go func() { _ = h.r.c.Identity.Rotate(h.ctx) }()
}
func (h streamHandler) OnUpgradeAvailable(v string) {
	if h.r.c.Upgrader != nil {
		go func() { _ = h.r.c.Upgrader.Check(h.ctx, v) }()
	}
}

func (h streamHandler) OnTask(t contract.AgentTask) contract.AgentTaskResult {
	if h.r.c.Tasks == nil {
		return contract.AgentTaskResult{Code: contract.TaskCodeUnsupported, Error: "on-demand tasks are not available on this agent"}
	}
	return h.r.c.Tasks.Run(h.ctx, t)
}

// Collectors returns all collector / discovery statuses.
func (r *Runtime) Collectors() []collector.Status {
	out := r.c.Scheduler.Statuses()
	out = append(out, r.c.Supervisor.Statuses()...)
	out = append(out, r.c.Discovery.Statuses()...)
	return out
}

// CapabilityList returns the capability coverage report.
func (r *Runtime) CapabilityList(ctx context.Context) []collector.Capability {
	out := r.c.Discovery.Capabilities(ctx)
	for _, cr := range r.c.Capabilities {
		out = append(out, cr.Capabilities(ctx)...)
	}
	return out
}

// Status builds the heartbeat / status payload (also served locally).
func (r *Runtime) Status() contract.HeartbeatRequest {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ps := r.c.Pipeline.Stats()
	stats := contract.AgentStats{
		Goroutines: runtime.NumGoroutine(), QueueItems: ps.Queue.Items, QueueBytes: ps.Queue.Bytes, QueueMaxBytes: ps.Queue.MaxBytes,
		Dropped: ps.Queue.Dropped + ps.DroppedMemory + ps.DroppedExport, ExportRetries: ps.ExportRetries, Exported: ps.Exported,
		UptimeSeconds: int64(time.Since(r.started).Seconds()), ResourcesTracked: r.c.Discovery.Inventory().Len(),
	}
	if r.c.SelfStats != nil {
		stats.CPUPercent, stats.MemoryRSSBytes = r.c.SelfStats()
	}
	if !ps.LastExport.IsZero() {
		t := ps.LastExport
		stats.LastExport = &t
	}
	r.mu.Lock()
	if !r.lastCollect.IsZero() {
		t := r.lastCollect
		stats.LastCollection = &t
	}
	r.mu.Unlock()
	if hb, _ := r.heartbeat.Last(); !hb.IsZero() {
		stats.LastHeartbeat = &hb
	}

	var cols []contract.CollectorStatus
	for _, s := range r.Collectors() {
		cs := contract.CollectorStatus{Name: s.Name, Kind: s.Kind, State: string(s.State), LastError: s.LastError,
			IntervalS: int(s.Interval.Seconds()), Runs: s.Runs, Failures: s.Failures}
		if !s.LastSuccess.IsZero() {
			t := s.LastSuccess
			cs.LastSuccess = &t
		}
		cols = append(cols, cs)
	}
	var caps []contract.Capability
	for _, c := range r.CapabilityList(ctx) {
		caps = append(caps, contract.Capability{Name: c.Name, Status: c.Status, Detail: c.Detail, Attributes: c.Attributes})
	}
	return contract.HeartbeatRequest{
		AgentVersion: r.c.Version, Mode: r.c.Mode, Hostname: r.c.Hostname, ConfigVersion: r.c.RemoteConfig.Version(),
		Collectors: cols, Capabilities: caps, Stats: stats,
	}
}
