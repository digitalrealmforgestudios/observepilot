package contract

import "encoding/json"

// On-demand agent tasks (request / response over the control stream).
//
// Read tasks inspect the host and are always allowed. Write tasks change the
// host or cluster; agents refuse them unless remote actions are explicitly
// enabled in agent.yaml (actions.enabled + actions.allow), and the platform
// only accepts them from admins and records them in the audit log.
const (
	TaskAgentActions   = "agent.actions"   // which remote actions this agent accepts
	TaskDockerInspect  = "docker.inspect"  // container inspect (env values redacted)
	TaskNetConnections = "net.connections" // inbound / outbound sockets with destinations
	TaskFirewallStatus = "firewall.status" // UFW status, default policies and rules
	TaskK8sList        = "k8s.list"        // object names of a kind (cluster collector)
	TaskK8sGet         = "k8s.get"         // one object as YAML (Secrets refused)

	TaskFirewallRule  = "firewall.rule"  // write: add / delete a UFW rule
	TaskFirewallState = "firewall.state" // write: enable / disable / reload UFW
	TaskK8sEvict      = "k8s.evict"      // write: evict a pod (Eviction API)
	TaskK8sApply      = "k8s.apply"      // write: server-side apply YAML (dry-run supported)
	TaskK8sRestart    = "k8s.restart"    // write: rollout restart of a workload
)

// Action groups enabled with agent.yaml actions.allow.
const (
	ActionGroupFirewall   = "firewall"
	ActionGroupKubernetes = "kubernetes"
)

// WriteTasks maps every write task to its action group.
var WriteTasks = map[string]string{
	TaskFirewallRule:  ActionGroupFirewall,
	TaskFirewallState: ActionGroupFirewall,
	TaskK8sEvict:      ActionGroupKubernetes,
	TaskK8sApply:      ActionGroupKubernetes,
	TaskK8sRestart:    ActionGroupKubernetes,
}

// ReadTasks lists the read-only tasks.
var ReadTasks = map[string]bool{
	TaskAgentActions: true, TaskDockerInspect: true, TaskNetConnections: true, TaskFirewallStatus: true, TaskK8sList: true, TaskK8sGet: true,
}

// IsWriteTask reports whether kind changes the target system.
func IsWriteTask(kind string) bool { _, ok := WriteTasks[kind]; return ok }

// AgentTask is sent from the platform to one agent.
type AgentTask struct {
	Kind           string          `json:"kind"`
	Params         json.RawMessage `json:"params,omitempty"`
	TimeoutSeconds int             `json:"timeout_seconds,omitempty"`
}

// AgentTaskResult is the agent's answer.
type AgentTaskResult struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
	// Code classifies errors: unsupported, forbidden, unavailable, invalid, failed.
	Code string `json:"code,omitempty"`
}

// Task error codes.
const (
	TaskCodeUnsupported = "unsupported"
	TaskCodeForbidden   = "forbidden"
	TaskCodeUnavailable = "unavailable"
	TaskCodeInvalid     = "invalid"
	TaskCodeFailed      = "failed"
)

// TaskRequest is the Platform API request body.
type TaskRequest struct {
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params,omitempty"`
}

// ── Task payloads ─────────────────────────────────────────────────────────

// AgentActions describes which remote actions an agent accepts.
type AgentActions struct {
	Enabled   bool     `json:"enabled"`
	Allowed   []string `json:"allowed"`   // action groups (firewall, kubernetes)
	Available []string `json:"available"` // tasks this agent implements
	Mode      string   `json:"mode"`
}

// DockerInspectParams selects a container.
type DockerInspectParams struct {
	ContainerID string `json:"container_id"`
}

// Connection is one socket of the connection table.
type Connection struct {
	Protocol    string `json:"protocol"`  // tcp, tcp6, udp, udp6
	Direction   string `json:"direction"` // inbound, outbound, listen
	State       string `json:"state"`
	LocalAddr   string `json:"local_addr"`
	LocalPort   uint32 `json:"local_port"`
	RemoteAddr  string `json:"remote_addr"`
	RemotePort  uint32 `json:"remote_port"`
	RemoteHost  string `json:"remote_host,omitempty"` // reverse DNS (best effort)
	RemoteScope string `json:"remote_scope"`          // public, private, loopback, link-local
	PID         int32  `json:"pid,omitempty"`
	Process     string `json:"process,omitempty"`
}

