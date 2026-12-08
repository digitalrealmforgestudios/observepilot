package grpc

import (
	"context"
	"errors"
	"strings"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/ingest"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/ingestkey"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/otlpforward"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// OTLPServer is the data-plane OTLP/gRPC receiver (port 4317 by default).
// Applications authenticate with a project ingestion key in the
// "authorization: Bearer opk_…" (or x-observepilot-ingest-key) metadata;
// agents may use it too with their agent ID + credential.
type OTLPServer struct {
	agents *agentapp.Service
	ingest *ingest.Service
}

// NewOTLPServer creates the receiver.
func NewOTLPServer(agents *agentapp.Service, svc *ingest.Service) *OTLPServer {
	return &OTLPServer{agents: agents, ingest: svc}
}

// Register registers the OTLP trace, metrics and logs services.
func (s *OTLPServer) Register(g *grpc.Server) {
	coltrace.RegisterTraceServiceServer(g, &otlpTraces{s: s})
	colmetrics.RegisterMetricsServiceServer(g, &otlpMetrics{s: s})
	collogs.RegisterLogsServiceServer(g, &otlpLogs{s: s})
}

func (s *OTLPServer) tenant(ctx context.Context) (ingest.Tenant, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	first := func(k string) string {
		if v := md.Get(k); len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	tok := first("authorization")
	if len(tok) > 7 && strings.EqualFold(tok[:7], "bearer ") {
		tok = strings.TrimSpace(tok[7:])
	}
	if k := first(strings.ToLower("X-ObservePilot-Ingest-Key")); k != "" {
		tok = k
	}
	agentID := first(strings.ToLower(contract.HeaderAgentID))
	if ingestkey.IsKey(tok) && agentID == "" {
		return s.ingest.Keys().Authenticate(ctx, tok)
	}
	a, err := s.agents.Authenticate(ctx, agentID, tok)
	if err != nil {
		return ingest.Tenant{}, err
	}
	return ingest.TenantFromAgent(a), nil
}

func (s *OTLPServer) export(ctx context.Context, signal string, msg proto.Message) error {
	t, err := s.tenant(ctx)
	if err != nil {
		return status.Error(codes.Unauthenticated, "invalid or missing ingestion key")
	}
	err = s.ingest.IngestMessage(ctx, t, signal, msg)
	var ce *otlpforward.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrQuota):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, domain.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.As(err, &ce) && ce.Status < 500 && ce.Status != 429:
		return status.Error(codes.InvalidArgument, ce.Message)
	default:
		return status.Error(codes.Unavailable, err.Error()) // retryable for OTLP exporters
	}
}

type otlpTraces struct {
	coltrace.UnimplementedTraceServiceServer
	s *OTLPServer
}

func (o *otlpTraces) Export(ctx context.Context, req *coltrace.ExportTraceServiceRequest) (*coltrace.ExportTraceServiceResponse, error) {
	if err := o.s.export(ctx, ingest.SignalTraces, req); err != nil {
		return nil, err
	}
	return &coltrace.ExportTraceServiceResponse{}, nil
}

type otlpMetrics struct {
	colmetrics.UnimplementedMetricsServiceServer
	s *OTLPServer
}

func (o *otlpMetrics) Export(ctx context.Context, req *colmetrics.ExportMetricsServiceRequest) (*colmetrics.ExportMetricsServiceResponse, error) {
	if err := o.s.export(ctx, ingest.SignalMetrics, req); err != nil {
		return nil, err
	}
	return &colmetrics.ExportMetricsServiceResponse{}, nil
}

type otlpLogs struct {
	collogs.UnimplementedLogsServiceServer
	s *OTLPServer
}

func (o *otlpLogs) Export(ctx context.Context, req *collogs.ExportLogsServiceRequest) (*collogs.ExportLogsServiceResponse, error) {
	if err := o.s.export(ctx, ingest.SignalLogs, req); err != nil {
		return nil, err
	}
	return &collogs.ExportLogsServiceResponse{}, nil
}
