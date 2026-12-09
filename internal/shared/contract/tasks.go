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
	TaskK8sList        = "k8s.list"        // objects of a kind with kind-specific columns
	TaskK8sGet         = "k8s.get"         // one object as YAML (Secrets refused)
	TaskK8sResources   = "k8s.resources"   // API resource types the agent can browse (discovery)
	TaskK8sLogs        = "k8s.logs"        // on-demand container logs (tail / previous instance)
	TaskK8sDataGet     = "k8s.data.get"    // ConfigMap / Secret keys (ConfigMap values redacted by key, Secret values hidden)

	TaskFirewallRule  = "firewall.rule"  // write: add / delete a UFW rule
	TaskFirewallState = "firewall.state" // write: enable / disable / reload UFW
	TaskK8sEvict      = "k8s.evict"      // write: evict a pod (Eviction API)
	TaskK8sApply      = "k8s.apply"      // write: server-side apply YAML (dry-run supported)
	TaskK8sRestart    = "k8s.restart"    // write: rollout restart of a workload
	TaskK8sDelete     = "k8s.delete"     // write: delete an object (propagation policy, dry-run)
	TaskK8sScale      = "k8s.scale"      // write: set replicas of a deployment / statefulset / replicaset
	TaskK8sNode       = "k8s.node"       // write: cordon / uncordon / drain a node
	TaskK8sCronJob    = "k8s.cronjob"    // write: trigger / suspend / resume a CronJob
	TaskK8sData       = "k8s.data"       // write: set / delete keys of a ConfigMap or Secret
	// TaskK8sSecretGet reveals decoded Secret values. It changes nothing but
	// is privileged like a write task: operate permission, audited (without
	// the values) and only on agents that allow "kubernetes-secrets" locally.
	TaskK8sSecretGet = "k8s.secret.get"
)

// Action groups enabled with agent.yaml actions.allow.
const (
	ActionGroupFirewall   = "firewall"
	ActionGroupKubernetes = "kubernetes"
	// ActionGroupKubernetesSecrets lets the agent read and change Kubernetes
	// Secrets (opt-in, separate from "kubernetes").
	ActionGroupKubernetesSecrets = "kubernetes-secrets"
)

// WriteTasks maps every write task to its action group.
var WriteTasks = map[string]string{
	TaskFirewallRule:  ActionGroupFirewall,
	TaskFirewallState: ActionGroupFirewall,
	TaskK8sEvict:      ActionGroupKubernetes,
	TaskK8sApply:      ActionGroupKubernetes,
	TaskK8sRestart:    ActionGroupKubernetes,
	TaskK8sDelete:     ActionGroupKubernetes,
	TaskK8sScale:      ActionGroupKubernetes,
	TaskK8sNode:       ActionGroupKubernetes,
	TaskK8sCronJob:    ActionGroupKubernetes,
	TaskK8sData:       ActionGroupKubernetes,
	TaskK8sSecretGet:  ActionGroupKubernetesSecrets,
}

// ReadTasks lists the read-only tasks.
var ReadTasks = map[string]bool{
	TaskAgentActions: true, TaskDockerInspect: true, TaskNetConnections: true, TaskFirewallStatus: true, TaskK8sList: true, TaskK8sGet: true,
	TaskK8sResources: true, TaskK8sLogs: true, TaskK8sDataGet: true,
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
	// Kind is an alias (pod, deployment, configmap, …), a plural resource
	// name (deployments), "resource.group" (ingressroutes.traefik.io) or a
	// Kind (IngressRoute). Any listable API resource except Secrets.
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
	// k8s.list only.
	LabelSelector string `json:"label_selector,omitempty"`
	FieldSelector string `json:"field_selector,omitempty"`
}

// K8sResourceType is one API resource type (result of k8s.resources).
type K8sResourceType struct {
	ID         string   `json:"id"` // value to pass as K8sRef.Kind
	Group      string   `json:"group,omitempty"`
	Version    string   `json:"version"`
	Kind       string   `json:"kind"`
	Resource   string   `json:"resource"` // plural
	Namespaced bool     `json:"namespaced"`
	Verbs      []string `json:"verbs"`
	ShortNames []string `json:"short_names,omitempty"`
	Category   string   `json:"category"` // workloads, network, config, storage, access, cluster, custom
}

// K8sObjectSummary is one entry of k8s.list.
type K8sObjectSummary struct {
	Kind       string            `json:"kind"`
	APIVersion string            `json:"api_version,omitempty"`
	Namespace  string            `json:"namespace,omitempty"`
	Name       string            `json:"name"`
	Created    string            `json:"created,omitempty"`
	Status     string            `json:"status,omitempty"`
	Keys       int               `json:"keys,omitempty"`     // ConfigMap data keys
	Node       string            `json:"node,omitempty"`     // Pod: node it runs on
	Ready      string            `json:"ready,omitempty"`    // "2/3" (pod containers, workload replicas)
	Restarts   int64             `json:"restarts,omitempty"` // Pod: container restarts
	Owner      string            `json:"owner,omitempty"`    // controller "Kind/name"
	Labels     map[string]string `json:"labels,omitempty"`
	// Extra holds kind-specific columns (service ports, node roles, images, …).
	Extra map[string]string `json:"extra,omitempty"`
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
	// Strategy: "apply" (server-side apply, default; creates or merges) or
	// "replace" (full update like kubectl edit / replace: fields removed from
	// the manifest are removed from the object; resourceVersion guards
	// against concurrent changes). Redacted placeholders that were left
	// untouched keep the live value in both strategies.
	Strategy string `json:"strategy,omitempty"`
}

