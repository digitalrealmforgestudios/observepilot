// Package process implements process metrics with filtering and top-N
// reporting to bound cardinality (AGENTS.md §4.1 "Process").
package process

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	procdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/process"
)

// Collector emits per-process metrics for top-N + explicitly included processes.
type Collector struct {
	sink    telemetry.Sink
	scanner *procdisc.Scanner
	hostID  string
	topN    int
	include []*regexp.Regexp
	exclude []*regexp.Regexp
	start   time.Time
}

// New creates the process collector.
func New(sink telemetry.Sink, scanner *procdisc.Scanner, hostID string, topN int, include, exclude []string) *Collector {
	return &Collector{sink: sink, scanner: scanner, hostID: hostID, topN: topN, include: compile(include), exclude: compile(exclude), start: time.Now()}
}

// Name implements MetricCollector.
func (c *Collector) Name() string { return "process" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	snap, err := c.scanner.Scan(ctx)
	if err != nil {
		return err
	}
	agg := telemetry.NewBuilder(nil, c.start)
	for state, n := range snap.States {
		agg.Gauge("system.processes.count", "{process}", float64(n), telemetry.Attrs("status", state))
	}
	metrics := agg.Metrics()

	var candidates []resource.ProcessInfo
	var forced []resource.ProcessInfo
	for _, p := range snap.Processes {
		if procdisc.IsKernelThread(p) || matchAny(c.exclude, p.Name) {
			continue
		}
		if matchAny(c.include, p.Name) {
			forced = append(forced, p)
			continue
		}
		candidates = append(candidates, p)
	}
	selected := append(procdisc.TopN(candidates, c.topN), forced...)

	for _, p := range selected {
		res := map[string]string{
			"observepilot.resource.type": "process",
			"observepilot.resource.id":   resource.NewID(c.hostID, resource.TypeProcess, resource.ProcessNativeID(p.PID, p.StartTime)),
			"process.pid":                strconv.Itoa(int(p.PID)),
			"process.executable.name":    p.Name,
			"process.owner":              p.Username,
		}
		b := telemetry.NewBuilder(res, p.StartTime)
		b.Gauge("process.cpu.utilization", "1", p.CPUPercent/100, nil)
		b.Gauge("process.memory.usage", "By", float64(p.MemoryRSS), nil)
		b.Gauge("process.memory.utilization", "1", float64(p.MemPercent)/100, nil)
		if p.OpenFDs > 0 {
			b.Gauge("process.open_file_descriptor.count", "{count}", float64(p.OpenFDs), nil)
		}
		if p.Threads > 0 {
			b.Gauge("process.thread.count", "{thread}", float64(p.Threads), nil)
		}
		if !p.StartTime.IsZero() {
			b.Gauge("process.uptime", "s", snap.Time.Sub(p.StartTime).Seconds(), nil)
		}
		metrics = append(metrics, b.Metrics()...)
	}
	c.sink.EmitMetrics(ctx, metrics...)
	return nil
}

func compile(ps []string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, p := range ps {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
