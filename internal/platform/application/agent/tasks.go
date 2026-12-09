package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Command types used on the bus for on-demand tasks.
const (
	CommandTask       = "task"
	CommandTaskResult = "task_result"
)

// Task timeouts.
const (
	readTaskTimeout  = 20 * time.Second
	writeTaskTimeout = 60 * time.Second
	maxParamsBytes   = 1 << 20 // 1 MiB (Kubernetes manifests)
)

// TaskService runs on-demand tasks on agents through the control stream and
// waits for their result. Requests and results travel over the bus so any API
// replica can serve the HTTP request, whichever replica holds the stream.
type TaskService struct {
	store port.Store
	bus   port.Bus
	audit *audit.Service
	log   *zap.Logger
	now   port.Clock

	mu      sync.Mutex
	pending map[string]pendingTask
}

type pendingTask struct {
	agentID string
	ch      chan contract.AgentTaskResult
}

// NewTaskService creates the service.
func NewTaskService(store port.Store, bus port.Bus, a *audit.Service, log *zap.Logger, now port.Clock) *TaskService {
	return &TaskService{store: store, bus: bus, audit: a, log: log, now: now, pending: map[string]pendingTask{}}
}

// RunOnServer runs a task on the agent of a server.
func (t *TaskService) RunOnServer(ctx context.Context, serverID string, req contract.TaskRequest) (json.RawMessage, error) {
	sv, err := t.store.Servers.Get(ctx, serverID)
	if err != nil {
		return nil, err
	}
	if _, err := auth.Require(ctx, sv.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	if sv.AgentID == "" {
		return nil, fmt.Errorf("%w: no agent is linked to this server", domain.ErrUnavailable)
	}
	a, err := t.store.Agents.Get(ctx, sv.AgentID)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, a, req)
}

// K8sAgent is an agent that serves Kubernetes tasks: a host agent with
// Kubernetes credentials (single-agent mode) or an in-cluster collector.
type K8sAgent struct {
	Agent       agent.Agent
	ClusterName string
	ClusterUID  string
	Actions     bool // Kubernetes write actions enabled in its local agent.yaml
	Secrets     bool // Secret access enabled in its local agent.yaml
}

// k8sAgent reports whether a serves Kubernetes tasks, from the
// kubernetes_api capability of its last heartbeat. Cluster collectors that
// predate the capability are still recognized by their mode.
func k8sAgent(a agent.Agent) (K8sAgent, bool) {
	if a.RevokedAt != nil {
		return K8sAgent{}, false
	}
	info := K8sAgent{Agent: a}
	if len(a.StatusJSON) > 0 {
		var hb contract.HeartbeatRequest
		if json.Unmarshal(a.StatusJSON, &hb) == nil {
			for _, c := range hb.Capabilities {
				if c.Name == contract.CapabilityK8sAPI && c.Status == contract.CapabilitySupported {
					info.ClusterName, info.ClusterUID = c.Attributes["cluster_name"], c.Attributes["cluster_uid"]
					info.Actions = c.Attributes["actions"] == "true"
					info.Secrets = c.Attributes["secrets"] == "true"
					return info, true
				}
			}
		}
	}
	return info, a.Mode == contract.AgentModeCluster
}

// matchesCluster reports whether the agent serves the cluster given by name or UID.
func (k K8sAgent) matchesCluster(cluster string) bool {
	return cluster == "" || cluster == k.ClusterName || (k.ClusterUID != "" && cluster == k.ClusterUID)
}

