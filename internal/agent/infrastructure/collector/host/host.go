// Package host implements the mandatory host metric collector: CPU, memory,
// swap, load average, uptime (AGENTS.md §4.1).
package host

import (
	"context"
	"strconv"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	gohost "github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Collector collects host CPU / memory / load metrics.
type Collector struct {
	sink      telemetry.Sink
	start     time.Time
	prevTotal *cpu.TimesStat
	prevPer   map[string]cpu.TimesStat
}

// New creates the host collector.
func New(sink telemetry.Sink) *Collector {
	return &Collector{sink: sink, start: time.Now(), prevPer: map[string]cpu.TimesStat{}}
}

// Name implements MetricCollector.
func (c *Collector) Name() string { return "host" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	b := telemetry.NewBuilder(nil, c.start)
	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	// CPU totals (utilization is computed from deltas between collections).
	if totals, err := cpu.TimesWithContext(ctx, false); err == nil && len(totals) > 0 {
		t := totals[0]
		for state, v := range cpuStates(t) {
			b.Counter("system.cpu.time", "s", v, telemetry.Attrs("state", state))
		}
		if c.prevTotal != nil {
			for state, v := range utilization(*c.prevTotal, t) {
				b.Gauge("system.cpu.utilization", "1", v, telemetry.Attrs("state", state))
			}
			b.Gauge("system.cpu.busy", "1", busy(*c.prevTotal, t), nil)
		}
		c.prevTotal = &t
	} else {
		record(err)
	}

	// Per-core utilization.
	if per, err := cpu.TimesWithContext(ctx, true); err == nil {
		for _, t := range per {
			if prev, ok := c.prevPer[t.CPU]; ok {
				b.Gauge("system.cpu.core.utilization", "1", busy(prev, t), telemetry.Attrs("cpu", t.CPU))
			}
			c.prevPer[t.CPU] = t
		}
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil {
		b.Gauge("system.cpu.logical.count", "{cpu}", float64(n), nil)
	}
	// Frequency where supported (Linux reports current MHz per core).
	if infos, err := cpu.InfoWithContext(ctx); err == nil {
		for i, inf := range infos {
			if inf.Mhz > 0 {
				b.Gauge("system.cpu.frequency", "Hz", inf.Mhz*1e6, telemetry.Attrs("cpu", "cpu"+strconv.Itoa(i)))
			}
		}
	}

	if l, err := load.AvgWithContext(ctx); err == nil {
		b.Gauge("system.cpu.load_average.1m", "{thread}", l.Load1, nil)
		b.Gauge("system.cpu.load_average.5m", "{thread}", l.Load5, nil)
		b.Gauge("system.cpu.load_average.15m", "{thread}", l.Load15, nil)
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		b.Gauge("system.memory.limit", "By", float64(vm.Total), nil)
		b.Gauge("system.memory.usage", "By", float64(vm.Used), telemetry.Attrs("state", "used"))
		b.Gauge("system.memory.usage", "By", float64(vm.Free), telemetry.Attrs("state", "free"))
		b.Gauge("system.memory.usage", "By", float64(vm.Cached), telemetry.Attrs("state", "cached"))
		b.Gauge("system.memory.usage", "By", float64(vm.Buffers), telemetry.Attrs("state", "buffered"))
		b.Gauge("system.memory.available", "By", float64(vm.Available), nil)
		if vm.Total > 0 {
			b.Gauge("system.memory.utilization", "1", float64(vm.Total-vm.Available)/float64(vm.Total), nil)
		}
	} else {
		record(err)
	}

	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		b.Gauge("system.paging.limit", "By", float64(sw.Total), nil)
		b.Gauge("system.paging.usage", "By", float64(sw.Used), telemetry.Attrs("state", "used"))
		b.Gauge("system.paging.usage", "By", float64(sw.Free), telemetry.Attrs("state", "free"))
		if sw.Total > 0 {
			b.Gauge("system.paging.utilization", "1", float64(sw.Used)/float64(sw.Total), nil)
		} else {
			b.Gauge("system.paging.utilization", "1", 0, nil)
		}
	}

	if up, err := gohost.UptimeWithContext(ctx); err == nil {
		b.Gauge("system.uptime", "s", float64(up), nil)
	}
	if procs, err := gohost.InfoWithContext(ctx); err == nil {
		b.Gauge("system.processes.count", "{process}", float64(procs.Procs), nil)
	}

	c.sink.EmitMetrics(ctx, b.Metrics()...)
	return firstErr
}

func cpuStates(t cpu.TimesStat) map[string]float64 {
	return map[string]float64{
		"user": t.User, "system": t.System, "idle": t.Idle, "nice": t.Nice, "iowait": t.Iowait,
		"irq": t.Irq, "softirq": t.Softirq, "steal": t.Steal,
	}
}

func total(t cpu.TimesStat) float64 {
	// Guest time is already included in user time on Linux.
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
}

func utilization(prev, cur cpu.TimesStat) map[string]float64 {
	dt := total(cur) - total(prev)
	out := map[string]float64{}
	if dt <= 0 {
		return out
	}
	p, c := cpuStates(prev), cpuStates(cur)
	for k := range c {
		v := (c[k] - p[k]) / dt
		if v < 0 {
			v = 0
		}
		out[k] = v
	}
	return out
}

func busy(prev, cur cpu.TimesStat) float64 {
	dt := total(cur) - total(prev)
	if dt <= 0 {
		return 0
	}
	idle := (cur.Idle + cur.Iowait) - (prev.Idle + prev.Iowait)
	v := 1 - idle/dt
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
