package integration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

type sink struct {
	mu sync.Mutex
	ms []telemetry.Metric
}

func (s *sink) EmitMetrics(_ context.Context, ms ...telemetry.Metric) {
	s.mu.Lock()
	s.ms = append(s.ms, ms...)
	s.mu.Unlock()
}
func (s *sink) EmitLogs(context.Context, ...telemetry.LogRecord) {}
func (s *sink) get(name string) (telemetry.Metric, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.ms {
		if m.Name == name {
			return m, true
		}
	}
	return telemetry.Metric{}, false
}

const exposition = `# HELP pg_up Whether the last scrape of metrics from PostgreSQL was able to connect to the server.
# TYPE pg_up gauge
pg_up 1
# TYPE pg_stat_database_xact_commit counter
pg_stat_database_xact_commit{datname="app"} 1234
# TYPE http_request_duration_seconds histogram
http_request_duration_seconds_bucket{le="0.1"} 5
http_request_duration_seconds_bucket{le="+Inf"} 7
http_request_duration_seconds_sum 1.5
http_request_duration_seconds_count 7
`

func TestPrometheusScraper(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(exposition)) }))
	defer srv.Close()
	s := &sink{}
	st := NewStatus()
	sc := NewPrometheusScraper(s, st, PrometheusOptions{Name: "db1", Kind: "postgres", URL: srv.URL})
	if err := sc.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, ok := s.get("pg_up"); !ok || m.Points[0].Value != 1 || m.Resource["integration.kind"] != "postgres" {
		t.Fatalf("pg_up missing: %+v", m)
	}
	if m, ok := s.get("pg_stat_database_xact_commit"); !ok || m.Type != telemetry.Sum || m.Points[0].Attributes["datname"] != "app" {
		t.Fatalf("counter conversion wrong: %+v", m)
	}
	if m, ok := s.get("http_request_duration_seconds_bucket"); !ok || len(m.Points) != 2 {
		t.Fatalf("histogram buckets missing: %+v", m)
	}
	if !st.Configured("postgres") {
		t.Fatal("status not recorded")
	}
}

func TestNginxStubStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "Active connections: 3 \nserver accepts handled requests\n 10 10 42 \nReading: 0 Writing: 1 Waiting: 2 \n")
	}))
	defer srv.Close()
	s := &sink{}
	if err := NewNginx(s, NewStatus(), "web", srv.URL).Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, ok := s.get("nginx.requests"); !ok || m.Points[0].Value != 42 {
		t.Fatalf("nginx.requests wrong: %+v", m)
	}
}

func TestParseRedisInfo(t *testing.T) {
	kv := ParseRedisInfo("# Server\r\nredis_version:7.2.4\r\n# Clients\r\nconnected_clients:12\r\ndb0:keys=5,expires=0,avg_ttl=0\r\n")
	if kv["redis_version"] != "7.2.4" || kv["connected_clients"] != "12" || !strings.HasPrefix(kv["db0"], "keys=5") {
		t.Fatalf("unexpected %v", kv)
	}
}

func TestHTTPAndTCPProbes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer srv.Close()
	s := &sink{}
	st := NewStatus()
	p := &HTTPProbe{ID: "api", URL: srv.URL, Sink: s, Status: st}
	if err := p.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.get("probe.success"); m.Points[0].Value != 0 {
		t.Fatal("503 must not be reported as healthy")
	}
	caps := st.Capabilities(context.Background())
	if len(caps) != 1 || caps[0].Status != contract.CapabilityError {
		t.Fatalf("probe failure not reported: %+v", caps)
	}

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	s2 := &sink{}
	tp := &TCPProbe{ID: "db", Address: ln.Addr().String(), Sink: s2, Status: NewStatus()}
	_ = tp.Collect(context.Background())
	if m, _ := s2.get("probe.success"); m.Points[0].Value != 1 {
		t.Fatal("tcp probe should succeed")
	}
}

func TestAutoDetectorRegistersFactories(t *testing.T) {
	var registered []string
	st := NewStatus()
	ad := NewAutoDetector(Deps{Sink: &sink{}, Status: st}, time.Second, func(c collector.MetricCollector, _ time.Duration) error {
		registered = append(registered, c.Name())
		return nil
	})
	ad.Reconcile([]resource.AppServiceInfo{
		{Kind: "redis", Name: "redis", Deployment: "host", Integration: "redis", Ports: []uint32{6379}},
		{Kind: "postgresql", Name: "postgresql", Deployment: "host", Integration: "postgres"},
	})
	// postgres requires an exporter + credentials, so it is not auto-registered.
	if len(registered) != 1 || registered[0] != "integration:redis:redis-auto" {
		t.Fatalf("unexpected auto registrations: %v", registered)
	}
	// Reconciling again must not register duplicates.
	ad.Reconcile([]resource.AppServiceInfo{{Kind: "redis", Name: "redis", Deployment: "host", Integration: "redis"}})
	if len(registered) != 1 {
		t.Fatalf("duplicate registration: %v", registered)
	}
}
