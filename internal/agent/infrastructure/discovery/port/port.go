// Package port implements listening TCP/UDP port discovery (AGENTS.md §4.3).
package port

import (
	"context"
	"fmt"
	"sync"

	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Listener lists listening sockets.
type Listener struct {
	mu         sync.Mutex
	unresolved int
	total      int
}

// List returns all listening sockets with best-effort process attribution.
func (l *Listener) List(ctx context.Context) ([]resource.ListeningPortInfo, error) {
	conns, err := net.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		return nil, err
	}
	names := map[int32]string{}
	seen := map[string]bool{}
	var out []resource.ListeningPortInfo
	unresolved := 0
	for _, c := range conns {
		var proto string
		switch {
		case c.Type == 1 && c.Status == "LISTEN": // TCP listen
			proto = "tcp"
		case c.Type == 2 && c.Raddr.IP == "" && c.Raddr.Port == 0: // unconnected UDP
			proto = "udp"
		default:
			continue
		}
		if c.Family == 10 || c.Family == 30 { // AF_INET6 (linux / darwin)
			proto += "6"
		}
		key := fmt.Sprintf("%s/%s:%d", proto, c.Laddr.IP, c.Laddr.Port)
		if seen[key] {
			continue
		}
		seen[key] = true
		p := resource.ListeningPortInfo{Protocol: proto, Address: c.Laddr.IP, Port: c.Laddr.Port, PID: c.Pid}
		if c.Pid > 0 {
			name, ok := names[c.Pid]
			if !ok {
				if pr, err := process.NewProcessWithContext(ctx, c.Pid); err == nil {
					name, _ = pr.NameWithContext(ctx)
				}
				names[c.Pid] = name
			}
			p.ProcessName = name
		} else {
			unresolved++
		}
		out = append(out, p)
	}
	l.mu.Lock()
	l.unresolved, l.total = unresolved, len(out)
	l.mu.Unlock()
	return out, nil
}

// Discovery is the port discovery module.
type Discovery struct {
	hostID   string
	listener *Listener
}

// NewDiscovery creates the module.
func NewDiscovery(hostID string, l *Listener) *Discovery {
	return &Discovery{hostID: hostID, listener: l}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "port" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	ports, err := d.listener.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Resource, 0, len(ports))
	for _, p := range ports {
		out = append(out, p.ToResource(d.hostID))
	}
	return out, nil
}

// Capabilities reports whether sockets could be attributed to processes.
func (d *Discovery) Capabilities(context.Context) []collector.Capability {
	d.listener.mu.Lock()
	defer d.listener.mu.Unlock()
	c := collector.Capability{Name: "listening_ports", Status: contract.CapabilitySupported}
	if d.listener.unresolved > 0 {
		c.Status = contract.CapabilityPermissionDenied
		c.Detail = fmt.Sprintf("%d of %d listening sockets could not be attributed to a process (requires CAP_SYS_PTRACE / CAP_DAC_READ_SEARCH or root)", d.listener.unresolved, d.listener.total)
	}
	return []collector.Capability{c}
}
