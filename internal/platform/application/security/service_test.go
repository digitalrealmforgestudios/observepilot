package security

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestIngestAndAggregate(t *testing.T) {
	store := memory.New()
	ctx := context.Background()
	now := time.Now().UTC()
	_ = store.Servers.Create(ctx, server.Server{ID: "srv_1", OrganizationID: "org_1", ProjectID: "prj_1", Name: "web-1", Hostname: "web-1", CreatedAt: now})
	svc := NewService(store, func() time.Time { return now })

	rep := contract.SecurityReport{
		Checks: []contract.SecurityCheck{
			{ID: "ssh.permit_root_login", Severity: contract.SeverityHigh, Status: contract.CheckFail},
			{ID: "firewall.active", Severity: contract.SeverityHigh, Status: contract.CheckPass},
		},
		Packages:      contract.SecurityPackages{Upgradable: 10, Security: 2, Checked: true},
		SSH:           contract.SSHSecurity{FailedLogins: 300},
		FailedSources: []contract.FailedLoginSource{{IP: "203.0.113.9", Count: 300, Users: []string{"root"}}},
		Vulnerabilities: contract.VulnerabilityReport{Enabled: true, Images: []contract.ImageVulnScan{{Image: "nginx", Critical: 1,
			Top: []contract.Vulnerability{{ID: "CVE-1", Severity: contract.SeverityCritical, Package: "openssl"}}}}},
		Summary: &contract.SecurityScore{Score: 100}, // must be ignored
	}
	if err := svc.Ingest(ctx, agent.Agent{ID: "agt_1", ServerID: "srv_1"}, rep); err != nil {
		t.Fatal(err)
	}
	user := auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{"org_1": organization.RoleViewer}})
	sum, err := svc.Summary(user, port.Scope{OrganizationID: "org_1"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Reporting != 1 || sum.Servers != 1 || sum.High != 1 || sum.SecurityUpdates != 2 || sum.VulnCritical != 1 || sum.TopAttackers[0].IP != "203.0.113.9" {
		t.Fatalf("summary: %+v", sum)
	}
	if sum.AverageScore >= 100 {
		t.Fatalf("agent-provided score must be recomputed: %v", sum.AverageScore)
	}
	f, _ := svc.Findings(user, port.Scope{OrganizationID: "org_1"}, "")
	if len(f) != 1 || f[0].Hostname != "web-1" {
		t.Fatalf("findings: %+v", f)
	}
	v, _ := svc.Vulnerabilities(user, port.Scope{OrganizationID: "org_1"}, "critical")
	if len(v) != 1 || v[0].ID != "CVE-1" {
		t.Fatalf("vulns: %+v", v)
	}
	// Other organization cannot read the report.
	other := auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{"org_2": organization.RoleOwner}})
	if _, err := svc.Server(other, port.Scope{OrganizationID: "org_2"}, "srv_1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-tenant read must fail, got %v", err)
	}
}
