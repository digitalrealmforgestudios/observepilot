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
	"google.golang.org/protobuf/encoding/protojson"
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

// Tenant identifies who sent telemetry: an agent, or an application using a
// project ingestion key. Its values always replace the tenant attributes
// carried by the payload.
type Tenant struct {
	OrganizationID string
	ProjectID      string
	AgentID        string // empty for ingestion keys
	ServerID       string // empty for ingestion keys
	KeyID          string // ingestion key ID, empty for agents
}

// TenantFromAgent returns the tenant of an agent identity.
func TenantFromAgent(a agent.Agent) Tenant {
	return Tenant{OrganizationID: a.OrganizationID, ProjectID: a.ProjectID, AgentID: a.ID, ServerID: a.ServerID}
}

// Service is the ingestion use case.
type Service struct {
	forwarder port.TelemetryForwarder
	limiter   port.RateLimiter
	store     port.Store
	maxBytes  int
	keys      *KeyCache
}

// NewService creates the gateway.
func NewService(fwd port.TelemetryForwarder, limiter port.RateLimiter, store port.Store, maxBytes int) *Service {
	if maxBytes <= 0 {
		maxBytes = 16 << 20
	}
	return &Service{forwarder: fwd, limiter: limiter, store: store, maxBytes: maxBytes, keys: NewKeyCache(store)}
}

// Keys returns the ingestion key authenticator.
func (s *Service) Keys() *KeyCache { return s.keys }

// MaxBytes returns the maximum accepted (decompressed) payload size.
func (s *Service) MaxBytes() int { return s.maxBytes }

// Ingest validates and forwards an OTLP/protobuf payload sent by an agent.
func (s *Service) Ingest(ctx context.Context, a agent.Agent, signal string, body []byte) error {
	return s.IngestTenant(ctx, TenantFromAgent(a), signal, body, false)
}

// IngestTenant validates and forwards an OTLP payload (protobuf, or JSON
// when isJSON) for a tenant.
func (s *Service) IngestTenant(ctx context.Context, t Tenant, signal string, body []byte, isJSON bool) error {
	if len(body) > s.maxBytes {
		return fmt.Errorf("%w: payload too large", domain.ErrInvalid)
	}
	msg, err := Decode(signal, body, isJSON)
	if err != nil {
		return err
	}
	return s.IngestMessage(ctx, t, signal, msg)
}

// IngestMessage forwards a decoded OTLP export request (OTLP/gRPC path).
func (s *Service) IngestMessage(ctx context.Context, t Tenant, signal string, msg proto.Message) error {
	if t.OrganizationID == "" {
		return domain.ErrUnauthorized
	}
	if err := s.allow(ctx, t.OrganizationID); err != nil {
		return err
	}
	if err := Enforce(signal, msg, t); err != nil {
		return err
	}
	out, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	return s.forwarder.Forward(ctx, signal, t.OrganizationID, out)
}

func (s *Service) allow(ctx context.Context, orgID string) error {
	if s.limiter == nil {
		return nil
	}
	rps := 0
	if org, err := s.store.Orgs.Get(ctx, orgID); err == nil {
		rps = org.Quota.IngestRPS
	}
	if rps > 0 {
		ok, err := s.limiter.Allow(ctx, "ingest:"+orgID, rps)
		if err == nil && !ok {
			return fmt.Errorf("%w: ingest rate limit exceeded", domain.ErrQuota)
		}
	}
	return nil
}

// Decode parses an OTLP export request of a signal.
func Decode(signal string, body []byte, isJSON bool) (proto.Message, error) {
	var msg proto.Message
	switch signal {
	case SignalMetrics:
		msg = &colmetrics.ExportMetricsServiceRequest{}
	case SignalLogs:
		msg = &collogs.ExportLogsServiceRequest{}
	case SignalTraces:
		msg = &coltrace.ExportTraceServiceRequest{}
	default:
		return nil, fmt.Errorf("%w: unknown signal %q", domain.ErrInvalid, signal)
	}
	var err error
	if isJSON {
		err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(body, msg)
	} else {
		err = proto.Unmarshal(body, msg)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: invalid OTLP %s payload: %v", domain.ErrInvalid, signal, err)
	}
	return msg, nil
}

// Enforce overwrites tenant attributes on every resource of a decoded request.
func Enforce(signal string, msg proto.Message, t Tenant) error {
	tenant := map[string]string{
		AttrOrganizationID: t.OrganizationID,
		AttrProjectID:      t.ProjectID,
		AttrAgentID:        t.AgentID,
		AttrServerID:       t.ServerID,
	}
	switch req := msg.(type) {
	case *colmetrics.ExportMetricsServiceRequest:
		for _, rm := range req.ResourceMetrics {
			rm.Resource = enforce(rm.Resource, tenant)
		}
	case *collogs.ExportLogsServiceRequest:
		for _, rl := range req.ResourceLogs {
			rl.Resource = enforce(rl.Resource, tenant)
		}
	case *coltrace.ExportTraceServiceRequest:
		for _, rs := range req.ResourceSpans {
			rs.Resource = enforce(rs.Resource, tenant)
		}
	default:
		return fmt.Errorf("%w: unknown signal %q", domain.ErrInvalid, signal)
	}
	return nil
}

// Rewrite decodes the OTLP/protobuf request of an agent, overwrites tenant
// attributes on every resource and re-encodes it.
func Rewrite(signal string, body []byte, a agent.Agent) ([]byte, error) {
	msg, err := Decode(signal, body, false)
	if err != nil {
		return nil, err
	}
	if err := Enforce(signal, msg, TenantFromAgent(a)); err != nil {
		return nil, err
	}
	return proto.Marshal(msg)
}

func enforce(r *resourcepb.Resource, tenant map[string]string) *resourcepb.Resource {
	if r == nil {
		r = &resourcepb.Resource{}
	}
	kept := r.Attributes[:0]
	for _, kv := range r.Attributes {
		if _, overridden := tenant[kv.Key]; overridden || kv.Key == AttrServerID || kv.Key == AttrAgentID {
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
