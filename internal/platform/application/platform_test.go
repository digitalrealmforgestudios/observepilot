package application_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"

	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	alertapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/ingest"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/inventory"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/messaging"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	store  port.Store
	clk    *clock
	agents *agentapp.Service
	orgID  string
	projID string
	owner  context.Context
	viewer context.Context
}

func setup(t *testing.T) *env {
	t.Helper()
	store := memory.New()
	clk := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	org, proj, err := auth.EnsureBootstrap(context.Background(), store, "acme", "prod", clk.now())
	if err != nil {
		t.Fatal(err)
	}
	a := audit.NewService(store.Audit, zap.NewNop(), clk.now)
	local := messaging.NewLocal()
	svc := agentapp.NewService(store, local, local, a, zap.NewNop(), clk.now, agentapp.Options{PublicURL: "https://op.example", IngestURL: "https://ingest.op.example"})
	owner := auth.WithPrincipal(context.Background(), auth.Principal{Memberships: map[string]organization.Role{org.ID: organization.RoleOwner}})
	viewer := auth.WithPrincipal(context.Background(), auth.Principal{Memberships: map[string]organization.Role{org.ID: organization.RoleViewer}})
	return &env{store: store, clk: clk, agents: svc, orgID: org.ID, projID: proj.ID, owner: owner, viewer: viewer}
}

