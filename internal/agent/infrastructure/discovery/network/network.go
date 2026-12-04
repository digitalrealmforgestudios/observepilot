// Package network implements network interface discovery.
package network

import (
	"context"

	"github.com/shirou/gopsutil/v4/net"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Discovery discovers network interfaces and addresses.
type Discovery struct {
	hostID string
}

// NewDiscovery creates the module.
func NewDiscovery(hostID string) *Discovery { return &Discovery{hostID: hostID} }

// Name implements Discovery.
func (d *Discovery) Name() string { return "network" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	ifaces, err := net.InterfacesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Resource, 0, len(ifaces))
	for _, i := range ifaces {
		if IgnoredInterface(i.Name) {
			continue
		}
		info := resource.NetworkInterfaceInfo{Name: i.Name, MAC: i.HardwareAddr, MTU: i.MTU, Flags: i.Flags}
		for _, f := range i.Flags {
			if f == "up" {
				info.Up = true
			}
		}
		for _, a := range i.Addrs {
			info.Addresses = append(info.Addresses, a.Addr)
		}
		out = append(out, info.ToResource(d.hostID))
	}
	return out, nil
}

// IgnoredInterface filters virtual per-container interfaces that would
// otherwise churn the inventory (veth pairs, calico, flannel, etc.).
func IgnoredInterface(name string) bool {
	for _, p := range []string{"veth", "cali", "flannel.", "cni", "vxlan", "tunl", "lxc", "utun", "awdl", "llw", "anpi", "ap1", "gif", "stf", "bridge1"} {
		if len(name) >= len(p) && name[:len(p)] == p {
			return true
		}
	}
	return false
}
