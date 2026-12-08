// Package finops implements Kubernetes rightsizing, idle resource detection,
// node efficiency and cost allocation from the metrics the agents already
// collect (container requests / limits from the cluster collector, container
// usage from kubelet stats, Docker container stats). Prices are per-scope
// settings; nothing here depends on a cloud billing API.
package finops

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

const (
	settingsKey  = "finops"
	hoursInMonth = 730.0
	gib          = 1 << 30
)

// DefaultSettings approximate public-cloud on-demand prices (USD).
func DefaultSettings() contract.FinOpsSettings {
	return contract.FinOpsSettings{Currency: "USD", CPUHour: 0.0316, MemoryGBHour: 0.0042, Headroom: 1.2, Window: "7d", OverprovisionRatio: 0.3, IdleCPUCores: 0.005}
}

// Service is the FinOps use case.
type Service struct {
	metrics port.MetricsStore
	store   port.Store
	now     port.Clock
}

// NewService creates the service.
func NewService(m port.MetricsStore, store port.Store, now port.Clock) *Service {
	return &Service{metrics: m, store: store, now: now}
}

// Settings returns the settings of the scope.
func (s *Service) Settings(ctx context.Context, scope port.Scope) (contract.FinOpsSettings, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return contract.FinOpsSettings{}, err
	}
	return s.settings(ctx, scope), nil
}

func (s *Service) settings(ctx context.Context, scope port.Scope) contract.FinOpsSettings {
	out := DefaultSettings()
	if s.store.Settings != nil {
		// Organization defaults, then project overrides.
		scopes := []string{""}
		if scope.ProjectID != "" {
			scopes = append(scopes, scope.ProjectID)
		}
		for _, pid := range scopes {
			if b, err := s.store.Settings.Get(ctx, scope.OrganizationID, pid, settingsKey); err == nil {
				_ = json.Unmarshal(b, &out)
			}
		}
	}
	d := DefaultSettings()
	if out.CPUHour <= 0 {
		out.CPUHour = d.CPUHour
	}
	if out.MemoryGBHour <= 0 {
		out.MemoryGBHour = d.MemoryGBHour
	}
	if out.Headroom < 1 {
		out.Headroom = d.Headroom
	}
	if _, err := parseWindow(out.Window); err != nil {
		out.Window = d.Window
	}
	if out.OverprovisionRatio <= 0 || out.OverprovisionRatio >= 1 {
		out.OverprovisionRatio = d.OverprovisionRatio
	}
	if out.IdleCPUCores <= 0 {
		out.IdleCPUCores = d.IdleCPUCores
	}
	if out.Currency == "" {
		out.Currency = d.Currency
	}
	return out
}

// PutSettings stores the settings (projects:manage).
func (s *Service) PutSettings(ctx context.Context, scope port.Scope, in contract.FinOpsSettings) (contract.FinOpsSettings, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermManageProject); err != nil {
		return in, err
	}
	switch {
	case in.CPUHour < 0 || in.MemoryGBHour < 0:
		return in, fmt.Errorf("%w: prices must be >= 0", domain.ErrInvalid)
	case in.Headroom != 0 && (in.Headroom < 1 || in.Headroom > 5):
		return in, fmt.Errorf("%w: headroom must be between 1 and 5", domain.ErrInvalid)
	case len(in.Currency) > 8:
		return in, fmt.Errorf("%w: invalid currency", domain.ErrInvalid)
	}
	if in.Window != "" {
		if _, err := parseWindow(in.Window); err != nil {
			return in, err
		}
	}
	b, _ := json.Marshal(in)
	if err := s.store.Settings.Put(ctx, scope.OrganizationID, scope.ProjectID, settingsKey, b, s.now()); err != nil {
		return in, err
	}
	return s.settings(ctx, scope), nil
}

var windowRe = regexp.MustCompile(`^(\d+)([hd])$`)

func parseWindow(w string) (time.Duration, error) {
	m := windowRe.FindStringSubmatch(w)
	if m == nil {
		return 0, fmt.Errorf("%w: window must look like 24h or 7d", domain.ErrInvalid)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, fmt.Errorf("%w: invalid window", domain.ErrInvalid)
	}
	d := time.Duration(n) * time.Hour
	if m[2] == "d" {
		d *= 24
	}
	if d < time.Hour || d > 31*24*time.Hour {
		return 0, fmt.Errorf("%w: window must be between 1h and 31d", domain.ErrInvalid)
	}
	return d, nil
}