// RunOnCluster runs a Kubernetes task on an agent connected to the
// Kubernetes API. agentID selects a specific agent; otherwise an online agent
// of the cluster (name or UID, any cluster when empty) is chosen, preferring
// one with write actions enabled for write tasks.
func (t *TaskService) RunOnCluster(ctx context.Context, orgID, projectID, agentID, cluster string, req contract.TaskRequest) (json.RawMessage, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	if agentID != "" {
		a, err := t.store.Agents.Get(ctx, agentID)
		if err != nil {
			return nil, err
		}
		if a.OrganizationID != orgID {
			return nil, domain.ErrNotFound
		}
		return t.run(ctx, a, req)
	}
	agents, err := t.K8sAgents(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	now := t.now()
	var pick *K8sAgent
	for i := range agents {
		k := agents[i]
		if !k.matchesCluster(cluster) || k.Agent.Status(now) != agent.StatusOnline {
			continue
		}
		if pick == nil || (contract.IsWriteTask(req.Kind) && k.Actions && !pick.Actions) {
			pick = &agents[i]
		}
	}
	if pick != nil {
		return t.run(ctx, pick.Agent, req)
	}
	where := ""
	if cluster != "" {
		where = " for cluster " + cluster
	}
	return nil, fmt.Errorf("%w: no online agent connected to the Kubernetes API%s (install the host agent with OBSERVEPILOT_PROFILES=kubernetes, or deploy deployments/kubernetes/agent)", domain.ErrUnavailable, where)
}

// K8sAgents lists the agents of a project that serve Kubernetes tasks.
func (t *TaskService) K8sAgents(ctx context.Context, orgID, projectID string) ([]K8sAgent, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	agents, err := t.store.Agents.List(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	var out []K8sAgent
	for _, a := range agents {
		if k, ok := k8sAgent(a); ok {
			out = append(out, k)
		}
	}
	return out, nil
}

func (t *TaskService) run(ctx context.Context, a agent.Agent, req contract.TaskRequest) (json.RawMessage, error) {
	write := contract.IsWriteTask(req.Kind)
	if !write && !contract.ReadTasks[req.Kind] {
		return nil, fmt.Errorf("%w: unknown task %q", domain.ErrInvalid, req.Kind)
	}
	if len(req.Params) > maxParamsBytes {
		return nil, fmt.Errorf("%w: task parameters too large", domain.ErrInvalid)
	}
	if write {
		if _, err := auth.Require(ctx, a.OrganizationID, organization.PermOperate); err != nil {
			return nil, err
		}
	} else if _, err := auth.Require(ctx, a.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	if a.RevokedAt != nil {
		return nil, fmt.Errorf("%w: agent is revoked", domain.ErrUnavailable)
	}
	if a.Status(t.now()) != agent.StatusOnline {
		return nil, fmt.Errorf("%w: agent %s is offline", domain.ErrUnavailable, a.Hostname)
	}

	timeout := readTaskTimeout
	if write {
		timeout = writeTaskTimeout
	}
	id := application.NewID("task")
	ch := make(chan contract.AgentTaskResult, 1)
	t.mu.Lock()
	t.pending[id] = pendingTask{agentID: a.ID, ch: ch}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.pending, id)
		t.mu.Unlock()
	}()

	task := &contract.AgentTask{Kind: req.Kind, Params: req.Params, TimeoutSeconds: int(timeout / time.Second)}
	if err := t.bus.Publish(ctx, port.AgentCommand{AgentID: a.ID, ProjectID: a.ProjectID, Type: CommandTask, TaskID: id, Task: task}); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrUnavailable, err)
	}

	var res contract.AgentTaskResult
	select {
	case res = <-ch:
	case <-time.After(timeout + 5*time.Second):
		res = contract.AgentTaskResult{Code: contract.TaskCodeUnavailable, Error: "the agent did not answer in time (is its control stream connected?)"}
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if write {
		meta := map[string]any{"kind": req.Kind, "server_id": a.ServerID, "hostname": a.Hostname, "params": auditParams(req.Kind, req.Params)}
		if res.Error != "" {
			meta["error"] = res.Error
			meta["outcome"] = "failed"
		} else {
			meta["outcome"] = "succeeded"
		}
		t.audit.Record(ctx, a.OrganizationID, "agent.task."+req.Kind, a.ID, meta)
	}
	if res.Error != "" {
		return nil, taskError(res)
	}
	if len(res.Data) == 0 {
		return json.RawMessage("null"), nil
	}
	return res.Data, nil
}

// Deliver hands a task result to the waiting request (any replica).
func (t *TaskService) Deliver(agentID, taskID string, res contract.AgentTaskResult) {
	t.mu.Lock()
	p, ok := t.pending[taskID]
	t.mu.Unlock()
	if !ok || p.agentID != agentID {
		return // another replica's task, or a forged answer
	}
	select {
	case p.ch <- res:
	default:
	}
}

func taskError(res contract.AgentTaskResult) error {
	var base error
	switch res.Code {
	case contract.TaskCodeForbidden:
		base = domain.ErrForbidden
	case contract.TaskCodeInvalid:
		base = domain.ErrInvalid
	case contract.TaskCodeUnavailable, contract.TaskCodeUnsupported:
		base = domain.ErrUnavailable
	default:
		base = domain.ErrConflict
	}
	return fmt.Errorf("%w: %s", base, res.Error)
}

// secretManifest matches a manifest that contains a Kubernetes Secret.
var secretManifest = regexp.MustCompile(`(?m)^\s*kind:\s*["']?Secret["']?\s*$|"kind"\s*:\s*"Secret"`)

// auditParams keeps audit entries readable (large manifests truncated) and
// free of secret values: Secret manifests and the values of Secret key
// changes are never recorded, only which keys changed.
func auditParams(kind string, raw json.RawMessage) any {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	if y, ok := m["yaml"].(string); ok && secretManifest.MatchString(y) {
		m["yaml"] = "(omitted: the manifest contains a Secret)"
	}
	if kind == contract.TaskK8sData {
		for _, field := range []string{"set", "set_binary"} {
			if vals, ok := m[field].(map[string]any); ok {
				keys := make([]string, 0, len(vals))
				for k := range vals {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				m[field] = keys // key names only, values are never audited
			}
		}
	}
	for k, v := range m {
		if s, ok := v.(string); ok && len(s) > 2048 {
			m[k] = s[:2048] + "…(truncated)"
		}
	}
	return m
}
