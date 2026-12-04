//go:build integration

// Run against a real PostgreSQL:
//
//	OBSERVEPILOT_TEST_POSTGRES_DSN=postgres://observepilot:observepilot@localhost:5432/observepilot?sslmode=disable \
//	  go test -tags integration ./internal/platform/infrastructure/persistence/postgres/...
package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/postgres"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestPostgresRepositories(t *testing.T) {
	dsn := os.Getenv("OBSERVEPILOT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("OBSERVEPILOT_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	store, err := postgres.Open(ctx, postgres.Options{DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC().Truncate(time.Microsecond)

	org := organization.Organization{ID: application.NewID("org"), Slug: "it-" + application.NewID("s")[2:12], Name: "IT", CreatedAt: now}
	must(t, store.Orgs.Create(ctx, org))
	if _, err := store.Orgs.GetBySlug(ctx, org.Slug); err != nil {
		t.Fatal(err)
	}
	must(t, store.Orgs.AddMember(ctx, organization.Membership{OrganizationID: org.ID, UserID: "u1", Role: organization.RoleOwner, CreatedAt: now}))
	ms, _ := store.Orgs.MembershipsForUser(ctx, "u1")
	if len(ms) == 0 {
		t.Fatal("membership not stored")
	}
	must(t, store.Orgs.UpdateQuota(ctx, org.ID, organization.Quota{MaxServers: 5}))

	prj := project.Project{ID: application.NewID("prj"), OrganizationID: org.ID, Slug: "p", Name: "P", CreatedAt: now}
	must(t, store.Projects.Create(ctx, prj))

	tok := agent.EnrollmentToken{ID: application.NewID("enr"), OrganizationID: org.ID, ProjectID: prj.ID, TokenHash: application.NewID("h"),
		Labels: map[string]string{"env": "it"}, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	must(t, store.Tokens.Create(ctx, tok))
	must(t, store.Tokens.Consume(ctx, tok.ID, "agt_1", now))
	if err := store.Tokens.Consume(ctx, tok.ID, "agt_2", now); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("token consumed twice: %v", err)
	}

	srv := server.Server{ID: application.NewID("srv"), OrganizationID: org.ID, ProjectID: prj.ID, Name: "web", Hostname: "web", HostID: "hid",
		Labels: map[string]string{"a": "b"}, CreatedAt: now, UpdatedAt: now}
	must(t, store.Servers.Create(ctx, srv))
	if err := store.Servers.Create(ctx, srv); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate server: %v", err)
	}
	list, total, err := store.Servers.List(ctx, server.Filter{OrganizationID: org.ID, Search: "we"})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("server list: %v %d", err, total)
	}

	hb := now
	ag := agent.Agent{ID: application.NewID("agt"), OrganizationID: org.ID, ProjectID: prj.ID, ServerID: srv.ID, CredentialHash: "x",
		CredentialExpiresAt: now.Add(time.Hour), LastHeartbeat: &hb, StatusJSON: []byte(`{"mode":"host"}`), CreatedAt: now, UpdatedAt: now}
	must(t, store.Agents.Create(ctx, ag))
	ag.Version = "1.2.3"
	must(t, store.Agents.Update(ctx, ag))
	got, err := store.Agents.Get(ctx, ag.ID)
	if err != nil || got.Version != "1.2.3" || got.LastHeartbeat == nil {
		t.Fatalf("agent roundtrip: %+v %v", got, err)
	}
	var st map[string]any
	if json.Unmarshal(got.StatusJSON, &st) != nil {
		t.Fatal("status json not stored")
	}

	rs := []resource.Resource{
		{ID: application.NewID("res"), OrganizationID: org.ID, ProjectID: prj.ID, AgentID: ag.ID, ServerID: srv.ID, Type: "container", Name: "nginx",
			State: "running", Attributes: map[string]string{"container.name": "nginx"}, FirstSeen: now, LastSeen: now},
		{ID: application.NewID("res"), OrganizationID: org.ID, ProjectID: prj.ID, AgentID: ag.ID, ServerID: srv.ID, Type: "container", Name: "db",
			State: "running", Attributes: map[string]string{"container.name": "db"}, FirstSeen: now, LastSeen: now},
	}
	must(t, store.Resources.Upsert(ctx, rs))
	byAttr, _, err := store.Resources.List(ctx, resource.Filter{OrganizationID: org.ID, Attr: map[string]string{"container.name": "nginx"}})
	if err != nil || len(byAttr) != 1 {
		t.Fatalf("attribute filter: %v %d", err, len(byAttr))
	}
	n, err := store.Resources.MarkRemovedExcept(ctx, ag.ID, []string{rs[0].ID}, now)
	if err != nil || n != 1 {
		t.Fatalf("mark removed except: %v %d", err, n)
	}
	counts, _ := store.Resources.Counts(ctx, resource.Filter{OrganizationID: org.ID})
	if len(counts) != 1 || counts[0].N != 1 {
		t.Fatalf("counts: %+v", counts)
	}
	if n, _ := store.Resources.PurgeRemovedBefore(ctx, org.ID, now.Add(time.Second)); n != 1 {
		t.Fatalf("purge = %d", n)
	}

	c1, err := store.Configs.Put(ctx, agent.RemoteConfig{ProjectID: prj.ID, Document: []byte(`{"labels":{"a":"b"}}`), UpdatedAt: now})
	must(t, err)
	c2, err := store.Configs.Put(ctx, agent.RemoteConfig{ProjectID: prj.ID, Document: []byte(`{}`), UpdatedAt: now})
	must(t, err)
	if c1.Version != 1 || c2.Version != 2 {
		t.Fatalf("config versions %d %d", c1.Version, c2.Version)
	}

	rule := alert.Rule{ID: application.NewID("rul"), OrgID: org.ID, ProjectID: prj.ID, Name: "r", Expr: "up", Operator: ">", Threshold: 1, For: time.Minute, Severity: "warning", Enabled: true, CreatedAt: now}
	must(t, store.Alerts.CreateRule(ctx, rule))
	al := alert.Alert{ID: application.NewID("alr"), RuleID: rule.ID, RuleName: "r", OrgID: org.ID, ProjectID: prj.ID, Fingerprint: "fp", State: "firing", Severity: "warning",
		Labels: map[string]string{"x": "y"}, ActiveSince: now, StartsAt: now, LastEval: now}
	must(t, store.Alerts.UpsertAlert(ctx, al))
	must(t, store.Alerts.AppendEvent(ctx, alert.Event{ID: application.NewID("evt"), AlertID: al.ID, RuleName: "r", OrgID: org.ID, ProjectID: prj.ID, Severity: "warning", State: "firing", CreatedAt: now}))
	must(t, store.Alerts.CreateSilence(ctx, alert.Silence{ID: application.NewID("sil"), OrgID: org.ID, ProjectID: prj.ID, Matchers: map[string]string{"x": "y"}, StartsAt: now, EndsAt: now.Add(time.Hour)}))
	active, _ := store.Alerts.ListSilences(ctx, org.ID, "", &now)
	if len(active) != 1 {
		t.Fatalf("silences: %d", len(active))
	}
	must(t, store.Audit.Append(ctx, contract.AuditLog{ID: application.NewID("aud"), OrganizationID: org.ID, Action: "it", Metadata: map[string]any{"k": 1}, CreatedAt: now}))
	logs, _ := store.Audit.List(ctx, org.ID, 10)
	if len(logs) != 1 || logs[0].Metadata["k"] != float64(1) {
		t.Fatalf("audit: %+v", logs)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
