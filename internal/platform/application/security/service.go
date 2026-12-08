// Package security stores the security posture reports sent by agents and
// aggregates them per organization / project (summary, findings,
// vulnerabilities). Reports are metadata kept per server in PostgreSQL;
// trends come from the security.* metrics in VictoriaMetrics.
package security

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	domsec "github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/security"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Limits of a report.
const (
	maxChecks  = 500
	maxImages  = 200
	maxUpdates = 500
	maxPorts   = 500
)

// Service is the security posture use case.
type Service struct {
	store port.Store
	now   port.Clock
}

// NewService creates the service.
func NewService(store port.Store, now port.Clock) *Service {
	return &Service{store: store, now: now}
}

// Ingest stores the report of the agent's server.
func (s *Service) Ingest(ctx context.Context, a agent.Agent, r contract.SecurityReport) error {
	if a.ServerID == "" {
		return fmt.Errorf("%w: agent has no server", domain.ErrInvalid)
	}
	srv, err := s.store.Servers.Get(ctx, a.ServerID)
	if err != nil {
		return err
	}
	if len(r.Checks) > maxChecks || len(r.Vulnerabilities.Images) > maxImages || len(r.Updates) > maxUpdates || len(r.ExposedPorts) > maxPorts {
		return fmt.Errorf("%w: security report too large", domain.ErrInvalid)
	}
	if r.CollectedAt.IsZero() || r.CollectedAt.After(s.now().Add(5*60*1e9)) {
		r.CollectedAt = s.now()
	}
	sc := contract.Score(r) // never trust a score computed by the agent
	r.Summary = &sc
	if r.Hostname == "" {
		r.Hostname = srv.Hostname
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.store.Security.Put(ctx, domsec.Report{ServerID: srv.ID, OrganizationID: srv.OrganizationID, ProjectID: srv.ProjectID, AgentID: a.ID,
		Hostname: firstNonEmpty(srv.Name, r.Hostname), Score: sc.Score, Critical: sc.Critical, High: sc.High, Medium: sc.Medium, Low: sc.Low,
		CollectedAt: r.CollectedAt, ReceivedAt: s.now(), Data: b})
}

func decode(rep domsec.Report) contract.SecurityReport {
	var r contract.SecurityReport
	_ = json.Unmarshal(rep.Data, &r)
	if r.Summary == nil {
		sc := contract.Score(r)
		r.Summary = &sc
	}
	return r
}

func (s *Service) reports(ctx context.Context, scope port.Scope) ([]domsec.Report, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return nil, err
	}
	return s.store.Security.List(ctx, scope.OrganizationID, scope.ProjectID)
}

// Servers lists the posture of every reporting server.
func (s *Service) Servers(ctx context.Context, scope port.Scope) ([]contract.SecurityServer, error) {
	reps, err := s.reports(ctx, scope)
	if err != nil {
		return nil, err
	}
	out := make([]contract.SecurityServer, 0, len(reps))
	for _, rep := range reps {
		out = append(out, row(rep, decode(rep)))
	}
	return out, nil
}

func row(rep domsec.Report, r contract.SecurityReport) contract.SecurityServer {
	x := contract.SecurityServer{ServerID: rep.ServerID, Hostname: rep.Hostname, OS: firstNonEmpty(r.Platform, r.OS), Score: rep.Score, Critical: rep.Critical,
		High: rep.High, Medium: rep.Medium, Low: rep.Low, Updates: r.Packages.Upgradable, SecurityUpdate: r.Packages.Security, RebootRequired: r.RebootRequired,
		FailedLogins: r.SSH.FailedLogins, FirewallActive: r.Firewall.Active, CollectedAt: rep.CollectedAt}
	for _, img := range r.Vulnerabilities.Images {
		x.VulnCritical += img.Critical
		x.VulnHigh += img.High
	}
	return x
}