func (s *Service) instant(ctx context.Context, scope port.Scope, qs map[string]string) (map[string][]contract.MetricSeries, error) {
	out := map[string][]contract.MetricSeries{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var first error
	now := s.now()
	sem := make(chan struct{}, 4)
	for k, q := range qs {
		wg.Add(1)
		go func(k, q string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, err := s.metrics.QueryInstant(ctx, scope, q, now)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if first == nil {
					first = err
				}
				return
			}
			out[k] = r
		}(k, q)
	}
	wg.Wait()
	return out, first
}

func val(se contract.MetricSeries) float64 {
	if len(se.Points) == 0 {
		return 0
	}
	v := se.Points[len(se.Points)-1][1]
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// Pod name → workload heuristics when the pod is gone (replaced during the window).
var (
	rsPodRe  = regexp.MustCompile(`^(.+)-([a-z0-9]{6,10})-[a-z0-9]{5}$`) // Deployment: name-<rs hash>-<pod>
	stsPodRe = regexp.MustCompile(`^(.+)-\d+$`)                          // StatefulSet: name-0
	dsPodRe  = regexp.MustCompile(`^(.+)-[a-z0-9]{5}$`)                  // DaemonSet / Job: name-xxxxx
)

func workloadFromPod(pod string) string {
	// The ReplicaSet pod-template-hash practically always contains a digit;
	// words like "exporter" in node-exporter-x7k2p must not be taken for it.
	if m := rsPodRe.FindStringSubmatch(pod); m != nil && strings.ContainsAny(m[2], "0123456789") {
		return m[1]
	}
	for _, re := range []*regexp.Regexp{stsPodRe, dsPodRe} {
		if m := re.FindStringSubmatch(pod); m != nil {
			return m[1]
		}
	}
	return pod
}

type ckey struct{ cluster, ns, workload, container string }

type cstat struct {
	pods                           map[string]bool
	cpuReq, cpuLim, memReq, memLim float64
	cpuP95, cpuMax, cpuAvg         float64
	memP95, memMax, memAvg         float64
	hasUsage, hasReq               bool
}

// collect gathers per-container requests, limits and usage over the window,
// aggregated per workload container.
func (s *Service) collect(ctx context.Context, scope port.Scope, w string) (map[ckey]*cstat, error) {
	by := "k8s_cluster_name, k8s_namespace_name, k8s_pod_name, k8s_container_name"
	qs := map[string]string{
		"cpu_req": fmt.Sprintf(`max by (%s, k8s_workload) (max_over_time(k8s_container_cpu_request[%s]))`, by, w),
		"cpu_lim": fmt.Sprintf(`max by (%s, k8s_workload) (max_over_time(k8s_container_cpu_limit[%s]))`, by, w),
		"mem_req": fmt.Sprintf(`max by (%s, k8s_workload) (max_over_time(k8s_container_memory_request[%s]))`, by, w),
		"mem_lim": fmt.Sprintf(`max by (%s, k8s_workload) (max_over_time(k8s_container_memory_limit[%s]))`, by, w),
		"cpu_p95": fmt.Sprintf(`max by (%s) (quantile_over_time(0.95, k8s_container_cpu_usage[%s]))`, by, w),
		"cpu_max": fmt.Sprintf(`max by (%s) (max_over_time(k8s_container_cpu_usage[%s]))`, by, w),
		"cpu_avg": fmt.Sprintf(`max by (%s) (avg_over_time(k8s_container_cpu_usage[%s]))`, by, w),
		"mem_p95": fmt.Sprintf(`max by (%s) (quantile_over_time(0.95, k8s_container_memory_working_set[%s]))`, by, w),
		"mem_max": fmt.Sprintf(`max by (%s) (max_over_time(k8s_container_memory_working_set[%s]))`, by, w),
		"mem_avg": fmt.Sprintf(`max by (%s) (avg_over_time(k8s_container_memory_working_set[%s]))`, by, w),
		"pods":    fmt.Sprintf(`max by (k8s_cluster_name, k8s_namespace_name, k8s_pod_name, k8s_workload) (max_over_time(k8s_pod_phase[%s]))`, w),
	}
	res, err := s.instant(ctx, scope, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	podWorkload := map[string]string{}
	for _, se := range res["pods"] {
		if wl := se.Labels["k8s_workload"]; wl != "" {
			podWorkload[se.Labels["k8s_cluster_name"]+"|"+se.Labels["k8s_namespace_name"]+"|"+se.Labels["k8s_pod_name"]] = wl
		}
	}
	for _, k := range []string{"cpu_req", "cpu_lim", "mem_req", "mem_lim"} {
		for _, se := range res[k] {
			if wl := se.Labels["k8s_workload"]; wl != "" {
				podWorkload[se.Labels["k8s_cluster_name"]+"|"+se.Labels["k8s_namespace_name"]+"|"+se.Labels["k8s_pod_name"]] = wl
			}
		}
	}
	out := map[ckey]*cstat{}
	get := func(l map[string]string) (*cstat, string) {
		pod := l["k8s_pod_name"]
		wl := podWorkload[l["k8s_cluster_name"]+"|"+l["k8s_namespace_name"]+"|"+pod]
		if wl == "" {
			wl = workloadFromPod(pod)
		}
		wl = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(wl, "ReplicaSet/"), "Deployment/"), "StatefulSet/")
		k := ckey{l["k8s_cluster_name"], l["k8s_namespace_name"], wl, l["k8s_container_name"]}
		c := out[k]
		if c == nil {
			c = &cstat{pods: map[string]bool{}}
			out[k] = c
		}
		c.pods[pod] = true
		return c, pod
	}
	maxInto := func(key string, f func(c *cstat, v float64)) {
		for _, se := range res[key] {
			if se.Labels["k8s_container_name"] == "" {
				continue
			}
			c, _ := get(se.Labels)
			f(c, val(se))
		}
	}
	maxInto("cpu_req", func(c *cstat, v float64) { c.cpuReq, c.hasReq = math.Max(c.cpuReq, v), true })
	maxInto("cpu_lim", func(c *cstat, v float64) { c.cpuLim = math.Max(c.cpuLim, v) })
	maxInto("mem_req", func(c *cstat, v float64) { c.memReq, c.hasReq = math.Max(c.memReq, v), true })
	maxInto("mem_lim", func(c *cstat, v float64) { c.memLim = math.Max(c.memLim, v) })
	maxInto("cpu_p95", func(c *cstat, v float64) { c.cpuP95, c.hasUsage = math.Max(c.cpuP95, v), true })
	maxInto("cpu_max", func(c *cstat, v float64) { c.cpuMax = math.Max(c.cpuMax, v) })
	maxInto("cpu_avg", func(c *cstat, v float64) { c.cpuAvg = math.Max(c.cpuAvg, v) })
	maxInto("mem_p95", func(c *cstat, v float64) { c.memP95, c.hasUsage = math.Max(c.memP95, v), true })
	maxInto("mem_max", func(c *cstat, v float64) { c.memMax = math.Max(c.memMax, v) })
	maxInto("mem_avg", func(c *cstat, v float64) { c.memAvg = math.Max(c.memAvg, v) })
	return out, nil
}

