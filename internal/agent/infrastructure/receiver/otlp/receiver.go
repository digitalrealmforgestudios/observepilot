// Package otlp is the agent's local OpenTelemetry (OTLP) receiver.
// Instrumented applications on the server send traces, metrics and logs to
// the agent (gRPC :4317 / HTTP :4318, the OTLP defaults) instead of to the
// platform directly. The agent adds host resource attributes, then persists
// the request in its telemetry queue so application telemetry survives
// platform outages exactly like the agent's own telemetry. Tenant attributes
// are never trusted from applications: the platform gateway overwrites them
// from the agent identity.
package otlp

import (
	"compress/gzip"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
)

// Sink persists encoded OTLP requests (the agent pipeline).
type Sink interface {
	EnqueueOTLP(ctx context.Context, sig pipeline.Signal, body []byte) error
}

// Options configure the receiver.
type Options struct {
	GRPCListen string // e.g. 127.0.0.1:4317; empty disables gRPC
	HTTPListen string // e.g. 127.0.0.1:4318; empty disables HTTP
	// AuthToken, when set, must be presented as "Authorization: Bearer <token>"
	// (HTTP) or the "authorization" metadata (gRPC).
	AuthToken string
	// MaxRequestBytes bounds one decompressed request.
	MaxRequestBytes int
	// CORSOrigins allows browser instrumentation (OTel web SDK) to send over HTTP.
	CORSOrigins []string
	// Resource attributes added to every resource when the application did
	// not set them (host.id, host.name, deployment.environment, …).
	Resource func() map[string]string
	// Redact, when set, rewrites log bodies / attribute values (PII redaction).
	Redact func(string) string
}

// Stats is the receiver self-monitoring snapshot.
type Stats struct {
	Spans, DataPoints, LogRecords int64
	Requests, Rejected            int64
	LastReceived                  time.Time
}

// Receiver serves OTLP over gRPC and HTTP.
type Receiver struct {
	log  *zap.Logger
	opts Options
	sink Sink

	grpcSrv *grpc.Server
	httpSrv *http.Server
	wg      sync.WaitGroup

	spans, points, records, requests, rejected atomic.Int64
	last                                       atomic.Int64
}

// New creates a receiver.
func New(log *zap.Logger, opts Options, sink Sink) *Receiver {
	if opts.MaxRequestBytes <= 0 {
		opts.MaxRequestBytes = 16 << 20
	}
	return &Receiver{log: log, opts: opts, sink: sink}
}

// Start opens the listeners. A listener that cannot be opened (e.g. the
// port is already used by another collector) is logged and skipped: the
// receiver must never stop the agent.
func (r *Receiver) Start() {
	if r.opts.GRPCListen != "" {
		lis, err := net.Listen("tcp", r.opts.GRPCListen)
		if err != nil {
			r.log.Warn("OTLP gRPC receiver disabled: cannot listen", zap.String("addr", r.opts.GRPCListen), zap.Error(err))
		} else {
			r.grpcSrv = grpc.NewServer(grpc.MaxRecvMsgSize(r.opts.MaxRequestBytes), grpc.UnaryInterceptor(r.authInterceptor))
			coltrace.RegisterTraceServiceServer(r.grpcSrv, &traceService{r: r})
			colmetrics.RegisterMetricsServiceServer(r.grpcSrv, &metricsService{r: r})
			collogs.RegisterLogsServiceServer(r.grpcSrv, &logsService{r: r})
			r.wg.Add(1)
			go func() {
				defer r.wg.Done()
				r.log.Info("OTLP gRPC receiver listening", zap.String("addr", r.opts.GRPCListen))
				if err := r.grpcSrv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
					r.log.Warn("OTLP gRPC receiver stopped", zap.Error(err))
				}
			}()
		}
	}
	if r.opts.HTTPListen != "" {
		lis, err := net.Listen("tcp", r.opts.HTTPListen)
		if err != nil {
			r.log.Warn("OTLP HTTP receiver disabled: cannot listen", zap.String("addr", r.opts.HTTPListen), zap.Error(err))
			return
		}
		mux := http.NewServeMux()
		mux.HandleFunc("/v1/traces", r.handleHTTP(pipeline.SignalTraces))
		mux.HandleFunc("/v1/metrics", r.handleHTTP(pipeline.SignalMetrics))
		mux.HandleFunc("/v1/logs", r.handleHTTP(pipeline.SignalLogs))
		r.httpSrv = &http.Server{Handler: r.cors(mux), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			r.log.Info("OTLP HTTP receiver listening", zap.String("addr", r.opts.HTTPListen))
			if err := r.httpSrv.Serve(lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
				r.log.Warn("OTLP HTTP receiver stopped", zap.Error(err))
			}
		}()
	}
}

