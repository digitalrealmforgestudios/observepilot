// Package host implements host, CPU, memory and hardware discovery.
package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	gohost "github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Probe gathers host information. hostIDOverride / hostnameOverride come from configuration.
func Probe(ctx context.Context, hostIDOverride, hostnameOverride string) (resource.HostInfo, error) {
	info := resource.HostInfo{OS: runtime.GOOS, KernelArch: runtime.GOARCH, Hardware: map[string]string{}}
	hi, err := gohost.InfoWithContext(ctx)
	if err == nil && hi != nil {
		info.Hostname = hi.Hostname
		info.HostID = hi.HostID
		info.OS = hi.OS
		info.Platform = hi.Platform
		info.PlatformFamily = hi.PlatformFamily
		info.PlatformVersion = hi.PlatformVersion
		info.KernelVersion = hi.KernelVersion
		if hi.KernelArch != "" {
			info.KernelArch = hi.KernelArch
		}
		info.BootTime = time.Unix(int64(hi.BootTime), 0)
		info.Uptime = time.Duration(hi.Uptime) * time.Second
		info.VirtualizationSystem = hi.VirtualizationSystem
		info.VirtualizationRole = hi.VirtualizationRole
	}
	if info.Hostname == "" {
		info.Hostname, _ = os.Hostname()
	}
	if hostnameOverride != "" {
		info.Hostname = hostnameOverride
	}
	if hostIDOverride != "" {
		info.HostID = hostIDOverride
	}
	if info.HostID == "" {
		// Fall back to a stable hash; never leave the host without identity.
		h := sha256.Sum256([]byte(info.Hostname + "|" + info.OS + "|" + info.KernelArch))
		info.HostID = "h-" + hex.EncodeToString(h[:12])
	}

	if cpus, err := cpu.InfoWithContext(ctx); err == nil && len(cpus) > 0 {
		info.CPUModel = strings.TrimSpace(cpus[0].ModelName)
		info.CPUVendor = cpus[0].VendorID
		info.CPUMHz = cpus[0].Mhz
		sockets := map[string]struct{}{}
		for _, c := range cpus {
			sockets[c.PhysicalID] = struct{}{}
		}
		info.CPUSockets = len(sockets)
		info.Hardware["cpu.family"] = cpus[0].Family
		info.Hardware["cpu.cache_kb"] = itoa(int(cpus[0].CacheSize))
		if len(cpus[0].Flags) > 0 {
			for _, f := range []string{"vmx", "svm", "hypervisor", "avx2", "aes"} {
				if contains(cpus[0].Flags, f) {
					info.Hardware["cpu.flag."+f] = "true"
				}
			}
		}
	}
	if n, err := cpu.CountsWithContext(ctx, false); err == nil {
		info.CPUPhysicalCores = n
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil {
		info.CPULogicalCores = n
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		info.MemoryTotalBytes = vm.Total
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		info.SwapTotalBytes = sw.Total
	}
	for k, v := range readDMI() {
		info.Hardware[k] = v
	}
	return info, nil
}

// readDMI reads hardware vendor information on Linux (best effort, no root needed).
func readDMI() map[string]string {
	out := map[string]string{}
	if runtime.GOOS != "linux" {
		return out
	}
	root := os.Getenv("HOST_SYS")
	if root == "" {
		root = "/sys"
	}
	for key, file := range map[string]string{
		"vendor":       "class/dmi/id/sys_vendor",
		"product":      "class/dmi/id/product_name",
		"bios.vendor":  "class/dmi/id/bios_vendor",
		"bios.version": "class/dmi/id/bios_version",
		"board.vendor": "class/dmi/id/board_vendor",
		"board.name":   "class/dmi/id/board_name",
		"chassis.type": "class/dmi/id/chassis_type",
	} {
		if b, err := os.ReadFile(root + "/" + file); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				out[key] = v
			}
		}
	}
	return out
}

// Discovery is the host discovery module.
type Discovery struct {
	hostIDOverride   string
	hostnameOverride string

	mu   sync.RWMutex
	info resource.HostInfo
}

// NewDiscovery creates the module with an initial probe result.
func NewDiscovery(info resource.HostInfo, hostIDOverride, hostnameOverride string) *Discovery {
	return &Discovery{info: info, hostIDOverride: hostIDOverride, hostnameOverride: hostnameOverride}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "host" }

// Info returns the latest host info.
func (d *Discovery) Info() resource.HostInfo {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.info
}

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	info, err := Probe(ctx, d.hostIDOverride, d.hostnameOverride)
	if err != nil {
		return nil, err
	}
	// Host identity must never change at runtime.
	d.mu.Lock()
	info.HostID = d.info.HostID
	d.info = info
	d.mu.Unlock()
	r := info.ToResource()
	// Uptime changes every run; keep it out of the fingerprint by not storing it.
	return []resource.Resource{r}, nil
}

func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

func itoa(i int) string {
	if i == 0 {
		return ""
	}
	const digits = "0123456789"
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = digits[i%10]
		i /= 10
	}
	return string(b[pos:])
}
