// Package network implements network interface and connection metrics.
package network

import (
	"context"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/net"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	netdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/network"
)

// Collector collects per-interface I/O counters and connection statistics.
type Collector struct {
	sink  telemetry.Sink
	start time.Time
}

// New creates the network collector.
func New(sink telemetry.Sink) *Collector { return &Collector{sink: sink, start: time.Now()} }

// Name implements MetricCollector.
func (c *Collector) Name() string { return "network" }

// Collect implements MetricCollector.
func (c *Collector) Collect(ctx context.Context) error {
	b := telemetry.NewBuilder(nil, c.start)
	ios, err := net.IOCountersWithContext(ctx, true)
	if err != nil {
		return err
	}
	for _, io := range ios {
		if netdisc.IgnoredInterface(io.Name) {
			continue
		}
		rx := telemetry.Attrs("device", io.Name, "direction", "receive")
		tx := telemetry.Attrs("device", io.Name, "direction", "transmit")
		b.Counter("system.network.io", "By", float64(io.BytesRecv), rx)
		b.Counter("system.network.io", "By", float64(io.BytesSent), tx)
		b.Counter("system.network.packets", "{packet}", float64(io.PacketsRecv), rx)
		b.Counter("system.network.packets", "{packet}", float64(io.PacketsSent), tx)
		b.Counter("system.network.errors", "{error}", float64(io.Errin), rx)
		b.Counter("system.network.errors", "{error}", float64(io.Errout), tx)
		b.Counter("system.network.dropped", "{packet}", float64(io.Dropin), rx)
		b.Counter("system.network.dropped", "{packet}", float64(io.Dropout), tx)
	}

	// Connection / TCP state statistics where supported. This may require
	// elevated permissions to attribute sockets to processes, but counting
	// states does not.
	if conns, err := net.ConnectionsWithContext(ctx, "inet"); err == nil {
		counts := map[[2]string]int{}
		for _, cn := range conns {
			proto := "udp"
			if cn.Type == 1 { // SOCK_STREAM
				proto = "tcp"
			}
			state := strings.ToLower(cn.Status)
			if state == "" || state == "none" {
				state = "stateless"
			}
			counts[[2]string{proto, state}]++
		}
		for k, n := range counts {
			b.Gauge("system.network.connections", "{connection}", float64(n), telemetry.Attrs("protocol", k[0], "state", k[1]))
		}
	}
	c.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}
