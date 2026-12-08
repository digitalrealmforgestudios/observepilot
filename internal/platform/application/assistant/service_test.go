package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// fakeModel calls the inventory tool once and answers with its output.
type fakeModel struct {
	system string
	turns  []port.AssistantTurn
}

func (f *fakeModel) Model() string { return "fake" }
func (f *fakeModel) Run(ctx context.Context, system string, turns []port.AssistantTurn, tools []port.AssistantTool, emit func(port.AssistantEvent)) (string, error) {
	f.system, f.turns = system, turns
	for _, t := range tools {
		if t.Name == "inventory" {
			out, err := t.Run(ctx, []byte(`{"type":"servers"}`))
			if err != nil {
				return "", err
			}
			emit(port.AssistantEvent{Type: "text", Text: out})
			return out, nil
		}
	}
	return "", errors.New("inventory tool missing")
}

func TestChatUsesCallerScope(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	now := time.Now().UTC()
	_ = store.Servers.Create(ctx, server.Server{ID: "s1", OrganizationID: "org_a", ProjectID: "p1", Name: "web-a", Hostname: "web-a", CreatedAt: now})
	_ = store.Servers.Create(ctx, server.Server{ID: "s2", OrganizationID: "org_b", ProjectID: "p2", Name: "web-b", Hostname: "web-b", CreatedAt: now})
	model := &fakeModel{}
	svc := NewService(model, Deps{Store: store}, audit.NewService(store.Audit, zap.NewNop(), time.Now), time.Now)

	user := auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{"org_a": organization.RoleViewer}})
	var events []port.AssistantEvent
	out, err := svc.Chat(user, port.Scope{OrganizationID: "org_a"}, ChatRequest{Messages: []port.AssistantTurn{{Role: "user", Text: "which servers?"}}},
		func(e port.AssistantEvent) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "web-a") || strings.Contains(out, "web-b") {
		t.Fatalf("tool must be scoped to the caller's organization: %s", out)
	}
	if len(events) != 1 || !strings.Contains(model.system, "read data") {
		t.Fatalf("events %v / system prompt %q", events, model.system)
	}
	// Another organization is forbidden.
	if _, err := svc.Chat(user, port.Scope{OrganizationID: "org_b"}, ChatRequest{Messages: []port.AssistantTurn{{Role: "user", Text: "x"}}}, func(port.AssistantEvent) {}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

func TestDisabledAndValidation(t *testing.T) {
	svc := NewService(nil, Deps{}, nil, time.Now)
	if _, err := svc.Chat(context.Background(), port.Scope{}, ChatRequest{}, nil); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected disabled, got %v", err)
	}
}

func TestTraceDigest(t *testing.T) {
	tr := contract.Trace{TraceID: "t", RootService: "api", RootName: "GET /", DurationNs: 10e6, Spans: []contract.Span{
		{SpanID: "a", Service: "api", Name: "GET /", DurationNs: 10e6},
		{SpanID: "b", ParentSpanID: "a", Service: "db", Name: "SELECT", DurationNs: 8e6, StatusCode: "error",
			Events: []contract.SpanEvent{{Name: "exception", Attributes: map[string]any{"exception.type": "Timeout", "exception.message": "deadline"}}}},
	}}
	d := TraceDigest(tr)
	slow := d["slowest_by_self_time"]
	errs := d["error_spans"]
	if slow == nil || errs == nil || !strings.Contains(strings.ReplaceAll(toJSON(errs), " ", ""), "Timeout:deadline") {
		t.Fatalf("digest: %s", toJSON(d))
	}
}

func toJSON(v any) string { s, _ := jsonOut(v); return s }
