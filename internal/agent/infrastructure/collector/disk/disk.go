// Package disk implements filesystem usage and disk I/O metrics.
package disk

import (
	"context"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/filesystem"
)

// Collector collects filesystem usage, inode usage and disk I/O counters.
type Collector struct {
	sink  telemetry.Sink
	start time.Time
}

// New creates the disk collector.
func New(sink telemetry.Sink) *Collector { return &Collector{sink: sink, start: time.Now()} }

// Name implements MetricCollector.
func (c *Collector) Name() string { return "disk" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	b := telemetry.NewBuilder(nil, c.start)
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil && len(parts) == 0 {
		return err
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if !filesystem.Relevant(p) || seen[p.Mountpoint] {
			continue
		}
		seen[p.Mountpoint] = true
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		base := func(extra ...string) map[string]string {
			a := telemetry.Attrs("device", p.Device, "mountpoint", p.Mountpoint, "type", p.Fstype)
			for i := 0; i+1 < len(extra); i += 2 {
				a[extra[i]] = extra[i+1]
			}
			return a
		}
		b.Gauge("system.filesystem.limit", "By", float64(u.Total), base())
		b.Gauge("system.filesystem.usage", "By", float64(u.Used), base("state", "used"))
		b.Gauge("system.filesystem.usage", "By", float64(u.Free), base("state", "free"))
		b.Gauge("system.filesystem.utilization", "1", u.UsedPercent/100, base())
		if u.InodesTotal > 0 {
			b.Gauge("system.filesystem.inodes.usage", "{inode}", float64(u.InodesUsed), base("state", "used"))
			b.Gauge("system.filesystem.inodes.usage", "{inode}", float64(u.InodesFree), base("state", "free"))
			b.Gauge("system.filesystem.inodes.utilization", "1", u.InodesUsedPercent/100, base())
		}
	}

	if ios, err := disk.IOCountersWithContext(ctx); err == nil {
		for name, io := range ios {
			r := telemetry.Attrs("device", name, "direction", "read")
			w := telemetry.Attrs("device", name, "direction", "write")
			b.Counter("system.disk.io", "By", float64(io.ReadBytes), r)
			b.Counter("system.disk.io", "By", float64(io.WriteBytes), w)
			b.Counter("system.disk.operations", "{operation}", float64(io.ReadCount), r)
			b.Counter("system.disk.operations", "{operation}", float64(io.WriteCount), w)
			// I/O latency: cumulative time spent servicing operations (seconds).
			b.Counter("system.disk.operation_time", "s", float64(io.ReadTime)/1000, r)
			b.Counter("system.disk.operation_time", "s", float64(io.WriteTime)/1000, w)
			b.Counter("system.disk.io_time", "s", float64(io.IoTime)/1000, telemetry.Attrs("device", name))
			b.Gauge("system.disk.pending_operations", "{operation}", float64(io.IopsInProgress), telemetry.Attrs("device", name))
		}
	}
	c.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}
