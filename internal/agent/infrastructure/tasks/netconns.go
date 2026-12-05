package tasks

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

const (
	maxConnections = 5000
	maxReverseDNS  = 64
)

// NetConnections lists sockets with their direction (inbound / outbound /
// listen), remote destination, scope and owning process.
type NetConnections struct {
	mu    sync.Mutex
	rdns  map[string]rdnsEntry
	names map[int32]string
}

type rdnsEntry struct {
	host string
	at   time.Time
}

// NewNetConnections creates the handler.
func NewNetConnections() *NetConnections {
	return &NetConnections{rdns: map[string]rdnsEntry{}, names: map[int32]string{}}
}

// Kind implements tasks.Handler.
func (n *NetConnections) Kind() string { return contract.TaskNetConnections }

// Run implements tasks.Handler.
func (n *NetConnections) Run(ctx context.Context, _ json.RawMessage) (any, error) {
	stats, err := gnet.ConnectionsWithContext(ctx, "inet")
	if err != nil {
		return nil, err
	}
	// Listening TCP ports tell inbound connections apart from outbound ones.
	listening := map[uint32]bool{}
	for _, s := range stats {
		if s.Status == "LISTEN" {
			listening[s.Laddr.Port] = true
		}
	}
	out := make([]contract.Connection, 0, len(stats))
	missingPID := false
	for _, s := range stats {
		proto := "tcp"
		if s.Type == 2 { // syscall.SOCK_DGRAM
			proto = "udp"
		}
		if s.Family == 10 { // AF_INET6
			proto += "6"
		}
		c := contract.Connection{
			Protocol: proto, State: strings.ToLower(s.Status), LocalAddr: s.Laddr.IP, LocalPort: s.Laddr.Port,
			RemoteAddr: s.Raddr.IP, RemotePort: s.Raddr.Port, PID: s.Pid,
		}
		switch {
		case s.Status == "LISTEN" || (strings.HasPrefix(proto, "udp") && s.Raddr.IP == ""):
			c.Direction = "listen"
		case listening[s.Laddr.Port] && strings.HasPrefix(proto, "tcp"):
			c.Direction = "inbound"
		default:
			c.Direction = "outbound"
		}
		if c.State == "" || c.State == "none" {
			c.State = "-"
		}
		c.RemoteScope = scopeOf(s.Raddr.IP)
		if s.Pid > 0 {
			c.Process = n.processName(ctx, s.Pid)
		} else if c.Direction != "listen" {
			missingPID = true
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Direction != out[j].Direction {
			return out[i].Direction < out[j].Direction
		}
		return out[i].RemoteAddr < out[j].RemoteAddr
	})
	report := contract.ConnectionsReport{Total: len(out), CollectedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(out) > maxConnections {
		out = out[:maxConnections]
		report.Truncated = true
	}
	n.resolve(ctx, out)
	report.Connections = out
	if missingPID {
		report.Note = "Some sockets belong to other users; grant the full-host capability profile (CAP_SYS_PTRACE) to see every owning process."
	}
	return report, nil
}

func (n *NetConnections) processName(ctx context.Context, pid int32) string {
	n.mu.Lock()
	name, ok := n.names[pid]
	n.mu.Unlock()
	if ok {
		return name
	}
	if p, err := process.NewProcessWithContext(ctx, pid); err == nil {
		name, _ = p.NameWithContext(ctx)
	}
	n.mu.Lock()
	if len(n.names) > 4096 {
		n.names = map[int32]string{}
	}
	n.names[pid] = name
	n.mu.Unlock()
	return name
}

// resolve adds reverse DNS names for the most frequent public destinations
// (best effort, short timeouts, cached for 10 minutes).
func (n *NetConnections) resolve(ctx context.Context, conns []contract.Connection) {
	count := map[string]int{}
	for _, c := range conns {
		if c.RemoteScope == "public" && c.Direction != "listen" {
			count[c.RemoteAddr]++
		}
	}
	ips := make([]string, 0, len(count))
	for ip := range count {
		ips = append(ips, ip)
	}
	sort.Slice(ips, func(i, j int) bool { return count[ips[i]] > count[ips[j]] })
	if len(ips) > maxReverseDNS {
		ips = ips[:maxReverseDNS]
	}
	names := map[string]string{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 16)
	for _, ip := range ips {
		n.mu.Lock()
		e, ok := n.rdns[ip]
		n.mu.Unlock()
		if ok && time.Since(e.at) < 10*time.Minute {
			names[ip] = e.host
			continue
		}
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			defer cancel()
			host := ""
			if hs, err := net.DefaultResolver.LookupAddr(rctx, ip); err == nil && len(hs) > 0 {
				host = strings.TrimSuffix(hs[0], ".")
			}
			mu.Lock()
			names[ip] = host
			mu.Unlock()
			n.mu.Lock()
			n.rdns[ip] = rdnsEntry{host: host, at: time.Now()}
			n.mu.Unlock()
		}(ip)
	}
	wg.Wait()
	for i := range conns {
		if h := names[conns[i].RemoteAddr]; h != "" {
			conns[i].RemoteHost = h
		}
	}
}

func scopeOf(ip string) string {
	if ip == "" {
		return "none"
	}
	a := net.ParseIP(ip)
	switch {
	case a == nil:
		return "unknown"
	case a.IsLoopback():
		return "loopback"
	case a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast():
		return "link-local"
	case a.IsPrivate():
		return "private"
	case a.IsUnspecified():
		return "none"
	default:
		return "public"
	}
}
