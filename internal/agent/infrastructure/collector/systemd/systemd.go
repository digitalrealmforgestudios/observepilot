// Package systemd implements system service metrics (state, restarts,
// resource usage) on top of the platform-specific service manager.
package systemd

import (
	"context"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/service"
)

// Collector emits service health metrics.
type Collector struct {
	sink   telemetry.Sink
	lister *service.Lister
	start  time.Time
}

// New creates the collector.
func New(sink telemetry.Sink, lister *service.Lister) *Collector {
	return &Collector{sink: sink, lister: lister, start: time.Now()}
}

// Name implements MetricCollector.
func (c *Collector) Name() string { return "service" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	list, err := c.lister.List(ctx)
	if err != nil {
		return err
	}
	b := telemetry.NewBuilder(nil, c.start)
	counts := map[string]int{}
	for _, s := range list {
		counts[s.ActiveState]++
		attrs := telemetry.Attrs("service.name", s.Name, "service.manager", s.Manager)
		active := 0.0
		if s.ActiveState == "active" {
			active = 1
		}
		failed := 0.0
		if s.ActiveState == "failed" {
			failed = 1
		}
		b.Gauge("system.service.active", "1", active, attrs)
		b.Gauge("system.service.failed", "1", failed, attrs)
		if s.RestartCount > 0 {
			b.Counter("system.service.restarts", "{restart}", float64(s.RestartCount), attrs)
		}
		if s.MemoryBytes > 0 {
			b.Gauge("system.service.memory.usage", "By", float64(s.MemoryBytes), attrs)
		}
		if s.CPUNanos > 0 {
			b.Counter("system.service.cpu.time", "s", float64(s.CPUNanos)/1e9, attrs)
		}
		if !s.StartedAt.IsZero() && active == 1 {
			b.Gauge("system.service.uptime", "s", time.Since(s.StartedAt).Seconds(), attrs)
		}
	}
	for state, n := range counts {
		b.Gauge("system.service.count", "{service}", float64(n), telemetry.Attrs("state", state))
	}
	c.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}