// Summary aggregates the posture of the scope.
func (s *Service) Summary(ctx context.Context, scope port.Scope) (contract.SecuritySummary, error) {
	reps, err := s.reports(ctx, scope)
	if err != nil {
		return contract.SecuritySummary{}, err
	}
	out := contract.SecuritySummary{Reporting: len(reps)}
	if _, total, err := s.store.Servers.List(ctx, server.Filter{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID, Limit: 1}); err == nil {
		out.Servers = total
	}
	attackers := map[string]*contract.FailedLoginSource{}
	scoreSum := 0
	for _, rep := range reps {
		r := decode(rep)
		scoreSum += rep.Score
		out.Critical += rep.Critical
		out.High += rep.High
		out.Medium += rep.Medium
		out.Low += rep.Low
		out.SecurityUpdates += r.Packages.Security
		out.Updates += r.Packages.Upgradable
		out.FailedLogins += r.SSH.FailedLogins
		if r.RebootRequired {
			out.RebootRequired++
		}
		if r.Firewall.Known && !r.Firewall.Active {
			out.NoFirewall++
		}
		for _, p := range r.ExposedPorts {
			if p.Sensitive {
				out.SensitivePorts++
			}
		}
		for _, img := range r.Vulnerabilities.Images {
			out.VulnCritical += img.Critical
			out.VulnHigh += img.High
			if img.Critical+img.High > 0 {
				out.VulnerableImages++
			}
		}
		for _, src := range r.FailedSources {
			a := attackers[src.IP]
			if a == nil {
				a = &contract.FailedLoginSource{IP: src.IP}
				attackers[src.IP] = a
			}
			a.Count += src.Count
			for _, u := range src.Users {
				if len(a.Users) < 10 && !containsStr(a.Users, u) {
					a.Users = append(a.Users, u)
				}
			}
		}
	}
	if len(reps) > 0 {
		out.AverageScore = float64(scoreSum) / float64(len(reps))
	}
	for _, a := range attackers {
		out.TopAttackers = append(out.TopAttackers, *a)
	}
	sort.Slice(out.TopAttackers, func(i, j int) bool { return out.TopAttackers[i].Count > out.TopAttackers[j].Count })
	if len(out.TopAttackers) > 20 {
		out.TopAttackers = out.TopAttackers[:20]
	}
	return out, nil
}

// Server returns the full report of one server.
func (s *Service) Server(ctx context.Context, scope port.Scope, serverID string) (contract.SecurityReport, error) {
	rep, err := s.store.Security.Get(ctx, serverID)
	if err != nil {
		return contract.SecurityReport{}, err
	}
	if rep.OrganizationID != scope.OrganizationID || (scope.ProjectID != "" && rep.ProjectID != scope.ProjectID) {
		return contract.SecurityReport{}, domain.ErrNotFound
	}
	if _, err := auth.Require(ctx, rep.OrganizationID, organization.PermRead); err != nil {
		return contract.SecurityReport{}, err
	}
	return decode(rep), nil
}

var sevOrder = map[string]int{contract.SeverityCritical: 0, contract.SeverityHigh: 1, contract.SeverityMedium: 2, contract.SeverityLow: 3, "unknown": 4}

// Findings lists failed / warning checks across servers.
func (s *Service) Findings(ctx context.Context, scope port.Scope, severity string) ([]contract.SecurityFinding, error) {
	reps, err := s.reports(ctx, scope)
	if err != nil {
		return nil, err
	}
	var out []contract.SecurityFinding
	for _, rep := range reps {
		for _, c := range decode(rep).Checks {
			if c.Status != contract.CheckFail && c.Status != contract.CheckWarn {
				continue
			}
			if severity != "" && !strings.EqualFold(c.Severity, severity) {
				continue
			}
			out = append(out, contract.SecurityFinding{ServerID: rep.ServerID, Hostname: rep.Hostname, SecurityCheck: c})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if sevOrder[out[i].Severity] != sevOrder[out[j].Severity] {
			return sevOrder[out[i].Severity] < sevOrder[out[j].Severity]
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Vulnerabilities lists image vulnerabilities across servers.
func (s *Service) Vulnerabilities(ctx context.Context, scope port.Scope, severity string) ([]contract.ServerVulnerability, error) {
	reps, err := s.reports(ctx, scope)
	if err != nil {
		return nil, err
	}
	var out []contract.ServerVulnerability
	for _, rep := range reps {
		for _, img := range decode(rep).Vulnerabilities.Images {
			for _, v := range img.Top {
				if severity != "" && !strings.EqualFold(v.Severity, severity) {
					continue
				}
				out = append(out, contract.ServerVulnerability{ServerID: rep.ServerID, Hostname: rep.Hostname, Image: img.Image, Vulnerability: v})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if sevOrder[out[i].Severity] != sevOrder[out[j].Severity] {
			return sevOrder[out[i].Severity] < sevOrder[out[j].Severity]
		}
		return out[i].CVSS > out[j].CVSS
	})
	if len(out) > 5000 {
		out = out[:5000]
	}
	return out, nil
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
