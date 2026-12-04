// Package filesystem implements filesystem / disk / mount discovery.
package filesystem

import (
	"context"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// IgnoredFSTypes are pseudo filesystems excluded from discovery and metrics.
var IgnoredFSTypes = map[string]bool{
	"autofs": true, "binfmt_misc": true, "bpf": true, "cgroup": true, "cgroup2": true, "configfs": true,
	"debugfs": true, "devpts": true, "devtmpfs": true, "fusectl": true, "hugetlbfs": true, "mqueue": true,
	"nsfs": true, "overlay": true, "proc": true, "procfs": true, "pstore": true, "rpc_pipefs": true,
	"securityfs": true, "selinuxfs": true, "squashfs": true, "sysfs": true, "tracefs": true, "devfs": true,
	"nullfs": true, "tmpfs": true, "ramfs": true, "shm": true, "fuse.lxcfs": true, "efivarfs": true,
}

// Relevant reports whether a partition should be observed.
func Relevant(p disk.PartitionStat) bool {
	if IgnoredFSTypes[p.Fstype] {
		return false
	}
	mp := p.Mountpoint
	for _, prefix := range []string{"/proc", "/sys", "/dev", "/run/", "/var/lib/docker/", "/var/lib/kubelet/", "/snap/", "/System/Volumes/VM", "/System/Volumes/Preboot", "/System/Volumes/Update", "/System/Volumes/xarts", "/System/Volumes/iSCPreboot", "/System/Volumes/Hardware", "/private/var/vm"} {
		if strings.HasPrefix(mp, prefix) {
			return false
		}
	}
	return true
}

// Discovery discovers mounted filesystems.
type Discovery struct {
	hostID string
}

// NewDiscovery creates the module.
func NewDiscovery(hostID string) *Discovery { return &Discovery{hostID: hostID} }

// Name implements Discovery.
func (d *Discovery) Name() string { return "filesystem" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil && len(parts) == 0 {
		return nil, err
	}
	var out []resource.Resource
	seen := map[string]bool{}
	for _, p := range parts {
		if !Relevant(p) || seen[p.Mountpoint] {
			continue
		}
		seen[p.Mountpoint] = true
		fi := resource.FilesystemInfo{Device: p.Device, Mountpoint: p.Mountpoint, FSType: p.Fstype, Options: strings.Join(p.Opts, ",")}
		if u, err := disk.UsageWithContext(ctx, p.Mountpoint); err == nil {
			fi.TotalBytes = u.Total
		}
		out = append(out, fi.ToResource(d.hostID))
	}
	if ios, err := disk.IOCountersWithContext(ctx); err == nil {
		for name, io := range ios {
			r := resource.New(d.hostID, resource.TypeDisk, name, name)
			r.ParentID = resource.NewID(d.hostID, resource.TypeHost, d.hostID)
			r.State = resource.StateActive
			r = r.WithAttr("disk.serial", io.SerialNumber).WithAttr("disk.label", io.Label)
			out = append(out, r)
		}
	}
	return out, nil
}