// Stop closes the listeners gracefully.
func (r *Receiver) Stop(ctx context.Context) error {
	if r.httpSrv != nil {
		_ = r.httpSrv.Shutdown(ctx)
	}
	if r.grpcSrv != nil {
		done := make(chan struct{})
		go func() { r.grpcSrv.GracefulStop(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			r.grpcSrv.Stop()
		}
	}
	r.wg.Wait()
	return nil
}

// Stats returns counters for self-monitoring.
func (r *Receiver) Stats() Stats {
	var last time.Time
	if ns := r.last.Load(); ns > 0 {
		last = time.Unix(0, ns)
	}
	return Stats{Spans: r.spans.Load(), DataPoints: r.points.Load(), LogRecords: r.records.Load(),
		Requests: r.requests.Load(), Rejected: r.rejected.Load(), LastReceived: last}
}

// --- authentication -------------------------------------------------------------

func (r *Receiver) tokenOK(header string) bool {
	if r.opts.AuthToken == "" {
		return true
	}
	tok := strings.TrimSpace(header)
	if len(tok) > 7 && strings.EqualFold(tok[:7], "bearer ") {
		tok = strings.TrimSpace(tok[7:])
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(r.opts.AuthToken)) == 1
}

func (r *Receiver) authInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if r.opts.AuthToken != "" {
		md, _ := metadata.FromIncomingContext(ctx)
		var h string
		if v := md.Get("authorization"); len(v) > 0 {
			h = v[0]
		}
		if !r.tokenOK(h) {
			r.rejected.Add(1)
			return nil, status.Error(codes.Unauthenticated, "invalid or missing receiver token")
		}
	}
	return handler(ctx, req)
}

// --- gRPC services --------------------------------------------------------------

type traceService struct {
	coltrace.UnimplementedTraceServiceServer
	r *Receiver
}

