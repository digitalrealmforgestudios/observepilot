package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/messaging"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// fakeAgent answers every task published on the bus, like the control server
// replica holding the agent's stream would.
func fakeAgent(ctx context.Context, t *testing.T, bus port.Bus, svc *TaskService, answer func(contract.AgentTask) contract.AgentTaskResult) {
	ch, err := bus.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for cmd := range ch {
			switch cmd.Type {
			case CommandTask:
				_ = bus.Publish(ctx, port.AgentCommand{AgentID: cmd.AgentID, Type: CommandTaskResult, TaskID: cmd.TaskID, Result: ptr(answer(*cmd.Task))})
			case CommandTaskResult:
				svc.Deliver(cmd.AgentID, cmd.TaskID, *cmd.Result)
			}
		}
	}()
}

func ptr[T any](v T) *T { return &v }

func setup(t *testing.T, role organization.Role, online bool) (context.Context, *TaskService, port.Bus, port.Store) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	store := memory.New()
	now := time.Now()
	hb := now
	if !online {
		hb = now.Add(-time.Hour)
	}
	_ = store.Agents.Create(ctx, agent.Agent{ID: "agt_1", OrganizationID: "org_1", ProjectID: "prj_1", ServerID: "srv_1", Hostname: "web-01", Mode: contract.AgentModeHost, LastHeartbeat: &hb, CreatedAt: now})
	_ = store.Servers.Create(ctx, server.Server{ID: "srv_1", OrganizationID: "org_1", ProjectID: "prj_1", Name: "web-01", AgentID: "agt_1", CreatedAt: now})
	bus := messaging.NewLocal()
	svc := NewTaskService(store, bus, audit.NewService(store.Audit, zap.NewNop(), time.Now), zap.NewNop(), time.Now)
	ctx = auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{"org_1": role}})
	return ctx, svc, bus, store
}

func TestRunOnServerReadTask(t *testing.T) {
	ctx, svc, bus, _ := setup(t, organization.RoleViewer, true)
	fakeAgent(ctx, t, bus, svc, func(task contract.AgentTask) contract.AgentTaskResult {
		return contract.AgentTaskResult{Data: json.RawMessage(`{"kind":"` + task.Kind + `"}`)}
	})
	out, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: contract.TaskNetConnections})
	if err != nil || string(out) != `{"kind":"net.connections"}` {
		t.Fatalf("out=%s err=%v", out, err)
	}
}

func TestWriteTaskNeedsOperateAndIsAudited(t *testing.T) {
	ctx, svc, bus, store := setup(t, organization.RoleViewer, true)
	fakeAgent(ctx, t, bus, svc, func(contract.AgentTask) contract.AgentTaskResult {
		return contract.AgentTaskResult{Data: json.RawMessage(`{}`)}
	})
	if _, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: contract.TaskFirewallRule}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("viewer write: %v", err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{"org_1": organization.RoleAdmin}})
	if _, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: contract.TaskFirewallRule, Params: json.RawMessage(`{"op":"add"}`)}); err != nil {
		t.Fatal(err)
	}
	logs, _ := store.Audit.List(ctx, "org_1", 10)
	if len(logs) != 1 || logs[0].Action != "agent.task.firewall.rule" || logs[0].Metadata["outcome"] != "succeeded" {
		t.Fatalf("audit = %+v", logs)
	}
}

func TestAgentErrorsAreMapped(t *testing.T) {
	ctx, svc, bus, _ := setup(t, organization.RoleAdmin, true)
	fakeAgent(ctx, t, bus, svc, func(contract.AgentTask) contract.AgentTaskResult {
		return contract.AgentTaskResult{Code: contract.TaskCodeForbidden, Error: "remote firewall actions are disabled"}
	})
	_, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: contract.TaskFirewallRule})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("err = %v", err)
	}
}