// roundCPU rounds up to 10 millicores (min 10m).
func roundCPU(v float64) float64 { return math.Max(0.01, math.Ceil(v*100)/100) }

// roundMem rounds up to 16 MiB (min 32 MiB).
func roundMem(v float64) float64 {
	const step = 16 << 20
	return math.Max(32<<20, math.Ceil(v/step)*step)
}

func (s *Service) monthly(set contract.FinOpsSettings, cpu, mem float64) float64 {
	return (cpu*set.CPUHour + mem/gib*set.MemoryGBHour) * hoursInMonth
}

// Rightsizing returns recommendations per workload container.
func (s *Service) Rightsizing(ctx context.Context, scope port.Scope, window string) ([]contract.RightsizingRecommendation, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	if window == "" {
		window = set.Window
	}
	if _, err := parseWindow(window); err != nil {
		return nil, err
	}
	stats, err := s.collect(ctx, scope, window)
	if err != nil {
		return nil, err
	}
	var out []contract.RightsizingRecommendation
	for k, c := range stats {
		if !c.hasUsage && !c.hasReq {
			continue
		}
		r := contract.RightsizingRecommendation{Cluster: k.cluster, Namespace: k.ns, Workload: k.workload, Container: k.container, Pods: len(c.pods),
			CPURequest: c.cpuReq, CPULimit: c.cpuLim, CPUP95: c.cpuP95, CPUMax: c.cpuMax, MemRequest: c.memReq, MemLimit: c.memLim, MemP95: c.memP95, MemMax: c.memMax}
		r.CPURecommended = roundCPU(c.cpuP95 * set.Headroom)
		r.MemRecommended = roundMem(c.memMax * set.Headroom)
		replicas := float64(max(1, r.Pods))
		if !c.hasUsage {
			r.Status, r.Reasons = contract.RightsizeOK, []string{"no usage data in the window (kubelet stats missing)"}
			r.CPURecommended, r.MemRecommended = c.cpuReq, c.memReq
		} else {
			switch {
			case c.cpuReq == 0 || c.memReq == 0:
				r.Status = contract.RightsizeMissing
				if c.cpuReq == 0 {
					r.Reasons = append(r.Reasons, "no CPU request: the scheduler cannot place the pod reliably")
				}
				if c.memReq == 0 {
					r.Reasons = append(r.Reasons, "no memory request: first candidate for eviction under memory pressure")
				}
			default:
				r.Status = contract.RightsizeOK
				if c.cpuP95 < c.cpuReq*set.OverprovisionRatio && c.cpuReq-r.CPURecommended >= 0.05 {
					r.Status = contract.RightsizeOver
					r.Reasons = append(r.Reasons, fmt.Sprintf("CPU P95 %.0fm is %.0f%% of the request %.0fm", c.cpuP95*1000, 100*c.cpuP95/c.cpuReq, c.cpuReq*1000))
				}
				if c.memMax < c.memReq*set.OverprovisionRatio && c.memReq-r.MemRecommended >= 64<<20 {
					r.Status = contract.RightsizeOver
					r.Reasons = append(r.Reasons, fmt.Sprintf("memory max %.0f MiB is %.0f%% of the request %.0f MiB", c.memMax/(1<<20), 100*c.memMax/c.memReq, c.memReq/(1<<20)))
				}
				if c.cpuP95 > c.cpuReq*0.9 {
					r.Status = contract.RightsizeUnder
					r.Reasons = append(r.Reasons, fmt.Sprintf("CPU P95 %.0fm exceeds 90%% of the request", c.cpuP95*1000))
				}
				if c.memLim > 0 && c.memMax > c.memLim*0.9 {
					r.Status = contract.RightsizeUnder
					r.Reasons = append(r.Reasons, fmt.Sprintf("memory max %.0f MiB is above 90%% of the limit (OOM kill risk)", c.memMax/(1<<20)))
				}
				if c.cpuLim > 0 && c.cpuMax >= c.cpuLim*0.95 {
					r.Reasons = append(r.Reasons, "CPU usage reaches the limit: the container is likely throttled")
				}
			}
		}
		r.MonthlyCost = s.monthly(set, c.cpuReq, c.memReq) * replicas
		if r.Status == contract.RightsizeOver || r.Status == contract.RightsizeUnder {
			r.MonthlySavings = (s.monthly(set, c.cpuReq, c.memReq) - s.monthly(set, r.CPURecommended, r.MemRecommended)) * replicas
		}
		out = append(out, r)
	}
	order := map[string]int{contract.RightsizeUnder: 0, contract.RightsizeMissing: 1, contract.RightsizeOver: 2, contract.RightsizeOK: 3}
	sort.Slice(out, func(i, j int) bool {
		if order[out[i].Status] != order[out[j].Status] {
			return order[out[i].Status] < order[out[j].Status]
		}
		return out[i].MonthlySavings > out[j].MonthlySavings
	})
	return out, nil
}

