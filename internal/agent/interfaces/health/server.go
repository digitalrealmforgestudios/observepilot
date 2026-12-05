// Package health exposes a local-only HTTP endpoint (127.0.0.1) for agent
// health, status, inventory and Prometheus self-metrics. It never requires
// inbound public ports (AGENTS.md §11.1).
package health

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Source provides live agent state.
type Source struct {
	Status    func() contract.HeartbeatRequest
	Inventory func() []contract.Resource
	Identity  func() (control.Credentials, bool)
}

// Server is the local health server.
type Server struct {
	log *zap.Logger
	srv *http.Server
	reg *prometheus.Registry
}

// New creates the server bound to addr. Non-loopback addresses are rejected.
func New(log *zap.Logger, addr string, src Source) (*Server, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("health.listen must be a loopback address (e.g. 127.0.0.1:8790)")
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	registerGauges(reg, src)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, _ *http.Request) {
		st := src.Status()
		creds, enrolled := src.Identity()
		writeJSON(w, http.StatusOK, map[string]any{
			"enrolled": enrolled, "agent_id": creds.AgentID, "organization_id": creds.OrganizationID, "project_id": creds.ProjectID,
			"platform_url": creds.PlatformURL, "status": st,
		})
	})
	mux.HandleFunc("/inventory", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, src.Inventory())
	})
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	return &Server{log: log, reg: reg, srv: &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}}, nil
}

// Start serves in the background.
func (s *Server) Start() {
	go func() {
		if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Warn("local health server stopped", zap.Error(err))
		}
	}()
}

// Stop shuts the server down.
func (s *Server) Stop(ctx context.Context) error { return s.srv.Shutdown(ctx) }

func registerGauges(reg *prometheus.Registry, src Source) {
	stat := func(f func(contract.AgentStats) float64) func() float64 {
		return func() float64 { return f(src.Status().Stats) }
	}
	for name, fn := range map[string]func() float64{
		"observepilot_agent_queue_items":       stat(func(s contract.AgentStats) float64 { return float64(s.QueueItems) }),
		"observepilot_agent_queue_bytes":       stat(func(s contract.AgentStats) float64 { return float64(s.QueueBytes) }),
		"observepilot_agent_dropped_total":     stat(func(s contract.AgentStats) float64 { return float64(s.Dropped) }),
		"observepilot_agent_export_retries":    stat(func(s contract.AgentStats) float64 { return float64(s.ExportRetries) }),
		"observepilot_agent_exported_batches":  stat(func(s contract.AgentStats) float64 { return float64(s.Exported) }),
		"observepilot_agent_resources_tracked": stat(func(s contract.AgentStats) float64 { return float64(s.ResourcesTracked) }),
	} {
		reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: "ObservePilot agent self-monitoring"}, fn))
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