func TestOfflineAndUnknownTasks(t *testing.T) {
	ctx, svc, _, _ := setup(t, organization.RoleAdmin, false)
	if _, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: contract.TaskNetConnections}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("offline: %v", err)
	}
	if _, err := svc.RunOnServer(ctx, "srv_1", contract.TaskRequest{Kind: "shell.exec"}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestDeliverIgnoresForgedAgent(t *testing.T) {
	_, svc, _, _ := setup(t, organization.RoleAdmin, true)
	ch := make(chan contract.AgentTaskResult, 1)
	svc.pending["task_x"] = pendingTask{agentID: "agt_1", ch: ch}
	svc.Deliver("agt_evil", "task_x", contract.AgentTaskResult{Data: json.RawMessage(`1`)})
	select {
	case <-ch:
		t.Fatal("forged result delivered")
	default:
	}
}

func k8sHeartbeat(t *testing.T, cluster, uid string, actions bool) []byte {
	t.Helper()
	act := "false"
	if actions {
		act = "true"
	}
	b, err := json.Marshal(contract.HeartbeatRequest{Capabilities: []contract.Capability{{
		Name: contract.CapabilityK8sAPI, Status: contract.CapabilitySupported,
		Attributes: map[string]string{"cluster_name": cluster, "cluster_uid": uid, "actions": act},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRunOnClusterUsesHostAgentsWithKubernetesCapability(t *testing.T) {
	ctx, svc, bus, store := setup(t, organization.RoleAdmin, true)
	now := time.Now()
	// agt_1 (host, from setup) has no Kubernetes capability; agt_k8s and agt_rw do.
	_ = store.Agents.Create(ctx, agent.Agent{ID: "agt_k8s", OrganizationID: "org_1", ProjectID: "prj_1", Hostname: "gravitas", Mode: contract.AgentModeHost, LastHeartbeat: &now, StatusJSON: k8sHeartbeat(t, "gravitas", "uid-1", false), CreatedAt: now})
	_ = store.Agents.Create(ctx, agent.Agent{ID: "agt_rw", OrganizationID: "org_1", ProjectID: "prj_1", Hostname: "gravitas-2", Mode: contract.AgentModeHost, LastHeartbeat: &now, StatusJSON: k8sHeartbeat(t, "gravitas", "uid-1", true), CreatedAt: now})
	_ = store.Agents.Create(ctx, agent.Agent{ID: "agt_other", OrganizationID: "org_1", ProjectID: "prj_1", Hostname: "prod-1", Mode: contract.AgentModeHost, LastHeartbeat: &now, StatusJSON: k8sHeartbeat(t, "prod", "uid-2", true), CreatedAt: now})

	got := make(chan string, 4)
	ch, err := bus.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for cmd := range ch {
			switch cmd.Type {
			case CommandTask:
				got <- cmd.AgentID
				_ = bus.Publish(ctx, port.AgentCommand{AgentID: cmd.AgentID, Type: CommandTaskResult, TaskID: cmd.TaskID, Result: &contract.AgentTaskResult{Data: json.RawMessage(`{}`)}})
			case CommandTaskResult:
				svc.Deliver(cmd.AgentID, cmd.TaskID, *cmd.Result)
			}
		}
	}()

	agents, err := svc.K8sAgents(ctx, "org_1", "prj_1")
	if err != nil || len(agents) != 3 {
		t.Fatalf("K8sAgents = %d, %v", len(agents), err)
	}
	if _, err := svc.RunOnCluster(ctx, "org_1", "prj_1", "", "uid-2", contract.TaskRequest{Kind: contract.TaskK8sList}); err != nil {
		t.Fatal(err)
	}
	if id := <-got; id != "agt_other" {
		t.Fatalf("cluster by uid routed to %s", id)
	}
	// Write tasks prefer the agent of the cluster with actions enabled.
	if _, err := svc.RunOnCluster(ctx, "org_1", "prj_1", "", "gravitas", contract.TaskRequest{Kind: contract.TaskK8sScale, Params: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if id := <-got; id != "agt_rw" {
		t.Fatalf("write task routed to %s", id)
	}
	if _, err := svc.RunOnCluster(ctx, "org_1", "prj_1", "", "staging", contract.TaskRequest{Kind: contract.TaskK8sList}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("unknown cluster: %v", err)
	}
}

func TestAuditParamsNeverContainSecretValues(t *testing.T) {
	m := auditParams(contract.TaskK8sApply, json.RawMessage(`{"yaml":"apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\nstringData:\n  p: hunter2\n"}`)).(map[string]any)
	if b, _ := json.Marshal(m); strings.Contains(string(b), "hunter2") {
		t.Fatalf("secret manifest audited: %s", b)
	}
	m = auditParams(contract.TaskK8sData, json.RawMessage(`{"kind":"secret","name":"db","set":{"password":"hunter2"},"set_binary":{"k":"AA=="}}`)).(map[string]any)
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), "password") {
		t.Fatalf("data change audited with values: %s", b)
	}
	m = auditParams(contract.TaskK8sApply, json.RawMessage(`{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: c\n"}`)).(map[string]any)
	if !strings.Contains(m["yaml"].(string), "ConfigMap") {
		t.Fatal("non-secret manifest dropped")
	}
}
