package process

import (
	"context"
	"regexp"
	"sort"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Discovery publishes long-running processes into the inventory. Short-lived
// processes and kernel threads are skipped to avoid inventory churn; the
// total is capped to bound inventory size.
type Discovery struct {
	hostID  string
	scanner *Scanner
	minAge  time.Duration
	max     int
	exclude []*regexp.Regexp
}

// NewDiscovery creates the module.
func NewDiscovery(hostID string, scanner *Scanner, exclude []string) *Discovery {
	d := &Discovery{hostID: hostID, scanner: scanner, minAge: time.Minute, max: 1000}
	for _, p := range exclude {
		if re, err := regexp.Compile(p); err == nil {
			d.exclude = append(d.exclude, re)
		}
	}
	return d
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "process" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	snap, err := d.scanner.Scan(ctx)
	if err != nil {
		return nil, err
	}
	var candidates []resource.ProcessInfo
	for _, p := range snap.Processes {
		if p.PID <= 1 && p.Name == "" {
			continue
		}
		if IsKernelThread(p) {
			continue
		}
		if !p.StartTime.IsZero() && snap.Time.Sub(p.StartTime) < d.minAge {
			continue
		}
		if matches(d.exclude, p.Name) {
			continue
		}
		candidates = append(candidates, p)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].MemoryRSS > candidates[j].MemoryRSS })
	if len(candidates) > d.max {
		candidates = candidates[:d.max]
	}
	out := make([]resource.Resource, 0, len(candidates))
	for _, p := range candidates {
		out = append(out, p.ToResource(d.hostID))
	}
	return out, nil
}

// IsKernelThread detects Linux kernel threads (children of kthreadd without executable).
func IsKernelThread(p resource.ProcessInfo) bool {
	return p.Executable == "" && (p.PPID == 2 || p.PID == 2)
}

func matches(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