func (s *traceService) Export(ctx context.Context, req *coltrace.ExportTraceServiceRequest) (*coltrace.ExportTraceServiceResponse, error) {
	if err := s.r.acceptTraces(ctx, req); err != nil {
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	return &coltrace.ExportTraceServiceResponse{}, nil
}

type metricsService struct {
	colmetrics.UnimplementedMetricsServiceServer
	r *Receiver
}

func (s *metricsService) Export(ctx context.Context, req *colmetrics.ExportMetricsServiceRequest) (*colmetrics.ExportMetricsServiceResponse, error) {
	if err := s.r.acceptMetrics(ctx, req); err != nil {
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	return &colmetrics.ExportMetricsServiceResponse{}, nil
}

type logsService struct {
	collogs.UnimplementedLogsServiceServer
	r *Receiver
}

func (s *logsService) Export(ctx context.Context, req *collogs.ExportLogsServiceRequest) (*collogs.ExportLogsServiceResponse, error) {
	if err := s.r.acceptLogs(ctx, req); err != nil {
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	return &collogs.ExportLogsServiceResponse{}, nil
}

// --- HTTP -----------------------------------------------------------------------

func (r *Receiver) cors(next http.Handler) http.Handler {
	if len(r.opts.CORSOrigins) == 0 {
		return next
	}
	allowed := map[string]bool{}
	for _, o := range r.opts.CORSOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if o := req.Header.Get("Origin"); o != "" && (allowed["*"] || allowed[o]) {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, Authorization")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, req)
	})
}

func (r *Receiver) handleHTTP(sig pipeline.Signal) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !r.tokenOK(req.Header.Get("Authorization")) {
			r.rejected.Add(1)
			http.Error(w, "invalid or missing receiver token", http.StatusUnauthorized)
			return
		}
		body, err := readBody(req, r.opts.MaxRequestBytes)
		if err != nil {
			r.rejected.Add(1)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		isJSON := strings.HasPrefix(strings.ToLower(req.Header.Get("Content-Type")), "application/json")
		var msg proto.Message
		var resp proto.Message
		switch sig {
		case pipeline.SignalTraces:
			msg, resp = &coltrace.ExportTraceServiceRequest{}, &coltrace.ExportTraceServiceResponse{}
		case pipeline.SignalMetrics:
			msg, resp = &colmetrics.ExportMetricsServiceRequest{}, &colmetrics.ExportMetricsServiceResponse{}
		default:
			msg, resp = &collogs.ExportLogsServiceRequest{}, &collogs.ExportLogsServiceResponse{}
		}
		if isJSON {
			err = protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(body, msg)
		} else {
			err = proto.Unmarshal(body, msg)
		}
		if err != nil {
			r.rejected.Add(1)
			http.Error(w, "invalid OTLP payload: "+err.Error(), http.StatusBadRequest)
			return
		}
		switch m := msg.(type) {
		case *coltrace.ExportTraceServiceRequest:
			err = r.acceptTraces(req.Context(), m)
		case *colmetrics.ExportMetricsServiceRequest:
			err = r.acceptMetrics(req.Context(), m)
		case *collogs.ExportLogsServiceRequest:
			err = r.acceptLogs(req.Context(), m)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		var out []byte
		ct := "application/x-protobuf"
		if isJSON {
			out, _ = protojson.Marshal(resp)
			ct = "application/json"
		} else {
			out, _ = proto.Marshal(resp)
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
	}
}

func readBody(req *http.Request, limit int) ([]byte, error) {
	var rd io.Reader = req.Body
	if strings.EqualFold(req.Header.Get("Content-Encoding"), "gzip") {
		zr, err := gzip.NewReader(req.Body)
		if err != nil {
			return nil, fmt.Errorf("invalid gzip body: %w", err)
		}
		defer zr.Close()
		rd = zr
	}
	b, err := io.ReadAll(io.LimitReader(rd, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("request larger than %d bytes", limit)
	}
	return b, nil
}

// --- processing -----------------------------------------------------------------

func (r *Receiver) acceptTraces(ctx context.Context, req *coltrace.ExportTraceServiceRequest) error {
	n := 0
	for _, rs := range req.ResourceSpans {
		rs.Resource = r.enrich(rs.Resource)
		for _, ss := range rs.ScopeSpans {
			n += len(ss.Spans)
			if r.opts.Redact != nil {
				for _, sp := range ss.Spans {
					r.redactAttrs(sp.Attributes)
					for _, ev := range sp.Events {
						r.redactAttrs(ev.Attributes)
					}
				}
			}
		}
	}
	if n == 0 {
		return nil
	}
	if err := r.enqueue(ctx, pipeline.SignalTraces, req); err != nil {
		return err
	}
	r.spans.Add(int64(n))
	return nil
}

func (r *Receiver) acceptMetrics(ctx context.Context, req *colmetrics.ExportMetricsServiceRequest) error {
	n := 0
	for _, rm := range req.ResourceMetrics {
		rm.Resource = r.enrich(rm.Resource)
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				n += dataPoints(m)
			}
		}
	}
	if n == 0 {
		return nil
	}
	if err := r.enqueue(ctx, pipeline.SignalMetrics, req); err != nil {
		return err
	}
	r.points.Add(int64(n))
	return nil
}

func (r *Receiver) acceptLogs(ctx context.Context, req *collogs.ExportLogsServiceRequest) error {
	n := 0
	for _, rl := range req.ResourceLogs {
		rl.Resource = r.enrich(rl.Resource)
		hasSource := false
		for _, kv := range rl.Resource.Attributes {
			if kv.Key == "log.source" {
				hasSource = true
			}
		}
		if !hasSource {
			rl.Resource.Attributes = append(rl.Resource.Attributes, strAttr("log.source", "otlp"))
		}
		for _, sl := range rl.ScopeLogs {
			n += len(sl.LogRecords)
			if r.opts.Redact != nil {
				for _, lr := range sl.LogRecords {
					if sv, ok := lr.Body.GetValue().(*commonpb.AnyValue_StringValue); ok {
						sv.StringValue = r.opts.Redact(sv.StringValue)
					}
					r.redactAttrs(lr.Attributes)
				}
			}
		}
	}
	if n == 0 {
		return nil
	}
	if err := r.enqueue(ctx, pipeline.SignalLogs, req); err != nil {
		return err
	}
	r.records.Add(int64(n))
	return nil
}

func (r *Receiver) enqueue(ctx context.Context, sig pipeline.Signal, msg proto.Message) error {
	r.requests.Add(1)
	body, err := proto.Marshal(msg)
	if err != nil {
		r.rejected.Add(1)
		return err
	}
	if err := r.sink.EnqueueOTLP(ctx, sig, body); err != nil {
		r.rejected.Add(1)
		return fmt.Errorf("agent queue unavailable: %w", err)
	}
	r.last.Store(time.Now().UnixNano())
	return nil
}

// enrich adds the agent's host attributes when the application did not set them.
func (r *Receiver) enrich(res *resourcepb.Resource) *resourcepb.Resource {
	if res == nil {
		res = &resourcepb.Resource{}
	}
	if r.opts.Resource == nil {
		return res
	}
	present := make(map[string]bool, len(res.Attributes))
	for _, kv := range res.Attributes {
		present[kv.Key] = true
	}
	for k, v := range r.opts.Resource() {
		if v == "" || present[k] {
			continue
		}
		res.Attributes = append(res.Attributes, strAttr(k, v))
	}
	return res
}

func (r *Receiver) redactAttrs(kvs []*commonpb.KeyValue) {
	for _, kv := range kvs {
		if sv, ok := kv.GetValue().GetValue().(*commonpb.AnyValue_StringValue); ok {
			sv.StringValue = r.opts.Redact(sv.StringValue)
		}
	}
}

func strAttr(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

// dataPoints counts the data points of a metric.
func dataPoints(m *metricspb.Metric) int {
	switch {
	case m.GetGauge() != nil:
		return len(m.GetGauge().DataPoints)
	case m.GetSum() != nil:
		return len(m.GetSum().DataPoints)
	case m.GetHistogram() != nil:
		return len(m.GetHistogram().DataPoints)
	case m.GetExponentialHistogram() != nil:
		return len(m.GetExponentialHistogram().DataPoints)
	case m.GetSummary() != nil:
		return len(m.GetSummary().DataPoints)
	}
	return 0
}
