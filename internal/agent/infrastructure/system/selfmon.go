package system

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// SelfSnapshot is the agent's own resource usage.
type SelfSnapshot struct {
	CPUPercent float64
	RSSBytes   uint64
	Goroutines int
	HeapBytes  uint64
	Uptime     time.Duration
}

// StatsSource provides pipeline / control statistics for self-monitoring.
type StatsSource func() map[string]float64

// SelfMonitor collects agent self-telemetry (AGENTS.md §20.2).
type SelfMonitor struct {
	sink    telemetry.Sink
	stats   StatsSource
	started time.Time
	proc    *process.Process

	mu   sync.Mutex
	last SelfSnapshot
}

// NewSelfMonitor creates the self-monitor collector.
func NewSelfMonitor(sink telemetry.Sink, stats StatsSource) *SelfMonitor {
	p, _ := process.NewProcess(int32(os.Getpid()))
	return &SelfMonitor{sink: sink, stats: stats, started: time.Now(), proc: p}
}

// Name implements MetricCollector.
func (s *SelfMonitor) Name() string { return "self" }

// Snapshot returns the latest measured snapshot.
func (s *SelfMonitor) Snapshot() SelfSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last.Goroutines == 0 {
		return s.measure(context.Background())
	}
	return s.last
}

func (s *SelfMonitor) measure(ctx context.Context) SelfSnapshot {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	snap := SelfSnapshot{Goroutines: runtime.NumGoroutine(), HeapBytes: ms.HeapAlloc, Uptime: time.Since(s.started)}
	if s.proc != nil {
		if cpu, err := s.proc.PercentWithContext(ctx, 0); err == nil {
			snap.CPUPercent = cpu
		}
		if mi, err := s.proc.MemoryInfoWithContext(ctx); err == nil {
			snap.RSSBytes = mi.RSS
		}
	}
	return snap
}

// Collect implements MetricCollector.
func (s *SelfMonitor) Collect(ctx context.Context) error {
	snap := s.measure(ctx)
	s.mu.Lock()
	s.last = snap
	s.mu.Unlock()

	res := map[string]string{"observepilot.resource.type": "agent", "service.name": "observepilot-agent"}
	b := telemetry.NewBuilder(res, s.started)
	b.Gauge("observepilot.agent.cpu.utilization", "%", snap.CPUPercent, nil)
	b.Gauge("observepilot.agent.memory.rss", "By", float64(snap.RSSBytes), nil)
	b.Gauge("observepilot.agent.memory.heap", "By", float64(snap.HeapBytes), nil)
	b.Gauge("observepilot.agent.goroutines", "{goroutine}", float64(snap.Goroutines), nil)
	b.Gauge("observepilot.agent.uptime", "s", snap.Uptime.Seconds(), nil)
	if s.stats != nil {
		for name, v := range s.stats() {
			b.Gauge("observepilot.agent."+name, "", v, nil)
		}
	}
	s.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}
