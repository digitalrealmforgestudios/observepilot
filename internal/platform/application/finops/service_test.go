package finops

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// fakeMetrics answers by metric name found in the query.
type fakeMetrics struct {
	data map[string][]contract.MetricSeries
}

func (f *fakeMetrics) QueryRange(context.Context, port.Scope, string, time.Time, time.Time, time.Duration) ([]contract.MetricSeries, error) {
	return nil, nil
}
func (f *fakeMetrics) QueryInstant(_ context.Context, _ port.Scope, q string, _ time.Time) ([]contract.MetricSeries, error) {
	for k, v := range f.data {
		if strings.Contains(q, k) {
			return v, nil
		}
	}
	return nil, nil
}
func (f *fakeMetrics) LabelValues(context.Context, port.Scope, string, []string, time.Time, time.Time) ([]string, error) {
	return nil, nil
}
func (f *fakeMetrics) Ping(context.Context) error { return nil }

func series(pod, container string, v float64) contract.MetricSeries {
	return contract.MetricSeries{Labels: map[string]string{"k8s_cluster_name": "prod", "k8s_namespace_name": "shop", "k8s_pod_name": pod, "k8s_container_name": container},
		Points: [][2]float64{{0, v}}}
}

func TestRightsizing(t *testing.T) {
	m := &fakeMetrics{data: map[string][]contract.MetricSeries{
		// order matters only for disambiguation; keys are unique metric fragments
		"quantile_over_time(0.95, k8s_container_cpu_usage":          {series("api-7d4b9c8f6-abcde", "api", 0.05)},
		"max_over_time(k8s_container_cpu_usage":                     {series("api-7d4b9c8f6-abcde", "api", 0.1)},
		"avg_over_time(k8s_container_cpu_usage":                     {series("api-7d4b9c8f6-abcde", "api", 0.03)},
		"quantile_over_time(0.95, k8s_container_memory_working_set": {series("api-7d4b9c8f6-abcde", "api", 100<<20)},
		"max_over_time(k8s_container_memory_working_set":            {series("api-7d4b9c8f6-abcde", "api", 120<<20)},
		"avg_over_time(k8s_container_memory_working_set":            {series("api-7d4b9c8f6-abcde", "api", 90<<20)},
		"k8s_container_cpu_request":                                 {series("api-7d4b9c8f6-abcde", "api", 1)},
		"k8s_container_memory_request":                              {series("api-7d4b9c8f6-abcde", "api", 1<<30)},
	}}
	svc := NewService(m, memory.New(), time.Now)
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{Memberships: map[string]organization.Role{"org": organization.RoleViewer}})
	recs, err := svc.Rightsizing(ctx, port.Scope{OrganizationID: "org"}, "7d")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("recs: %+v", recs)
	}
	r := recs[0]
	if r.Workload != "api" || r.Status != contract.RightsizeOver || r.CPURecommended != 0.06 || r.MonthlySavings <= 0 {
		t.Fatalf("recommendation: %+v", r)
	}
	if r.MemRecommended != 144<<20 {
		t.Fatalf("memory recommendation = %v", r.MemRecommended/(1<<20))
	}
}

func TestWorkloadFromPod(t *testing.T) {
	for pod, want := range map[string]string{"api-7d4b9c8f6-abcde": "api", "db-0": "db", "node-exporter-x7k2p": "node-exporter", "standalone": "standalone"} {
		if got := workloadFromPod(pod); got != want {
			t.Errorf("%s → %s, want %s", pod, got, want)
		}
	}
}