// Idle lists Docker containers and Kubernetes workloads with (almost) no
// CPU and network activity over the window.
func (s *Service) Idle(ctx context.Context, scope port.Scope, window string) ([]contract.IdleResource, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	if window == "" {
		window = set.Window
	}
	if _, err := parseWindow(window); err != nil {
		return nil, err
	}
	qs := map[string]string{
		"d_cpu": fmt.Sprintf(`max by (host_name, container_name) (avg_over_time(container_cpu_utilization[%s]))`, window),
		"d_mem": fmt.Sprintf(`max by (host_name, container_name) (avg_over_time(container_memory_usage[%s]))`, window),
		"d_net": fmt.Sprintf(`sum by (host_name, container_name) (rate(container_network_io[%s]))`, window),
		"d_up":  fmt.Sprintf(`min by (host_name, container_name) (min_over_time(container_up[%s]))`, window),
	}
	res, err := s.instant(ctx, scope, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	dmem := map[string]float64{}
	dnet := map[string]float64{}
	up := map[string]float64{}
	for _, se := range res["d_mem"] {
		dmem[se.Labels["host_name"]+"|"+se.Labels["container_name"]] = val(se)
	}
	for _, se := range res["d_net"] {
		dnet[se.Labels["host_name"]+"|"+se.Labels["container_name"]] = val(se)
	}
	for _, se := range res["d_up"] {
		up[se.Labels["host_name"]+"|"+se.Labels["container_name"]] = val(se)
	}
	var out []contract.IdleResource
	for _, se := range res["d_cpu"] {
		k := se.Labels["host_name"] + "|" + se.Labels["container_name"]
		cpu := val(se)
		if cpu >= 0.002 || dnet[k] >= 1024 || up[k] < 1 { // < 0.2 % of the host CPU, < 1 KiB/s, running the whole window
			continue
		}
		out = append(out, contract.IdleResource{Kind: "docker_container", Name: se.Labels["container_name"], Host: se.Labels["host_name"], CPUAvg: cpu, MemAvg: dmem[k],
			NetBytesSec: dnet[k], Reason: fmt.Sprintf("%.2f%% of host CPU and %.0f B/s network on average over %s", cpu*100, dnet[k], window)})
	}
	stats, err := s.collect(ctx, scope, window)
	if err == nil {
		type wk struct{ cluster, ns, wl string }
		agg := map[wk]*contract.IdleResource{}
		reqCost := map[wk]float64{}
		for k, c := range stats {
			if !c.hasUsage {
				continue
			}
			key := wk{k.cluster, k.ns, k.workload}
			a := agg[key]
			if a == nil {
				a = &contract.IdleResource{Kind: "k8s_workload", Name: k.workload, Cluster: k.cluster, Namespace: k.ns}
				agg[key] = a
			}
			a.CPUAvg += c.cpuAvg
			a.MemAvg += c.memAvg
			reqCost[key] += s.monthly(set, c.cpuReq, c.memReq) * float64(max(1, len(c.pods)))
		}
		for key, a := range agg {
			if a.CPUAvg >= set.IdleCPUCores || key.ns == "kube-system" {
				continue
			}
			a.MonthlyCost = reqCost[key]
			a.Reason = fmt.Sprintf("%.1f millicores on average over %s", a.CPUAvg*1000, window)
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].MonthlyCost > out[j].MonthlyCost || (out[i].MonthlyCost == out[j].MonthlyCost && out[i].Name < out[j].Name)
	})
	return out, nil
}

