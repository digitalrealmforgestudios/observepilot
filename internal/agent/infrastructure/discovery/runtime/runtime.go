// Package runtime discovers available container runtimes and orchestrator
// components (AGENTS.md §3.2 "Runtime Discovery", §6.1 "Kubernetes Detection").
// It never assumes a single runtime: every detected component is reported.
package runtime

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	procdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/process"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Probe describes how to detect one runtime / component.
type Probe struct {
	Name      string
	Sockets   []string // unix sockets
	Processes []string // process names
	Paths     []string // marker files / directories
}

// DefaultProbes covers the runtimes listed in AGENTS.md.
var DefaultProbes = []Probe{
	{Name: "docker", Sockets: []string{"/var/run/docker.sock", "/run/docker.sock"}, Processes: []string{"dockerd", "com.docker.backend"}},
	{Name: "containerd", Sockets: []string{"/run/containerd/containerd.sock", "/var/run/containerd/containerd.sock", "/run/k3s/containerd/containerd.sock"}, Processes: []string{"containerd"}},
	{Name: "cri-o", Sockets: []string{"/var/run/crio/crio.sock", "/run/crio/crio.sock"}, Processes: []string{"crio"}},
	{Name: "podman", Sockets: []string{"/run/podman/podman.sock"}, Processes: []string{"podman"}},
	{Name: "kubelet", Processes: []string{"kubelet", "k3s", "k3s-agent", "k3s-server"}, Paths: []string{"/var/lib/kubelet/config.yaml", "/etc/kubernetes/kubelet.conf"}},
	{Name: "kube-apiserver", Processes: []string{"kube-apiserver"}, Paths: []string{"/etc/kubernetes/manifests/kube-apiserver.yaml"}},
	{Name: "etcd", Processes: []string{"etcd"}, Paths: []string{"/etc/kubernetes/manifests/etcd.yaml"}},
	{Name: "kube-scheduler", Processes: []string{"kube-scheduler"}, Paths: []string{"/etc/kubernetes/manifests/kube-scheduler.yaml"}},
	{Name: "kube-controller-manager", Processes: []string{"kube-controller-manager"}, Paths: []string{"/etc/kubernetes/manifests/kube-controller-manager.yaml"}},
	{Name: "kube-proxy", Processes: []string{"kube-proxy"}},
}

// Discovery detects runtimes.
type Discovery struct {
	hostID   string
	hostRoot string
	scanner  *procdisc.Scanner
	probes   []Probe
	extra    map[string]string // name -> configured endpoint override (e.g. docker tcp endpoint)

	last []resource.RuntimeInfo
}

// NewDiscovery creates the module. hostRoot prefixes filesystem paths when
// the agent runs in a container with the host filesystem mounted.
func NewDiscovery(hostID, hostRoot string, scanner *procdisc.Scanner, endpoints map[string]string) *Discovery {
	return &Discovery{hostID: hostID, hostRoot: hostRoot, scanner: scanner, probes: DefaultProbes, extra: endpoints}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "runtime" }

// Detect returns all detected runtimes.
func (d *Discovery) Detect(ctx context.Context) []resource.RuntimeInfo {
	procs := map[string]bool{}
	if d.scanner != nil {
		if snap, err := d.scanner.Scan(ctx); err == nil {
			for _, p := range snap.Processes {
				procs[p.Name] = true
			}
		}
	}
	var out []resource.RuntimeInfo
	for _, p := range d.probes {
		info := resource.RuntimeInfo{Name: p.Name, Status: "unavailable"}
		if ep := d.extra[p.Name]; ep != "" {
			info.Endpoint = ep
			info.Status = "available"
			info.Detail = "configured endpoint"
		}
		for _, s := range p.Sockets {
			path := d.hostRoot + s
			if _, err := os.Stat(path); err != nil {
				continue
			}
			info.Endpoint = "unix://" + path
			conn, err := net.DialTimeout("unix", path, 2*time.Second)
			if err != nil {
				if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied") {
					info.Status = "permission_denied"
					info.Detail = "socket exists but the agent user cannot access it"
				} else {
					info.Status = "available"
					info.Detail = "socket present, daemon not responding: " + err.Error()
				}
				break
			}
			_ = conn.Close()
			info.Status = "available"
			info.Detail = "socket reachable"
			break
		}
		if info.Status == "unavailable" {
			for _, name := range p.Processes {
				if procs[name] {
					info.Status = "available"
					info.Detail = "process " + name + " running"
					break
				}
			}
		}
		if info.Status == "unavailable" {
			for _, path := range p.Paths {
				if _, err := os.Stat(d.hostRoot + path); err == nil {
					info.Status = "available"
					info.Detail = "found " + path
					break
				}
			}
		}
		if info.Status != "unavailable" {
			out = append(out, info)
		}
	}
	d.last = out
	return out
}

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	rts := d.Detect(ctx)
	out := make([]resource.Resource, 0, len(rts))
	for _, rt := range rts {
		out = append(out, rt.ToResource(d.hostID))
	}
	return out, nil
}

// Has reports whether the named runtime was detected as available.
func (d *Discovery) Has(name string) (resource.RuntimeInfo, bool) {
	for _, rt := range d.last {
		if rt.Name == name {
			return rt, true
		}
	}
	return resource.RuntimeInfo{}, false
}

// Capabilities implements CapabilityReporter.
func (d *Discovery) Capabilities(context.Context) []collector.Capability {
	var out []collector.Capability
	for _, rt := range d.last {
		c := collector.Capability{Name: "runtime:" + rt.Name, Status: contract.CapabilitySupported, Detail: rt.Detail}
		if rt.Status == "permission_denied" {
			c.Status = contract.CapabilityPermissionDenied
		}
		out = append(out, c)
	}
	return out
}
