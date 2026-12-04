// Package process implements process discovery. The Scanner is shared with
// the process metric collector so the process table is read once per cycle.
package process

import (
	"context"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Snapshot is the result of one process table scan.
type Snapshot struct {
	Time      time.Time
	Processes []resource.ProcessInfo
	States    map[string]int
}

type cpuSample struct {
	total float64
	at    time.Time
}

// Scanner reads the process table with a small cache.
type Scanner struct {
	ttl    time.Duration
	numCPU int

	mu      sync.Mutex
	last    *Snapshot
	prevCPU map[int32]cpuSample
}

// NewScanner creates a scanner whose results are cached for ttl.
func NewScanner(ttl time.Duration) *Scanner {
	n, _ := cpu.Counts(true)
	if n <= 0 {
		n = runtime.NumCPU()
	}
	return &Scanner{ttl: ttl, numCPU: n, prevCPU: map[int32]cpuSample{}}
}

// Scan returns a (possibly cached) snapshot.
func (s *Scanner) Scan(ctx context.Context) (*Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil && time.Since(s.last.Time) < s.ttl {
		return s.last, nil
	}
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	snap := &Snapshot{Time: now, States: map[string]int{}}
	nextCPU := make(map[int32]cpuSample, len(procs))
	for _, p := range procs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		info := resource.ProcessInfo{PID: p.Pid}
		info.Name, _ = p.NameWithContext(ctx)
		if info.Name == "" {
			continue // process exited during the scan
		}
		info.PPID, _ = p.PpidWithContext(ctx)
		info.Executable, _ = p.ExeWithContext(ctx)
		info.Username, _ = p.UsernameWithContext(ctx)
		if st, err := p.StatusWithContext(ctx); err == nil && len(st) > 0 {
			info.State = st[0]
		}
		if ct, err := p.CreateTimeWithContext(ctx); err == nil {
			info.StartTime = time.UnixMilli(ct)
		}
		if mi, err := p.MemoryInfoWithContext(ctx); err == nil {
			info.MemoryRSS = mi.RSS
		}
		info.MemPercent, _ = p.MemoryPercentWithContext(ctx)
		info.OpenFDs, _ = p.NumFDsWithContext(ctx)
		info.Threads, _ = p.NumThreadsWithContext(ctx)
		if t, err := p.TimesWithContext(ctx); err == nil {
			total := t.User + t.System
			if prev, ok := s.prevCPU[p.Pid]; ok && now.After(prev.at) && total >= prev.total {
				info.CPUPercent = (total - prev.total) / now.Sub(prev.at).Seconds() / float64(s.numCPU) * 100
			}
			nextCPU[p.Pid] = cpuSample{total: total, at: now}
		}
		state := strings.ToLower(info.State)
		if state == "" {
			state = "unknown"
		}
		snap.States[state]++
		snap.Processes = append(snap.Processes, info)
	}
	s.prevCPU = nextCPU
	s.last = snap
	return snap, nil
}

// TopN returns the union of the n most CPU- and memory-intensive processes.
func TopN(procs []resource.ProcessInfo, n int) []resource.ProcessInfo {
	if n <= 0 || len(procs) <= n {
		return procs
	}
	byCPU := append([]resource.ProcessInfo(nil), procs...)
	sort.Slice(byCPU, func(i, j int) bool { return byCPU[i].CPUPercent > byCPU[j].CPUPercent })
	byMem := append([]resource.ProcessInfo(nil), procs...)
	sort.Slice(byMem, func(i, j int) bool { return byMem[i].MemoryRSS > byMem[j].MemoryRSS })
	seen := map[int32]bool{}
	var out []resource.ProcessInfo
	for _, list := range [][]resource.ProcessInfo{byCPU[:n], byMem[:n]} {
		for _, p := range list {
			if !seen[p.PID] {
				seen[p.PID] = true
				out = append(out, p)
			}
		}
	}
	return out
}
