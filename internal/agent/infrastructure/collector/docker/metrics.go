// Package docker implements container metrics for Docker (AGENTS.md §5.2).
package docker

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	dockerdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/docker"
)

// Collector collects per-container resource metrics with a bounded worker pool.
type Collector struct {
	sink         telemetry.Sink
	cli          *client.Client
	disc         *dockerdisc.Discovery
	hostID       string
	concurrency  int
	metricLabels []string
	exclude      []*regexp.Regexp

	mu   sync.Mutex
	prev map[string]cpuSample
}

type cpuSample struct {
	total, system uint64
	at            time.Time
}

// New creates the Docker metric collector. metricLabels lists container
// labels promoted to resource attributes; all other labels stay in the
// inventory to avoid high-cardinality metric labels.
func New(sink telemetry.Sink, cli *client.Client, disc *dockerdisc.Discovery, hostID string, concurrency int, metricLabels, exclude []string) *Collector {
	if concurrency <= 0 {
		concurrency = 8
	}
	c := &Collector{sink: sink, cli: cli, disc: disc, hostID: hostID, concurrency: concurrency, metricLabels: metricLabels, prev: map[string]cpuSample{}}
	for _, p := range exclude {
		if re, err := regexp.Compile(p); err == nil {
			c.exclude = append(c.exclude, re)
		}
	}
	return c
}

// Name implements MetricCollector.
func (c *Collector) Name() string { return "docker" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	containers, err := c.disc.Containers(ctx)
	if err != nil {
		return err
	}
	b := telemetry.NewBuilder(nil, time.Now())
	states := map[string]int{}
	var running []resource.ContainerInfo
	for _, ci := range containers {
		states[ci.State]++
		if ci.State == "running" && !c.excluded(ci.Name) {
			running = append(running, ci)
		}
	}
	for st, n := range states {
		b.Gauge("container.count", "{container}", float64(n), telemetry.Attrs("state", st, "container.runtime", "docker"))
	}
	metrics := b.Metrics()

	// State, restart and uptime metrics for every container (including stopped ones).
	for _, ci := range containers {
		if c.excluded(ci.Name) {
			continue
		}
		cb := telemetry.NewBuilder(c.resourceAttrs(ci), ci.Created)
		up := 0.0
		if ci.State == "running" {
			up = 1
			if !ci.StartedAt.IsZero() {
				cb.Gauge("container.uptime", "s", time.Since(ci.StartedAt).Seconds(), nil)
			}
		}
		cb.Gauge("container.up", "1", up, nil)
		cb.Counter("container.restarts", "{restart}", float64(ci.RestartCount), nil)
		healthy := -1.0
		switch ci.Health {
		case "healthy":
			healthy = 1
		case "unhealthy":
			healthy = 0
		}
		if healthy >= 0 {
			cb.Gauge("container.health", "1", healthy, nil)
		}
		metrics = append(metrics, cb.Metrics()...)
	}

	// Resource stats for running containers, bounded concurrency.
	type result struct{ ms []telemetry.Metric }
	sem := make(chan struct{}, c.concurrency)
	results := make(chan result, len(running))
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, ci := range running {
		seen[ci.ID] = true
		wg.Add(1)
		sem <- struct{}{}
		go func(ci resource.ContainerInfo) {
			defer wg.Done()
			defer func() { <-sem }()
			if ms := c.stats(ctx, ci); len(ms) > 0 {
				results <- result{ms}
			}
		}(ci)
	}
	wg.Wait()
	close(results)
	for r := range results {
		metrics = append(metrics, r.ms...)
	}
	c.mu.Lock()
	for id := range c.prev {
		if !seen[id] {
			delete(c.prev, id)
		}
	}
	c.mu.Unlock()
	c.sink.EmitMetrics(ctx, metrics...)
	return nil
}

func (c *Collector) excluded(name string) bool {
	for _, re := range c.exclude {
		if re.MatchString(name) {
			return true
		}
	}
	return false
}

func (c *Collector) resourceAttrs(ci resource.ContainerInfo) map[string]string {
	res := map[string]string{
		"observepilot.resource.type": "container",
		"observepilot.resource.id":   resource.NewID(c.hostID, resource.TypeContainer, "docker://"+ci.ID),
		"container.id":               ci.ID,
		"container.name":             ci.Name,
		"container.image.name":       ci.Image,
		"container.runtime":          "docker",
	}
	if ci.ComposeProj != "" {
		res["compose.project"] = ci.ComposeProj
		res["compose.service"] = ci.ComposeSvc
	}
	for _, l := range c.metricLabels {
		if v, ok := ci.Labels[l]; ok {
			res["container.label."+sanitize(l)] = v
		}
	}
	return res
}

