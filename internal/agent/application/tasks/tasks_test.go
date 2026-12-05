package tasks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

type allowList []string

func (a allowList) Allows(g string) bool {
	for _, x := range a {
		if x == g {
			return true
		}
	}
	return false
}

type fakeHandler struct{ kind string }

func (f fakeHandler) Kind() string { return f.kind }
func (f fakeHandler) Run(context.Context, json.RawMessage) (any, error) {
	return map[string]string{"ok": f.kind}, nil
}

func TestRunnerGatesWriteTasks(t *testing.T) {
	r := NewRunner(zap.NewNop(), "host", allowList{}, false, nil)
	r.Register(fakeHandler{contract.TaskFirewallStatus}, fakeHandler{contract.TaskFirewallRule})
	if res := r.Run(context.Background(), contract.AgentTask{Kind: contract.TaskFirewallStatus}); res.Error != "" {
		t.Fatalf("read task refused: %v", res.Error)
	}
	res := r.Run(context.Background(), contract.AgentTask{Kind: contract.TaskFirewallRule})
	if res.Code != contract.TaskCodeForbidden || !strings.Contains(res.Error, "actions.enabled") {
		t.Fatalf("write task not gated: %+v", res)
	}
	r = NewRunner(zap.NewNop(), "host", allowList{contract.ActionGroupFirewall}, true, []string{"firewall"})
	r.Register(fakeHandler{contract.TaskFirewallRule})
	if res := r.Run(context.Background(), contract.AgentTask{Kind: contract.TaskFirewallRule}); res.Error != "" {
		t.Fatalf("allowed write task refused: %v", res.Error)
	}
	if res := r.Run(context.Background(), contract.AgentTask{Kind: contract.TaskK8sApply}); res.Code != contract.TaskCodeUnsupported {
		t.Fatalf("unknown handler: %+v", res)
	}
	var acts contract.AgentActions
	_ = json.Unmarshal(r.Run(context.Background(), contract.AgentTask{Kind: contract.TaskAgentActions}).Data, &acts)
	if !acts.Enabled || len(acts.Allowed) != 1 || acts.Mode != "host" {
		t.Fatalf("actions = %+v", acts)
	}
}

func TestRedaction(t *testing.T) {
	env, n := RedactEnv([]string{"DB_PASSWORD=hunter2", "PATH=/usr/bin", "DATABASE_URL=postgres://app:s3cret@db:5432/app", "API_KEY=abc", "LOG_LEVEL=info"})
	if n != 3 {
		t.Fatalf("redacted %d, env %v", n, env)
	}
	if env[0] != "DB_PASSWORD="+Redacted || env[1] != "PATH=/usr/bin" || strings.Contains(env[2], "s3cret") || !strings.Contains(env[2], "app:"+Redacted+"@db") {
		t.Fatalf("env = %v", env)
	}
	m := map[string]string{"redis.conf": "maxmemory 1gb", "client_secret": "x"}
	if RedactMap(m) != 1 || m["client_secret"] != Redacted || m["redis.conf"] != "maxmemory 1gb" {
		t.Fatalf("map = %v", m)
	}
}