// ConnectionsReport is the result of net.connections.
type ConnectionsReport struct {
	Connections []Connection `json:"connections"`
	Truncated   bool         `json:"truncated"`
	Total       int          `json:"total"`
	CollectedAt string       `json:"collected_at"`
	Note        string       `json:"note,omitempty"`
}

// FirewallRule is one UFW rule.
type FirewallRule struct {
	Number    int    `json:"number"`
	Action    string `json:"action"`    // allow, deny, reject, limit
	Direction string `json:"direction"` // in, out
	Protocol  string `json:"protocol"`  // tcp, udp, any
	Port      string `json:"port"`      // "22", "8000:8100", "any"
	To        string `json:"to"`
	From      string `json:"from"`
	FromPort  string `json:"from_port,omitempty"`
	Interface string `json:"interface,omitempty"`
	IPv6      bool   `json:"ipv6"`
	Comment   string `json:"comment,omitempty"`
}

// FirewallStatus is the result of firewall.status.
type FirewallStatus struct {
	Backend   string            `json:"backend"` // ufw
	Installed bool              `json:"installed"`
	Active    bool              `json:"active"`
	Defaults  map[string]string `json:"defaults"` // incoming, outgoing, routed
	Logging   string            `json:"logging,omitempty"`
	IPv6      bool              `json:"ipv6"`
	Rules     []FirewallRule    `json:"rules"`
	Writable  bool              `json:"writable"` // remote changes enabled on this agent
	Note      string            `json:"note,omitempty"`
}

// FirewallRuleParams adds or deletes a rule.
type FirewallRuleParams struct {
	Op        string `json:"op"`        // add, delete
	Action    string `json:"action"`    // allow, deny, reject, limit
	Direction string `json:"direction"` // in (default), out
	Protocol  string `json:"protocol"`  // tcp, udp, any
	Port      string `json:"port"`      // single port or range a:b
	From      string `json:"from"`      // IP / CIDR or "any"
	To        string `json:"to"`        // IP / CIDR or "any"
	Comment   string `json:"comment"`
	// Force skips the SSH lock-out guard (deny / delete affecting port 22).
	Force bool `json:"force"`
}

// FirewallStateParams enables, disables or reloads the firewall.
type FirewallStateParams struct {
	Op    string `json:"op"` // enable, disable, reload
	Force bool   `json:"force"`
}

// K8sRef identifies a Kubernetes object.
type K8sRef struct {
	Kind      string `json:"kind"` // pod, deployment, statefulset, daemonset, job, cronjob, service, configmap, ingress, namespace, node
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
}

// K8sObjectSummary is one entry of k8s.list.
type K8sObjectSummary struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Created   string `json:"created,omitempty"`
	Status    string `json:"status,omitempty"`
	Keys      int    `json:"keys,omitempty"` // ConfigMap data keys
	Node      string `json:"node,omitempty"` // Pod: node it runs on
}

// K8sObject is the result of k8s.get / k8s.apply.
type K8sObject struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	YAML      string `json:"yaml"`
	Redacted  int    `json:"redacted,omitempty"` // values hidden by redaction
	DryRun    bool   `json:"dry_run,omitempty"`
	Message   string `json:"message,omitempty"`
}

// K8sApplyParams applies a manifest (one or more documents).
type K8sApplyParams struct {
	YAML      string `json:"yaml"`
	Namespace string `json:"namespace,omitempty"` // default namespace for namespaced objects
	DryRun    bool   `json:"dry_run"`
	Force     bool   `json:"force"` // take ownership of conflicting fields
}

// K8sApplyResult lists the applied objects.
type K8sApplyResult struct {
	Objects []K8sObject `json:"objects"`
	DryRun  bool        `json:"dry_run"`
}