// Apply strategies.
const (
	K8sApplyStrategyApply   = "apply"
	K8sApplyStrategyReplace = "replace"
)

// K8sLogsParams selects container logs (k8s.logs).
type K8sLogsParams struct {
	Namespace    string `json:"namespace"`
	Name         string `json:"name"` // pod
	Container    string `json:"container,omitempty"`
	Previous     bool   `json:"previous,omitempty"` // previous (crashed) container instance
	TailLines    int64  `json:"tail_lines,omitempty"`
	SinceSeconds int64  `json:"since_seconds,omitempty"`
}

// K8sLogs is the result of k8s.logs.
type K8sLogs struct {
	Namespace  string   `json:"namespace"`
	Pod        string   `json:"pod"`
	Container  string   `json:"container"`
	Containers []string `json:"containers"` // init containers prefixed with "init:"
	Previous   bool     `json:"previous"`
	Text       string   `json:"text"`
	Truncated  bool     `json:"truncated"`
}

// K8sDeleteParams deletes one object.
type K8sDeleteParams struct {
	Kind        string `json:"kind"`
	Namespace   string `json:"namespace,omitempty"`
	Name        string `json:"name"`
	Propagation string `json:"propagation,omitempty"` // background (default), foreground, orphan
	GraceSecs   *int64 `json:"grace_seconds,omitempty"`
	DryRun      bool   `json:"dry_run,omitempty"`
}

// K8sScaleParams sets the replica count of a workload.
type K8sScaleParams struct {
	Kind      string `json:"kind"` // deployment, statefulset, replicaset
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
}

// K8sNodeParams cordons, uncordons or drains a node.
type K8sNodeParams struct {
	Name string `json:"name"`
	Op   string `json:"op"` // cordon, uncordon, drain
	// Drain: also evict pods without a controller (they are not recreated).
	Force bool `json:"force,omitempty"`
}

// K8sNodeResult is the result of k8s.node.
type K8sNodeResult struct {
	Name    string   `json:"name"`
	Op      string   `json:"op"`
	Message string   `json:"message"`
	Evicted []string `json:"evicted,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
	Failed  []string `json:"failed,omitempty"`
}

// K8sDataParams changes keys of a ConfigMap or Secret (k8s.data). Keys not
// mentioned keep their current value, so hidden or redacted values never
// have to travel back to the agent.
type K8sDataParams struct {
	Kind      string            `json:"kind"` // configmap, secret
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Set       map[string]string `json:"set,omitempty"`        // text values (Secret: plain text, encoded by the agent)
	SetBinary map[string]string `json:"set_binary,omitempty"` // base64 values (ConfigMap binaryData, raw Secret bytes)
	Delete    []string          `json:"delete,omitempty"`
	// ResourceVersion, when set, refuses the change if the object changed since it was read.
	ResourceVersion string `json:"resource_version,omitempty"`
	DryRun          bool   `json:"dry_run,omitempty"`
}

// K8sDataEntry is one key of a ConfigMap or Secret.
type K8sDataEntry struct {
	Key      string `json:"key"`
	Value    string `json:"value,omitempty"` // text, or base64 when Binary
	Binary   bool   `json:"binary,omitempty"`
	Size     int    `json:"size"`               // bytes
	Hidden   bool   `json:"hidden,omitempty"`   // value not returned (Secret without k8s.secret.get)
	Redacted bool   `json:"redacted,omitempty"` // value replaced by the redaction placeholder
}

// K8sData is the result of k8s.data.get, k8s.secret.get and k8s.data.
type K8sData struct {
	Kind            string         `json:"kind"`
	Namespace       string         `json:"namespace"`
	Name            string         `json:"name"`
	Type            string         `json:"type,omitempty"` // Secret type
	Immutable       bool           `json:"immutable,omitempty"`
	ResourceVersion string         `json:"resource_version"`
	Entries         []K8sDataEntry `json:"entries"`
	DryRun          bool           `json:"dry_run,omitempty"`
	Message         string         `json:"message,omitempty"`
}

// K8sCronJobParams triggers, suspends or resumes a CronJob.
type K8sCronJobParams struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Op        string `json:"op"` // trigger, suspend, resume
}

// K8sApplyResult lists the applied objects.
type K8sApplyResult struct {
	Objects []K8sObject `json:"objects"`
	DryRun  bool        `json:"dry_run"`
}