func (c *Collector) stats(ctx context.Context, ci resource.ContainerInfo) []telemetry.Metric {
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rd, err := c.cli.ContainerStatsOneShot(sctx, ci.ID)
	if err != nil {
		return nil
	}
	defer rd.Body.Close()
	var st container.StatsResponse
	if err := json.NewDecoder(rd.Body).Decode(&st); err != nil {
		return nil
	}
	b := telemetry.NewBuilder(c.resourceAttrs(ci), ci.StartedAt)

	// CPU: one-shot stats do not include precpu; compute from our own previous sample.
	total := st.CPUStats.CPUUsage.TotalUsage
	system := st.CPUStats.SystemUsage
	online := st.CPUStats.OnlineCPUs
	if online == 0 {
		online = uint32(len(st.CPUStats.CPUUsage.PercpuUsage))
	}
	c.mu.Lock()
	prev, ok := c.prev[ci.ID]
	c.prev[ci.ID] = cpuSample{total: total, system: system, at: st.Read}
	c.mu.Unlock()
	if ok && total >= prev.total {
		cpuDelta := float64(total - prev.total)
		if system > prev.system && online > 0 {
			// fraction of total host CPU capacity (0..1)
			b.Gauge("container.cpu.utilization", "1", cpuDelta/float64(system-prev.system), nil)
		} else if dt := st.Read.Sub(prev.at).Seconds(); dt > 0 && online > 0 {
			b.Gauge("container.cpu.utilization", "1", cpuDelta/1e9/dt/float64(online), nil)
		}
	}
	b.Counter("container.cpu.time", "s", float64(total)/1e9, nil)
	b.Counter("container.cpu.time.user", "s", float64(st.CPUStats.CPUUsage.UsageInUsermode)/1e9, nil)
	b.Counter("container.cpu.time.kernel", "s", float64(st.CPUStats.CPUUsage.UsageInKernelmode)/1e9, nil)
	b.Counter("container.cpu.throttled_time", "s", float64(st.CPUStats.ThrottlingData.ThrottledTime)/1e9, nil)

	// Memory: usage excludes page cache like `docker stats`.
	usage := st.MemoryStats.Usage
	if v, ok := st.MemoryStats.Stats["inactive_file"]; ok && v < usage {
		usage -= v
	} else if v, ok := st.MemoryStats.Stats["total_inactive_file"]; ok && v < usage {
		usage -= v
	}
	b.Gauge("container.memory.usage", "By", float64(usage), nil)
	if lim := st.MemoryStats.Limit; lim > 0 {
		b.Gauge("container.memory.limit", "By", float64(lim), nil)
		b.Gauge("container.memory.utilization", "1", float64(usage)/float64(lim), nil)
	}

	var rx, tx, rxp, txp, rxe, txe, rxd, txd uint64
	for _, n := range st.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
		rxp += n.RxPackets
		txp += n.TxPackets
		rxe += n.RxErrors
		txe += n.TxErrors
		rxd += n.RxDropped
		txd += n.TxDropped
	}
	rxA, txA := telemetry.Attrs("direction", "receive"), telemetry.Attrs("direction", "transmit")
	b.Counter("container.network.io", "By", float64(rx), rxA)
	b.Counter("container.network.io", "By", float64(tx), txA)
	b.Counter("container.network.packets", "{packet}", float64(rxp), rxA)
	b.Counter("container.network.packets", "{packet}", float64(txp), txA)
	b.Counter("container.network.errors", "{error}", float64(rxe), rxA)
	b.Counter("container.network.errors", "{error}", float64(txe), txA)
	b.Counter("container.network.dropped", "{packet}", float64(rxd), rxA)
	b.Counter("container.network.dropped", "{packet}", float64(txd), txA)

	var rd64, wr64 uint64
	for _, e := range st.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(e.Op) {
		case "read":
			rd64 += e.Value
		case "write":
			wr64 += e.Value
		}
	}
	b.Counter("container.blockio.io", "By", float64(rd64), telemetry.Attrs("direction", "read"))
	b.Counter("container.blockio.io", "By", float64(wr64), telemetry.Attrs("direction", "write"))
	pids := st.PidsStats.Current
	if pids == 0 {
		pids = uint64(st.NumProcs)
	}
	b.Gauge("container.pids.count", "{process}", float64(pids), nil)
	return b.Metrics()
}

func sanitize(s string) string {
	return strings.NewReplacer("/", "_", "-", "_").Replace(s)
}
