// TypeScript mirror of internal/shared/contract (Platform API DTOs).

export interface Page<T> {
  items: T[];
  total: number;
  limit: number;
  offset: number;
}

export interface Membership {
  organization_id: string;
  organization_slug: string;
  role: string;
}

export interface WhoAmI {
  subject: string;
  email?: string;
  name?: string;
  organizations: Membership[];
}

export interface Project {
  id: string;
  organization_id: string;
  slug: string;
  name: string;
}

export interface Server {
  id: string;
  organization_id: string;
  project_id: string;
  name: string;
  hostname: string;
  host_id: string;
  os: string;
  platform: string;
  arch: string;
  status: "online" | "offline" | "pending";
  agent_id?: string;
  agent_version?: string;
  last_heartbeat?: string;
  labels?: Record<string, string>;
  resource_counts?: Record<string, number>;
  created_at: string;
}

export interface Resource {
  id: string;
  type: string;
  native_id: string;
  name: string;
  host_id?: string;
  parent_id?: string;
  state: string;
  attributes?: Record<string, string>;
  first_seen: string;
  last_seen: string;
}

export interface CollectorStatus {
  name: string;
  kind: string;
  state: string;
  last_error?: string;
  last_success?: string;
  interval_seconds?: number;
  runs: number;
  failures: number;
}

export interface Capability {
  name: string;
  status: string;
  detail?: string;
}

export interface AgentStats {
  cpu_percent: number;
  memory_rss_bytes: number;
  goroutines: number;
  queue_items: number;
  queue_bytes: number;
  queue_max_bytes: number;
  dropped: number;
  export_retries: number;
  exported: number;
  last_export?: string;
  last_heartbeat?: string;
  uptime_seconds: number;
  resources_tracked: number;
}

export interface Agent {
  id: string;
  organization_id: string;
  project_id: string;
  server_id: string;
  hostname: string;
  mode: string;
  version: string;
  desired_version?: string;
  status: string;
  last_heartbeat?: string;
  config_version: number;
  applied_config_version: number;
  collectors?: CollectorStatus[];
  capabilities?: Capability[];
  stats?: AgentStats;
  credential_expires_at?: string;
  created_at: string;
}

export interface EnrollmentToken {
  id: string;
  project_id: string;
  token?: string;
  description?: string;
  expires_at: string;
  used_at?: string;
  revoked_at?: string;
  created_at: string;
  install_command?: string;
}

export interface MetricSeries {
  labels: Record<string, string>;
  points: [number, number][];
}

export interface MetricQueryResult {
  query: string;
  series: MetricSeries[];
}

export interface LogEntry {
  timestamp: string;
  line: string;
  labels: Record<string, string>;
}

export interface LogQueryResult {
  query: string;
  entries: LogEntry[];
}

export interface AlertEvent {
  id: string;
  alert_id: string;
  rule_name: string;
  severity: string;
  state: string;
  labels: Record<string, string>;
  value: number;
  created_at: string;
}

export interface Overview {
  total_servers: number;
  online_servers: number;
  offline_servers: number;
  cpu_utilization?: number;
  memory_utilization?: number;
  disk_utilization?: number;
  container_count: number;
  running_containers: number;
  kubernetes_clusters: number;
  active_alerts: number;
  recent_incidents: AlertEvent[] | null;
  resource_counts: Record<string, number>;
}

export interface AlertRule {
  id: string;
  project_id: string;
  source?: "metrics" | "logs";
  name: string;
  description?: string;
  expr: string;
  operator: string;
  threshold: number;
  for: string;
  severity: string;
  labels?: Record<string, string>;
  enabled: boolean;
}

export interface Alert {
  id: string;
  rule_id: string;
  rule_name: string;
  state: string;
  severity: string;
  labels: Record<string, string>;
  value: number;
  starts_at: string;
  ends_at?: string;
  silenced: boolean;
}

export interface Silence {
  id: string;
  project_id: string;
  matchers: Record<string, string>;
  comment: string;
  created_by: string;
  starts_at: string;
  ends_at: string;
}

export interface Diagnosis {
  target: string;
  status: string;
  findings: { check: string; status: string; message: string }[];
}

export interface AuthConfig {
  mode: "oidc" | "dev";
  issuer: string;
  cli_client_id: string;
  web_client_id: string;
}

