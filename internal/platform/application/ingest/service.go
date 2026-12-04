// Package ingest implements the data-plane OTLP ingestion gateway. It
// authenticates agents, enforces per-tenant quotas, rewrites tenant
// resource attributes from the agent identity (never trusting the agent's
// own values, AGENTS.md §18.3) and forwards to the OpenTelemetry Collector.
package ingest

import (
	"context"
	"fmt"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
)

// Tenant attribute keys enforced by the gateway.
const (
	AttrOrganizationID = "observepilot.organization.id"
	AttrProjectID      = "observepilot.project.id"
	AttrAgentID        = "observepilot.agent.id"
	AttrServerID       = "observepilot.server.id"
)

// Signals.
const (
	SignalMetrics = "metrics"
	SignalLogs    = "logs"
	SignalTraces  = "traces"
)

// Service is the ingestion use case.
type Service struct {
	forwarder port.TelemetryForwarder
	limiter   port.RateLimiter
	store     port.Store
	maxBytes  int
}

// NewService creates the gateway.
func NewService(fwd port.TelemetryForwarder, limiter port.RateLimiter, store port.Store, maxBytes int) *Service {
	if maxBytes <= 0 {
		maxBytes = 16 << 20
	}
	return &Service{forwarder: fwd, limiter: limiter, store: store, maxBytes: maxBytes}
}

// MaxBytes returns the maximum accepted (decompressed) payload size.
func (s *Service) MaxBytes() int { return s.maxBytes }

// Ingest validates and forwards an OTLP/protobuf payload.
func (s *Service) Ingest(ctx context.Context, a agent.Agent, signal string, body []byte) error {
	if len(body) > s.maxBytes {
		return fmt.Errorf("%w: payload too large", domain.ErrInvalid)
	}
	if s.limiter != nil {
		rps := 0
		if org, err := s.store.Orgs.Get(ctx, a.OrganizationID); err == nil {
			rps = org.Quota.IngestRPS
		}
		if rps > 0 {
			ok, err := s.limiter.Allow(ctx, "ingest:"+a.OrganizationID, rps)
			if err == nil && !ok {
				return fmt.Errorf("%w: ingest rate limit exceeded", domain.ErrQuota)
			}
		}
	}
	out, err := Rewrite(signal, body, a)
	if err != nil {
		return err
	}
	return s.forwarder.Forward(ctx, signal, a.OrganizationID, out)
}

// Rewrite decodes the OTLP request, overwrites tenant attributes on every
// resource and re-encodes it.
func Rewrite(signal string, body []byte, a agent.Agent) ([]byte, error) {
	tenant := map[string]string{
		AttrOrganizationID: a.OrganizationID,
		AttrProjectID:      a.ProjectID,
		AttrAgentID:        a.ID,
		AttrServerID:       a.ServerID,
	}
	switch signal {
	case SignalMetrics:
		var req colmetrics.ExportMetricsServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			return nil, fmt.Errorf("%w: invalid OTLP metrics payload: %v", domain.ErrInvalid, err)
		}
		for _, rm := range req.ResourceMetrics {
			rm.Resource = enforce(rm.Resource, tenant)
		}
		return proto.Marshal(&req)
	case SignalLogs:
		var req collogs.ExportLogsServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			return nil, fmt.Errorf("%w: invalid OTLP logs payload: %v", domain.ErrInvalid, err)
		}
		for _, rl := range req.ResourceLogs {
			rl.Resource = enforce(rl.Resource, tenant)
		}
		return proto.Marshal(&req)
	case SignalTraces:
		var req coltrace.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			return nil, fmt.Errorf("%w: invalid OTLP traces payload: %v", domain.ErrInvalid, err)
		}
		for _, rs := range req.ResourceSpans {
			rs.Resource = enforce(rs.Resource, tenant)
		}
		return proto.Marshal(&req)
	}
	return nil, fmt.Errorf("%w: unknown signal %q", domain.ErrInvalid, signal)
}

func enforce(r *resourcepb.Resource, tenant map[string]string) *resourcepb.Resource {
	if r == nil {
		r = &resourcepb.Resource{}
	}
	kept := r.Attributes[:0]
	for _, kv := range r.Attributes {
		if _, overridden := tenant[kv.Key]; overridden {
			continue // drop any agent-supplied tenant attribute
		}
		kept = append(kept, kv)
	}
	for k, v := range tenant {
		if v == "" {
			continue
		}
		kept = append(kept, &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}})
	}
	r.Attributes = kept
	return r
}