func (e *env) enroll(t *testing.T, host string) (contract.EnrollResponse, agent.Agent) {
	t.Helper()
	tok, err := e.agents.CreateEnrollmentToken(e.owner, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := e.agents.Enroll(context.Background(), contract.EnrollRequest{Token: tok.Token, Hostname: host, HostID: "hid-" + host, OS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.agents.Authenticate(context.Background(), resp.AgentID, resp.Credential)
	if err != nil {
		t.Fatal(err)
	}
	return resp, a
}

func TestRBACViewerCannotManageAgents(t *testing.T) {
	e := setup(t)
	_, err := e.agents.CreateEnrollmentToken(e.viewer, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("viewer created a token: %v", err)
	}
	other := auth.WithPrincipal(context.Background(), auth.Principal{Memberships: map[string]organization.Role{"org_other": organization.RoleOwner}})
	if _, err := e.agents.CreateEnrollmentToken(other, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("owner of another org created a token: %v", err)
	}
}

func TestEnrollmentTokenIsSingleUseExpiringAndHashed(t *testing.T) {
	e := setup(t)
	tok, err := e.agents.CreateEnrollmentToken(e.owner, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID, TTLSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := e.store.Tokens.Get(context.Background(), tok.ID)
	if stored.TokenHash == tok.Token || !strings.HasPrefix(tok.Token, contract.EnrollmentTokenPrefix) {
		t.Fatal("token stored in plaintext")
	}
	req := contract.EnrollRequest{Token: tok.Token, Hostname: "a", HostID: "h1"}
	if _, err := e.agents.Enroll(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := e.agents.Enroll(context.Background(), req); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("token reused: %v", err)
	}
	tok2, _ := e.agents.CreateEnrollmentToken(e.owner, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID, TTLSeconds: 60})
	e.clk.add(2 * time.Minute)
	if _, err := e.agents.Enroll(context.Background(), contract.EnrollRequest{Token: tok2.Token, Hostname: "b", HostID: "h2"}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired token accepted: %v", err)
	}
	tok3, _ := e.agents.CreateEnrollmentToken(e.owner, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID})
	if err := e.agents.RevokeEnrollmentToken(e.owner, tok3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.agents.Enroll(context.Background(), contract.EnrollRequest{Token: tok3.Token, Hostname: "c", HostID: "h3"}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked token accepted: %v", err)
	}
}

func TestCredentialRotation(t *testing.T) {
	e := setup(t)
	resp, a := e.enroll(t, "web1")
	rot, err := e.agents.RotateCredential(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.agents.Authenticate(context.Background(), a.ID, rot.Credential); err != nil {
		t.Fatalf("new credential rejected: %v", err)
	}
	// Previous credential stays valid until the next rotation (grace period).
	if _, err := e.agents.Authenticate(context.Background(), a.ID, resp.Credential); err != nil {
		t.Fatalf("previous credential rejected during grace: %v", err)
	}
	a2, _ := e.agents.Authenticate(context.Background(), a.ID, rot.Credential)
	rot2, _ := e.agents.RotateCredential(context.Background(), a2)
	if _, err := e.agents.Authenticate(context.Background(), a.ID, resp.Credential); err == nil {
		t.Fatal("credential from two rotations ago still accepted")
	}
	if _, err := e.agents.Authenticate(context.Background(), a.ID, rot2.Credential); err != nil {
		t.Fatal(err)
	}
}

func TestServerQuota(t *testing.T) {
	e := setup(t)
	if err := e.store.Orgs.UpdateQuota(context.Background(), e.orgID, organization.Quota{MaxServers: 1}); err != nil {
		t.Fatal(err)
	}
	e.enroll(t, "one")
	tok, _ := e.agents.CreateEnrollmentToken(e.owner, contract.CreateEnrollmentTokenRequest{ProjectID: e.projID})
	_, err := e.agents.Enroll(context.Background(), contract.EnrollRequest{Token: tok.Token, Hostname: "two", HostID: "h-two"})
	if !errors.Is(err, domain.ErrQuota) {
		t.Fatalf("quota not enforced: %v", err)
	}
}

func TestStaleHeartbeatDetection(t *testing.T) {
	e := setup(t)
	_, a := e.enroll(t, "db1")
	if _, err := e.agents.Heartbeat(context.Background(), a, contract.HeartbeatRequest{AgentVersion: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.agents.Get(e.owner, a.ID)
	if got.Status != agent.StatusOnline || got.Version != "1.0.0" {
		t.Fatalf("agent not online: %+v", got)
	}
	e.clk.add(5 * time.Minute)
	n, err := e.agents.DetectStale(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("stale detection = %d, %v", n, err)
	}
	got, _ = e.agents.Get(e.owner, a.ID)
	if got.Status != agent.StatusOffline {
		t.Fatalf("status = %s", got.Status)
	}
	evs, _ := e.store.Alerts.ListEvents(context.Background(), e.orgID, "", 10)
	if len(evs) != 1 || evs[0].RuleName != "AgentOffline" {
		t.Fatalf("offline incident not recorded: %+v", evs)
	}
	if n, _ := e.agents.DetectStale(context.Background()); n != 0 {
		t.Fatal("duplicate offline alert")
	}
	a, _ = e.agents.Authenticate(context.Background(), a.ID, "") // invalid on purpose
	_ = a
}

func TestInventoryTenantFieldsComeFromIdentity(t *testing.T) {
	e := setup(t)
	_, a := e.enroll(t, "app1")
	inv := inventory.NewService(e.store, e.clk.now)
	_, err := inv.Ingest(context.Background(), a, contract.InventoryReport{Full: true, Resources: []contract.Resource{
		{ID: "res_1", Type: "container", Name: "web", State: "running"},
		{ID: "res_2", Type: "container", Name: "db", State: "running"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := e.store.Resources.Get(context.Background(), "res_1")
	if r.OrganizationID != e.orgID || r.AgentID != a.ID || r.ServerID != a.ServerID {
		t.Fatalf("tenant fields not enforced: %+v", r)
	}
	ack, _ := inv.Ingest(context.Background(), a, contract.InventoryReport{Full: true, Resources: []contract.Resource{{ID: "res_1", Type: "container", Name: "web", State: "running"}}})
	if ack.Removed != 1 {
		t.Fatalf("full report should mark res_2 removed, got %+v", ack)
	}
	page, _ := inv.List(e.owner, inventory.Query{OrganizationID: e.orgID, Types: []string{"container"}})
	if page.Total != 1 {
		t.Fatalf("removed container still listed: %+v", page)
	}
	if _, err := inv.List(e.viewer, inventory.Query{OrganizationID: "org_other"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("cross-tenant inventory read allowed")
	}
}

func TestIngestOverridesSpoofedTenantAttributes(t *testing.T) {
	req := &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*metricspb.ResourceMetrics{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
			{Key: "observepilot.organization.id", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "org_victim"}}},
			{Key: "host.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "web1"}}},
		}},
	}}}
	body, _ := proto.Marshal(req)
	out, err := ingest.Rewrite("metrics", body, agent.Agent{ID: "agt_1", OrganizationID: "org_real", ProjectID: "prj_1", ServerID: "srv_1"})
	if err != nil {
		t.Fatal(err)
	}
	var got colmetrics.ExportMetricsServiceRequest
	_ = proto.Unmarshal(out, &got)
	attrs := map[string]string{}
	for _, kv := range got.ResourceMetrics[0].Resource.Attributes {
		if _, dup := attrs[kv.Key]; dup {
			t.Fatalf("duplicate attribute %s", kv.Key)
		}
		attrs[kv.Key] = kv.Value.GetStringValue()
	}
	if attrs["observepilot.organization.id"] != "org_real" || attrs["observepilot.project.id"] != "prj_1" || attrs["host.name"] != "web1" {
		t.Fatalf("tenant not enforced: %v", attrs)
	}
	if _, err := ingest.Rewrite("metrics", []byte("garbage"), agent.Agent{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("invalid payload accepted")
	}
}

func TestBuildLogQLScopesProject(t *testing.T) {
	scope := port.Scope{OrganizationID: "org1", ProjectID: "prj1"}
	q, err := telemetry.BuildLogQL(telemetry.LogQuery{Server: "web1", Container: "nginx", Search: "error"}, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`observepilot_project_id="prj1"`, `host_name="web1"`, `container_name="nginx"`, "|= `error`"} {
		if !strings.Contains(q, want) {
			t.Fatalf("query %q missing %q", q, want)
		}
	}
	raw, err := telemetry.BuildLogQL(telemetry.LogQuery{Raw: `{service_name="api"} |= "x"`}, scope)
	if err != nil || !strings.HasPrefix(raw, `{observepilot_project_id="prj1", service_name="api"}`) {
		t.Fatalf("raw query not scoped: %q %v", raw, err)
	}
	if _, err := telemetry.BuildLogQL(telemetry.LogQuery{Server: `x"} or {a="b`}, scope); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("label injection not rejected")
	}
}

// fakeMetrics returns a fixed vector for any query.
type fakeMetrics struct {
	mu     sync.Mutex
	value  float64
	scopes []port.Scope
}

func (f *fakeMetrics) QueryRange(context.Context, port.Scope, string, time.Time, time.Time, time.Duration) ([]contract.MetricSeries, error) {
	return nil, nil
}
func (f *fakeMetrics) QueryInstant(_ context.Context, s port.Scope, _ string, at time.Time) ([]contract.MetricSeries, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scopes = append(f.scopes, s)
	return []contract.MetricSeries{{Labels: map[string]string{"host_name": "web1"}, Points: [][2]float64{{float64(at.Unix()), f.value}}}}, nil
}
func (f *fakeMetrics) Ping(context.Context) error { return nil }
func (f *fakeMetrics) LabelValues(context.Context, port.Scope, string, []string, time.Time, time.Time) ([]string, error) {
	return nil, nil
}

type fakeNotifier struct {
	mu   sync.Mutex
	sent []string
}

func (n *fakeNotifier) Notify(_ context.Context, ch alert.Channel, a alert.Alert, transition string) error {
	n.mu.Lock()
	n.sent = append(n.sent, ch.Name+":"+transition)
	n.mu.Unlock()
	return nil
}

func TestAlertEvaluationRoutingAndSilence(t *testing.T) {
	e := setup(t)
	m := &fakeMetrics{value: 0.95}
	n := &fakeNotifier{}
	svc := alertapp.NewService(e.store, m, n, messaging.NewLocal(), audit.NewService(e.store.Audit, zap.NewNop(), e.clk.now), zap.NewNop(), e.clk.now)
	rule, err := svc.CreateRule(e.owner, contract.AlertRule{ProjectID: e.projID, Name: "HighCPU", Expr: "avg(system_cpu_busy)", Operator: ">", Threshold: 0.9, For: "1m", Severity: "critical", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateChannel(e.owner, contract.NotificationChannel{ProjectID: e.projID, Name: "pager", Type: "webhook", URL: "https://hooks.example/x", MinSeverity: "critical"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateChannel(e.owner, contract.NotificationChannel{ProjectID: e.projID, Name: "chat", Type: "webhook", URL: "https://hooks.example/y", Matchers: map[string]string{"team": "db"}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = svc.EvaluateAll(ctx)
	alerts, _ := svc.ListAlerts(e.owner, e.orgID, "", true)
	if len(alerts) != 1 || alerts[0].State != alert.StatePending {
		t.Fatalf("expected pending alert, got %+v", alerts)
	}
	e.clk.add(2 * time.Minute)
	_ = svc.EvaluateAll(ctx)
	alerts, _ = svc.ListAlerts(e.owner, e.orgID, "", true)
	if alerts[0].State != alert.StateFiring {
		t.Fatalf("expected firing, got %s", alerts[0].State)
	}
	if len(n.sent) != 1 || n.sent[0] != "pager:firing" {
		t.Fatalf("routing wrong: %v", n.sent)
	}
	// Silence, then resolve: the resolution notification is suppressed.
	if _, err := svc.SilenceAlert(e.owner, alerts[0].ID, time.Hour, "maintenance"); err != nil {
		t.Fatal(err)
	}
	m.value = 0.1
	_ = svc.EvaluateAll(ctx)
	all, _ := svc.ListAlerts(e.owner, e.orgID, "", false)
	if all[0].State != alert.StateResolved {
		t.Fatalf("expected resolved, got %s", all[0].State)
	}
	if len(n.sent) != 1 {
		t.Fatalf("silenced alert notified: %v", n.sent)
	}
	evs, _ := svc.Events(e.owner, e.orgID, "", 10)
	if len(evs) != 2 {
		t.Fatalf("incident history = %d events", len(evs))
	}
	for _, s := range m.scopes {
		if s.OrganizationID != e.orgID || s.ProjectID != e.projID {
			t.Fatalf("rule evaluated outside its tenant scope: %+v", s)
		}
	}
	_ = rule
}
