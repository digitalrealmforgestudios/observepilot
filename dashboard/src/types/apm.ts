// APM / distributed tracing types (internal/shared/contract/apm.go).

export interface APMService {
  name: string;
  environment?: string;
  rate: number;
  error_rate: number;
  calls: number;
  errors: number;
  p50: number;
  p90: number;
  p99: number;
  apdex: number;
  apdex_t: number;
  entry_spans: boolean;
}

export interface APMOperation {
  name: string;
  kind?: string;
  rate: number;
  error_rate: number;
  calls: number;
  errors: number;
  p50: number;
  p90: number;
  p99: number;
}

export interface APMDependency {
  kind: "database" | "external" | "messaging";
  name: string;
  system: string;
  operation?: string;
  rate: number;
  error_rate: number;
  calls: number;
  p50: number;
  p99: number;
}

export interface APMException {
  service: string;
  type: string;
  operation?: string;
  count: number;
  last_seen?: string;
}

export interface ServiceMapNode {
  id: string;
  name: string;
  type: "service" | "database" | "external";
  rate: number;
  error_rate: number;
  p99: number;
}

export interface ServiceMapEdge {
  source: string;
  target: string;
  rate: number;
  error_rate: number;
  p50: number;
  p99: number;
}

export interface ServiceMap {
  nodes: ServiceMapNode[];
  edges: ServiceMapEdge[];
}

export interface TraceServiceStat {
  name: string;
  span_count: number;
  error_count: number;
}

export interface SpanSummary {
  trace_id: string;
  span_id: string;
  name: string;
  service: string;
  start: string;
  duration_ns: number;
  status?: string;
  kind?: string;
  attributes?: Record<string, string>;
}

export interface TraceSummary {
  trace_id: string;
  root_service: string;
  root_name: string;
  start: string;
  duration_ms: number;
  span_count: number;
  error_count: number;
  services: TraceServiceStat[] | null;
  spans: SpanSummary[] | null;
  matched: number;
}

export interface TraceSearchResult {
  query: string;
  traces: TraceSummary[];
}

export interface SpanEvent {
  name: string;
  time_offset_ns: number;
  attributes?: Record<string, unknown>;
}

export interface SpanLink {
  trace_id: string;
  span_id: string;
  attributes?: Record<string, unknown>;
}

export interface Span {
  span_id: string;
  parent_span_id?: string;
  name: string;
  service: string;
  kind: string;
  status_code: "unset" | "ok" | "error";
  status_message?: string;
  start_offset_ns: number;
  duration_ns: number;
  start_time: string;
  attributes?: Record<string, unknown>;
  resource?: Record<string, unknown>;
  events?: SpanEvent[];
  links?: SpanLink[];
  scope_name?: string;
  scope_version?: string;
}

export interface Trace {
  trace_id: string;
  root_service: string;
  root_name: string;
  start: string;
  duration_ns: number;
  span_count: number;
  error_count: number;
  services: TraceServiceStat[];
  spans: Span[];
  truncated?: boolean;
}

export interface TraceFilter {
  key: string;
  op: string;
  value: string;
}

export interface TraceSearchRequest {
  service?: string;
  operation?: string;
  status?: string;
  kind?: string;
  min_duration?: string;
  max_duration?: string;
  http_method?: string;
  http_status?: string;
  http_route?: string;
  environment?: string;
  filters?: TraceFilter[];
  root_only?: boolean;
  query?: string;
  start?: string;
  end?: string;
  limit?: number;
  spans_per_trace?: number;
}

export interface APMSettings {
  default_apdex_t: number;
  apdex_t?: Record<string, number>;
}

export interface IngestKey {
  id: string;
  project_id: string;
  name: string;
  hint: string;
  secret?: string;
  created_by?: string;
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
  last_used_at?: string;
}

export interface APMEndpoints {
  enabled: boolean;
  ingest_http: string;
  ingest_grpc?: string;
  agent_http: string;
  agent_grpc: string;
  header_name: string;
}