// Nodes compares allocatable, requested and used resources per node.
func (s *Service) Nodes(ctx context.Context, scope port.Scope) ([]contract.NodeEfficiency, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	by := "k8s_cluster_name, k8s_node_name"
	qs := map[string]string{
		"cpu_alloc": fmt.Sprintf(`max by (%s) (k8s_node_cpu_allocatable)`, by),
		"mem_alloc": fmt.Sprintf(`max by (%s) (k8s_node_memory_allocatable)`, by),
		"cpu_req":   fmt.Sprintf(`sum by (%s) (k8s_container_cpu_request)`, by),
		"mem_req":   fmt.Sprintf(`sum by (%s) (k8s_container_memory_request)`, by),
		"cpu_used":  fmt.Sprintf(`max by (%s) (avg_over_time(k8s_node_cpu_usage[1h]))`, by),
		"mem_used":  fmt.Sprintf(`max by (%s) (avg_over_time(k8s_node_memory_working_set[1h]))`, by),
	}
	res, err := s.instant(ctx, scope, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	nodes := map[string]*contract.NodeEfficiency{}
	get := func(l map[string]string) *contract.NodeEfficiency {
		k := l["k8s_cluster_name"] + "|" + l["k8s_node_name"]
		n := nodes[k]
		if n == nil {
			n = &contract.NodeEfficiency{Cluster: l["k8s_cluster_name"], Node: l["k8s_node_name"]}
			nodes[k] = n
		}
		return n
	}
	for key, f := range map[string]func(n *contract.NodeEfficiency, v float64){
		"cpu_alloc": func(n *contract.NodeEfficiency, v float64) { n.CPUAllocatable = v },
		"mem_alloc": func(n *contract.NodeEfficiency, v float64) { n.MemAllocatable = v },
		"cpu_req":   func(n *contract.NodeEfficiency, v float64) { n.CPURequested = v },
		"mem_req":   func(n *contract.NodeEfficiency, v float64) { n.MemRequested = v },
		"cpu_used":  func(n *contract.NodeEfficiency, v float64) { n.CPUUsed = v },
		"mem_used":  func(n *contract.NodeEfficiency, v float64) { n.MemUsed = v },
	} {
		for _, se := range res[key] {
			if se.Labels["k8s_node_name"] == "" {
				continue
			}
			f(get(se.Labels), val(se))
		}
	}
	out := make([]contract.NodeEfficiency, 0, len(nodes))
	for _, n := range nodes {
		if n.CPUAllocatable == 0 && n.MemAllocatable == 0 {
			continue
		}
		n.MonthlyCost = s.monthly(set, n.CPUAllocatable, n.MemAllocatable)
		n.MonthlyIdleCost = s.monthly(set, math.Max(0, n.CPUAllocatable-n.CPUUsed), math.Max(0, n.MemAllocatable-n.MemUsed))
		if n.CPUAllocatable > 0 {
			n.RequestedPercent = n.CPURequested / n.CPUAllocatable
			n.UsedPercent = n.CPUUsed / n.CPUAllocatable
		}
		out = append(out, *n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MonthlyIdleCost > out[j].MonthlyIdleCost })
	return out, nil
}

// Costs allocates the monthly cost (max of request and usage) per group:
// namespace, workload or cluster.
func (s *Service) Costs(ctx context.Context, scope port.Scope, groupBy, window string) ([]contract.CostAllocation, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	if window == "" {
		window = set.Window
	}
	if _, err := parseWindow(window); err != nil {
		return nil, err
	}
	stats, err := s.collect(ctx, scope, window)
	if err != nil {
		return nil, err
	}
	agg := map[string]*contract.CostAllocation{}
	for k, c := range stats {
		var g string
		switch groupBy {
		case "workload":
			g = k.ns + "/" + k.workload
		case "cluster":
			g = firstNonEmpty(k.cluster, "default")
		case "", "namespace":
			g = k.ns
		default:
			return nil, fmt.Errorf("%w: group_by must be namespace, workload or cluster", domain.ErrInvalid)
		}
		a := agg[g]
		if a == nil {
			a = &contract.CostAllocation{Group: g}
			if groupBy != "cluster" {
				a.Cluster = k.cluster
			}
			agg[g] = a
		}
		replicas := float64(max(1, len(c.pods)))
		a.CPUCores += math.Max(c.cpuReq, c.cpuAvg) * replicas
		a.MemoryBytes += math.Max(c.memReq, c.memAvg) * replicas
		a.CPUUsed += c.cpuAvg * replicas
		a.MemUsed += c.memAvg * replicas
	}
	out := make([]contract.CostAllocation, 0, len(agg))
	for _, a := range agg {
		a.MonthlyCost = s.monthly(set, a.CPUCores, a.MemoryBytes)
		if a.MonthlyCost > 0 {
			a.Efficiency = s.monthly(set, a.CPUUsed, a.MemUsed) / a.MonthlyCost
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MonthlyCost > out[j].MonthlyCost })
	return out, nil
}

// Summary aggregates the FinOps overview.
func (s *Service) Summary(ctx context.Context, scope port.Scope) (contract.FinOpsSummary, error) {
	set, err := s.Settings(ctx, scope)
	if err != nil {
		return contract.FinOpsSummary{}, err
	}
	out := contract.FinOpsSummary{Currency: set.Currency, Window: set.Window}
	recs, err := s.Rightsizing(ctx, scope, "")
	if err != nil {
		return out, err
	}
	var cpuUsed, cpuReq, memUsed, memReq float64
	stats, _ := s.collect(ctx, scope, set.Window)
	for _, c := range stats {
		replicas := float64(max(1, len(c.pods)))
		if c.cpuReq > 0 {
			cpuUsed += c.cpuAvg * replicas
			cpuReq += c.cpuReq * replicas
		}
		if c.memReq > 0 {
			memUsed += c.memAvg * replicas
			memReq += c.memReq * replicas
		}
	}
	if cpuReq > 0 {
		out.CPUEfficiency = cpuUsed / cpuReq
	}
	if memReq > 0 {
		out.MemoryEfficiency = memUsed / memReq
	}
	for _, r := range recs {
		out.HasKubernetesData = true
		out.MonthlyCost += r.MonthlyCost
		switch r.Status {
		case contract.RightsizeOver:
			out.Overprovisioned++
			out.PotentialSavings += math.Max(0, r.MonthlySavings)
		case contract.RightsizeUnder:
			out.Underprovisioned++
		case contract.RightsizeMissing:
			out.MissingRequests++
		}
	}
	if idle, err := s.Idle(ctx, scope, ""); err == nil {
		out.IdleResources = len(idle)
	}
	if nodes, err := s.Nodes(ctx, scope); err == nil {
		out.ClusterNodes = len(nodes)
		for _, n := range nodes {
			out.NodesIdleCost += n.MonthlyIdleCost
		}
	}
	return out, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
