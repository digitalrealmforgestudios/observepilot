package contract

import "time"

// --- Traces (Tempo) ----------------------------------------------------------------

// TraceSearchResult is the result of a trace search.
type TraceSearchResult struct {
	Query  string         `json:"query"`
	Traces []TraceSummary `json:"traces"`
}

// TraceSummary is one trace matched by a search.
type TraceSummary struct {
	TraceID     string             `json:"trace_id"`
	RootService string             `json:"root_service"`
	RootName    string             `json:"root_name"`
	Start       time.Time          `json:"start"`
	DurationMs  float64            `json:"duration_ms"`
	SpanCount   int                `json:"span_count"`
	ErrorCount  int                `json:"error_count"`
	Services    []TraceServiceStat `json:"services"`
	// Spans are the spans that matched the query (up to spans-per-spanset).
	Spans   []SpanSummary `json:"spans"`
	Matched int           `json:"matched"`
}

// TraceServiceStat counts the spans of one service in a trace.
type TraceServiceStat struct {
	Name       string `json:"name"`
	SpanCount  int    `json:"span_count"`
	ErrorCount int    `json:"error_count"`
}

// SpanSummary is a matched span in a search result (span list view).
type SpanSummary struct {
	TraceID    string            `json:"trace_id"`
	SpanID     string            `json:"span_id"`
	Name       string            `json:"name"`
	Service    string            `json:"service"`
	Start      time.Time         `json:"start"`
	DurationNs int64             `json:"duration_ns"`
	Status     string            `json:"status,omitempty"` // error, ok, unset
	Kind       string            `json:"kind,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Trace is a complete trace (trace detail view: flamegraph, waterfall).
type Trace struct {
	TraceID     string             `json:"trace_id"`
	RootService string             `json:"root_service"`
	RootName    string             `json:"root_name"`
	Start       time.Time          `json:"start"`
	DurationNs  int64              `json:"duration_ns"`
	SpanCount   int                `json:"span_count"`
	ErrorCount  int                `json:"error_count"`
	Services    []TraceServiceStat `json:"services"`
	Spans       []Span             `json:"spans"`
	// Truncated is set when the trace had more spans than returned.
	Truncated bool `json:"truncated,omitempty"`
}

// Span is one span of a trace. Times are offsets from the trace start in
// nanoseconds (absolute unix nanoseconds do not fit a JavaScript number).
type Span struct {
	SpanID        string         `json:"span_id"`
	ParentSpanID  string         `json:"parent_span_id,omitempty"`
	Name          string         `json:"name"`
	Service       string         `json:"service"`
	Kind          string         `json:"kind"`        // server, client, producer, consumer, internal, unspecified
	StatusCode    string         `json:"status_code"` // unset, ok, error
	StatusMessage string         `json:"status_message,omitempty"`
	StartOffsetNs int64          `json:"start_offset_ns"`
	DurationNs    int64          `json:"duration_ns"`
	StartTime     time.Time      `json:"start_time"`
	Attributes    map[string]any `json:"attributes,omitempty"`
	Resource      map[string]any `json:"resource,omitempty"`
	Events        []SpanEvent    `json:"events,omitempty"`
	Links         []SpanLink     `json:"links,omitempty"`
	ScopeName     string         `json:"scope_name,omitempty"`
	ScopeVersion  string         `json:"scope_version,omitempty"`
	TraceState    string         `json:"trace_state,omitempty"`
}

// SpanEvent is a span event (exceptions are events named "exception").
type SpanEvent struct {
	Name          string         `json:"name"`
	TimeOffsetNs  int64          `json:"time_offset_ns"`
	Attributes    map[string]any `json:"attributes,omitempty"`
	DroppedAttrsN uint32         `json:"dropped_attributes_count,omitempty"`
}

// SpanLink links a span to a span of another (or the same) trace.
type SpanLink struct {
	TraceID    string         `json:"trace_id"`
	SpanID     string         `json:"span_id"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// TraceFilter is one attribute filter of the structured trace search.
type TraceFilter struct {
	// Key is a scoped TraceQL attribute: span.http.route, resource.k8s.namespace.name, …
	Key   string `json:"key"`
	Op    string `json:"op"` // =, !=, =~, !~, >, >=, <, <=
	Value string `json:"value"`
}

// TraceSearchRequest is the structured trace search (the platform builds
// the TraceQL itself so a client cannot escape its tenant scope).
type TraceSearchRequest struct {
	Service     string        `json:"service,omitempty"`
	Operation   string        `json:"operation,omitempty"`
	Status      string        `json:"status,omitempty"` // error, ok, unset
	Kind        string        `json:"kind,omitempty"`   // server, client, …
	MinDuration string        `json:"min_duration,omitempty"`
	MaxDuration string        `json:"max_duration,omitempty"`
	HTTPMethod  string        `json:"http_method,omitempty"`
	HTTPStatus  string        `json:"http_status,omitempty"`
	HTTPRoute   string        `json:"http_route,omitempty"`
	Environment string        `json:"environment,omitempty"`
	Filters     []TraceFilter `json:"filters,omitempty"`
	// RootOnly matches only root spans (trace entry points).
	RootOnly bool `json:"root_only,omitempty"`
	// Query is raw TraceQL; when set the structured fields are ignored.
	Query string    `json:"query,omitempty"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Limit int       `json:"limit,omitempty"`
	// SpansPerTrace is the number of matching spans returned per trace.
	SpansPerTrace int `json:"spans_per_trace,omitempty"`
}

// --- APM (RED metrics from span metrics) --------------------------------------------

// APMService is one row of the services list.
type APMService struct {
	Name        string  `json:"name"`
	Environment string  `json:"environment,omitempty"`
	Rate        float64 `json:"rate"`       // operations per second (server/consumer spans)
	ErrorRate   float64 `json:"error_rate"` // 0..1
	Calls       float64 `json:"calls"`      // total in the range
	Errors      float64 `json:"errors"`
	P50         float64 `json:"p50"` // seconds
	P90         float64 `json:"p90"`
	P99         float64 `json:"p99"`
	Apdex       float64 `json:"apdex"`
	ApdexT      float64 `json:"apdex_t"` // seconds
	// EntrySpans is set when the metrics come from server/consumer spans; for
	// services without entry spans (workers, jobs) all spans are used.
	EntrySpans bool `json:"entry_spans"`
}

// APMOperation is one operation (endpoint, span name) of a service.
type APMOperation struct {
	Name      string  `json:"name"`
	Kind      string  `json:"kind,omitempty"`
	Rate      float64 `json:"rate"`
	ErrorRate float64 `json:"error_rate"`
	Calls     float64 `json:"calls"`
	Errors    float64 `json:"errors"`
	P50       float64 `json:"p50"`
	P90       float64 `json:"p90"`
	P99       float64 `json:"p99"`
}

// APMDependency is an outgoing dependency of a service (database, external
// HTTP/gRPC service or messaging destination).
type APMDependency struct {
	Kind      string  `json:"kind"`   // database, external, messaging
	Name      string  `json:"name"`   // db name / host / destination
	System    string  `json:"system"` // postgresql, redis, http, grpc, kafka…
	Operation string  `json:"operation,omitempty"`
	Rate      float64 `json:"rate"`
	ErrorRate float64 `json:"error_rate"`
	Calls     float64 `json:"calls"`
	P50       float64 `json:"p50"`
	P99       float64 `json:"p99"`
}

// APMException groups exceptions by service and type.
type APMException struct {
	Service   string    `json:"service"`
	Type      string    `json:"type"`
	Operation string    `json:"operation,omitempty"`
	Count     float64   `json:"count"`
	LastSeen  time.Time `json:"last_seen,omitempty"`
}

// ServiceMap is the service dependency graph.
type ServiceMap struct {
	Nodes []ServiceMapNode `json:"nodes"`
	Edges []ServiceMapEdge `json:"edges"`
}

// ServiceMapNode is a service, database or external system.
type ServiceMapNode struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Type      string  `json:"type"` // service, database, external
	Rate      float64 `json:"rate"`
	ErrorRate float64 `json:"error_rate"`
	P99       float64 `json:"p99"`
}

// ServiceMapEdge is a client → server call relationship.
type ServiceMapEdge struct {
	Source    string  `json:"source"`
	Target    string  `json:"target"`
	Rate      float64 `json:"rate"`
	ErrorRate float64 `json:"error_rate"`
	P50       float64 `json:"p50"`
	P99       float64 `json:"p99"`
}

// APMSettings are per-project APM settings.
type APMSettings struct {
	// DefaultApdexT is the Apdex threshold in seconds (default 0.5).
	DefaultApdexT float64 `json:"default_apdex_t"`
	// ApdexT overrides the threshold per service.
	ApdexT map[string]float64 `json:"apdex_t,omitempty"`
}

// IngestKey is a project ingestion key (secret only returned on creation).
type IngestKey struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	Secret     string     `json:"secret,omitempty"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// CreateIngestKeyRequest creates an ingestion key.
type CreateIngestKeyRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	// TTL is optional (e.g. 90d); empty = no expiry.
	TTL string `json:"ttl,omitempty"`
}

// APMEndpoints tells clients where applications should send telemetry.
type APMEndpoints struct {
	Enabled         bool   `json:"enabled"` // trace storage configured
	IngestHTTP      string `json:"ingest_http"`
	IngestGRPC      string `json:"ingest_grpc,omitempty"`
	AgentHTTP       string `json:"agent_http"`
	AgentGRPC       string `json:"agent_grpc"`
	HeaderName      string `json:"header_name"`
	SpanMetricsName string `json:"span_metrics_name"`
}