// ── On-demand agent tasks (POST /servers/:id/tasks, /kubernetes/tasks) ──

export interface AgentActions {
  enabled: boolean;
  allowed: string[];
  available: string[];
  mode: string;
}

export interface Connection {
  protocol: string;
  direction: "inbound" | "outbound" | "listen";
  state: string;
  local_addr: string;
  local_port: number;
  remote_addr: string;
  remote_port: number;
  remote_host?: string;
  remote_scope: "public" | "private" | "loopback" | "link-local" | "none" | "unknown";
  pid?: number;
  process?: string;
}

export interface ConnectionsReport {
  connections: Connection[];
  truncated: boolean;
  total: number;
  collected_at: string;
  note?: string;
}

export interface FirewallRule {
  number: number;
  action: "allow" | "deny" | "reject" | "limit";
  direction: "in" | "out";
  protocol: "tcp" | "udp" | "any";
  port: string;
  to: string;
  from: string;
  from_port?: string;
  interface?: string;
  ipv6: boolean;
  comment?: string;
}

export interface FirewallStatus {
  backend: string;
  installed: boolean;
  active: boolean;
  defaults: Record<string, string>;
  logging?: string;
  ipv6: boolean;
  rules: FirewallRule[];
  writable: boolean;
  note?: string;
}

export interface FirewallRuleParams {
  op: "add" | "delete";
  action: string;
  direction: string;
  protocol: string;
  port: string;
  from: string;
  to: string;
  comment?: string;
  force?: boolean;
}

export interface DockerInspectResult {
  inspect: Record<string, unknown>;
  redacted: number;
}

export interface K8sObjectSummary {
  kind: string;
  api_version?: string;
  namespace?: string;
  name: string;
  created?: string;
  status?: string;
  keys?: number;
  node?: string;
  /** "2/3" — pod containers or workload replicas. */
  ready?: string;
  restarts?: number;
  /** Controller "Kind/name". */
  owner?: string;
  labels?: Record<string, string>;
  /** Kind-specific columns (service ports, node roles, images, …). */
  extra?: Record<string, string>;
}

export type K8sCategory = "workloads" | "network" | "config" | "storage" | "access" | "cluster" | "custom";

export interface K8sResourceType {
  /** Value passed as `kind` to k8s.* tasks. */
  id: string;
  group?: string;
  version: string;
  kind: string;
  resource: string;
  namespaced: boolean;
  verbs: string[];
  short_names?: string[];
  category: K8sCategory | string;
}

export interface K8sLogs {
  namespace: string;
  pod: string;
  container: string;
  /** Init containers are prefixed with "init:". */
  containers: string[];
  previous: boolean;
  text: string;
  truncated: boolean;
}

export interface K8sNodeResult {
  name: string;
  op: string;
  message: string;
  evicted?: string[];
  skipped?: string[];
  failed?: string[];
}

export interface K8sObject {
  kind: string;
  namespace?: string;
  name: string;
  yaml: string;
  redacted?: number;
  dry_run?: boolean;
  message?: string;
}

export interface K8sApplyResult {
  objects: K8sObject[];
  dry_run: boolean;
}

/** An agent connected to the Kubernetes API (host agent or cluster collector). */
export interface ClusterCollector {
  agent_id: string;
  hostname: string;
  status: string;
  version: string;
  mode?: "host" | "cluster" | "node" | string;
  cluster_name?: string;
  cluster_uid?: string;
  /** Kubernetes write actions enabled on this agent. */
  actions?: boolean;
  /** Secret access enabled on this agent (actions.allow: kubernetes-secrets). */
  secrets?: boolean;
}

/** One key of a ConfigMap / Secret (k8s.data.get, k8s.secret.get). */
export interface K8sDataEntry {
  key: string;
  /** Text, or base64 when `binary`. */
  value?: string;
  binary?: boolean;
  size: number;
  /** Secret value not returned (reveal with k8s.secret.get). */
  hidden?: boolean;
  /** Value replaced by the redaction placeholder. */
  redacted?: boolean;
}

export interface K8sData {
  kind: "configmap" | "secret" | string;
  namespace: string;
  name: string;
  type?: string;
  immutable?: boolean;
  resource_version: string;
  entries?: K8sDataEntry[] | null;
  dry_run?: boolean;
  message?: string;
}
