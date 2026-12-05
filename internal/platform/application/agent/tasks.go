package agent

import (
	"context"
	"encoding/json"
	"fmt"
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

// RunOnCluster runs a Kubernetes task on a cluster collector of the project.
// agentID selects a specific collector; otherwise the first online one is used.
func (t *TaskService) RunOnCluster(ctx context.Context, orgID, projectID, agentID string, req contract.TaskRequest) (json.RawMessage, error) {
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
	agents, err := t.store.Agents.List(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	now := t.now()
	for _, a := range agents {
		if a.Mode == contract.AgentModeCluster && a.Status(now) == agent.StatusOnline {
			return t.run(ctx, a, req)
		}
	}
	return nil, fmt.Errorf("%w: no online Kubernetes cluster collector (deploy deployments/kubernetes/agent)", domain.ErrUnavailable)
}

// ClusterCollectors lists the cluster collector agents of a project.
func (t *TaskService) ClusterCollectors(ctx context.Context, orgID, projectID string) ([]agent.Agent, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	agents, err := t.store.Agents.List(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	out := agents[:0]
	for _, a := range agents {
		if a.Mode == contract.AgentModeCluster && a.RevokedAt == nil {
			out = append(out, a)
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
		meta := map[string]any{"kind": req.Kind, "server_id": a.ServerID, "hostname": a.Hostname, "params": auditParams(req.Params)}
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

// auditParams keeps audit entries readable: large manifests are truncated.
func auditParams(raw json.RawMessage) any {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	for k, v := range m {
		if s, ok := v.(string); ok && len(s) > 2048 {
			m[k] = s[:2048] + "…(truncated)"
		}
	}
	return m
}
