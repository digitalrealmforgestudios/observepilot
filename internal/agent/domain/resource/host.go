package resource

import (
	"strconv"
	"time"
)

// HostInfo is the technology-neutral description of the monitored host.
type HostInfo struct {
	HostID               string
	Hostname             string
	OS                   string
	Platform             string
	PlatformFamily       string
	PlatformVersion      string
	KernelVersion        string
	KernelArch           string
	BootTime             time.Time
	Uptime               time.Duration
	VirtualizationSystem string
	VirtualizationRole   string
	CPUModel             string
	CPUVendor            string
	CPUPhysicalCores     int
	CPULogicalCores      int
	CPUSockets           int
	CPUMHz               float64
	MemoryTotalBytes     uint64
	SwapTotalBytes       uint64
	Hardware             map[string]string
}

// ToResource converts host information into an inventory resource.
func (h HostInfo) ToResource() Resource {
	r := New(h.HostID, TypeHost, h.HostID, h.Hostname)
	r.State = StateRunning
	r = r.WithAttr("host.name", h.Hostname).
		WithAttr("host.id", h.HostID).
		WithAttr("host.arch", h.KernelArch).
		WithAttr("os.type", h.OS).
		WithAttr("os.name", h.Platform).
		WithAttr("os.family", h.PlatformFamily).
		WithAttr("os.version", h.PlatformVersion).
		WithAttr("os.kernel", h.KernelVersion).
		WithAttr("host.boot_time", h.BootTime.UTC().Format(time.RFC3339)).
		WithAttr("host.virtualization.system", h.VirtualizationSystem).
		WithAttr("host.virtualization.role", h.VirtualizationRole).
		WithAttr("host.cpu.model", h.CPUModel).
		WithAttr("host.cpu.vendor", h.CPUVendor).
		WithAttr("host.cpu.physical_cores", itoa(h.CPUPhysicalCores)).
		WithAttr("host.cpu.logical_cores", itoa(h.CPULogicalCores)).
		WithAttr("host.cpu.sockets", itoa(h.CPUSockets)).
		WithAttr("host.cpu.mhz", strconv.FormatFloat(h.CPUMHz, 'f', 0, 64)).
		WithAttr("host.memory.total_bytes", strconv.FormatUint(h.MemoryTotalBytes, 10)).
		WithAttr("host.swap.total_bytes", strconv.FormatUint(h.SwapTotalBytes, 10))
	for k, v := range h.Hardware {
		r = r.WithAttr("host.hardware."+k, v)
	}
	return r
}

// FilesystemInfo describes a mounted filesystem.
type FilesystemInfo struct {
	Device     string
	Mountpoint string
	FSType     string
	Options    string
	TotalBytes uint64
}

// ToResource converts a filesystem into a resource scoped to the host.
func (f FilesystemInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeFilesystem, f.Mountpoint, f.Mountpoint)
	r.State = StateActive
	r.ParentID = NewID(hostID, TypeHost, hostID)
	return r.WithAttr("device", f.Device).
		WithAttr("mountpoint", f.Mountpoint).
		WithAttr("type", f.FSType).
		WithAttr("options", f.Options).
		WithAttr("total_bytes", strconv.FormatUint(f.TotalBytes, 10))
}

// NetworkInterfaceInfo describes a network interface.
type NetworkInterfaceInfo struct {
	Name      string
	MAC       string
	MTU       int
	Flags     []string
	Addresses []string
	Up        bool
}

// ToResource converts an interface into a resource scoped to the host.
func (n NetworkInterfaceInfo) ToResource(hostID string) Resource {
	r := New(hostID, TypeNetworkInterface, n.Name, n.Name)
	r.ParentID = NewID(hostID, TypeHost, hostID)
	r.State = StateInactive
	if n.Up {
		r.State = StateActive
	}
	r = r.WithAttr("mac", n.MAC).WithAttr("mtu", itoa(n.MTU))
	r = r.WithAttr("addresses", joinComma(n.Addresses)).WithAttr("flags", joinComma(n.Flags))
	return r
}

func itoa(i int) string {
	if i == 0 {
		return ""
	}
	return strconv.Itoa(i)
}

func joinComma(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}
