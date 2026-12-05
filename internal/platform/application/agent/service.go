// Package agent implements agent enrollment, authentication, heartbeat,
// remote configuration, credential rotation and version management
// (AGENTS.md §11, Phase 4, Phase 9).
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Options configure the agent service.
type Options struct {
	PublicURL          string // external URL of the Platform API (used in install commands)
	IngestURL          string // external URL of the OTLP ingest gateway
	ControlGRPCAddress string // external host:port of the gRPC control stream
	HeartbeatInterval  time.Duration
}

// Service implements agent management.
type Service struct {
	store    port.Store
	presence port.Presence
	bus      port.Bus
	audit    *audit.Service
	log      *zap.Logger
	now      port.Clock
	opts     Options
}

// NewService creates the service.
func NewService(store port.Store, presence port.Presence, bus port.Bus, a *audit.Service, log *zap.Logger, now port.Clock, opts Options) *Service {
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 30 * time.Second
	}
	return &Service{store: store, presence: presence, bus: bus, audit: a, log: log, now: now, opts: opts}
}

// --- Enrollment tokens (human-facing) ------------------------------------------

// CreateEnrollmentToken creates a short-lived, single-use token scoped to a project.
func (s *Service) CreateEnrollmentToken(ctx context.Context, req contract.CreateEnrollmentTokenRequest) (contract.EnrollmentToken, error) {
	p, err := s.store.Projects.Get(ctx, req.ProjectID)
	if err != nil {
		return contract.EnrollmentToken{}, err
	}
	principal, err := auth.Require(ctx, p.OrganizationID, organization.PermManageAgents)
	if err != nil {
		return contract.EnrollmentToken{}, err
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = agent.DefaultEnrollmentTTL
	}
	if ttl > agent.MaxEnrollmentTTL {
		return contract.EnrollmentToken{}, fmt.Errorf("%w: ttl exceeds %s", domain.ErrInvalid, agent.MaxEnrollmentTTL)
	}
	secret, err := agent.GenerateSecret(contract.EnrollmentTokenPrefix)
	if err != nil {
		return contract.EnrollmentToken{}, err
	}
	now := s.now()
	t := agent.EnrollmentToken{ID: application.NewID("enr"), OrganizationID: p.OrganizationID, ProjectID: p.ID, TokenHash: agent.HashSecret(secret),
		Description: req.Description, Labels: req.Labels, ExpiresAt: now.Add(ttl), CreatedBy: principal.User.ID, CreatedAt: now}
	if err := s.store.Tokens.Create(ctx, t); err != nil {
		return contract.EnrollmentToken{}, err
	}
	s.audit.Record(ctx, p.OrganizationID, "enrollment_token.create", t.ID, map[string]any{"project_id": p.ID, "expires_at": t.ExpiresAt})
	dto := tokenDTO(t)
	dto.Token = secret
	dto.InstallCmd = s.InstallCommand(secret)
	return dto, nil
}

// InstallCommand renders the one-line Linux installation command. The
// checksum is always verified; OBSERVEPILOT_SKIP_SIGNATURE=1 only skips the
// cosign signature check, which most servers cannot run (cosign missing).
func (s *Service) InstallCommand(token string) string {
	return InstallCommand(s.opts.PublicURL, token)
}

// InstallCommand renders the one-line Linux installation command for apiURL.
func InstallCommand(apiURL, token string) string {
	base := strings.TrimRight(apiURL, "/")
	return fmt.Sprintf("curl -fsSL %s/install-agent.sh | sudo OBSERVEPILOT_URL=%s OBSERVEPILOT_ENROLLMENT_TOKEN=%s OBSERVEPILOT_SKIP_SIGNATURE=1 sh", base, base, token)
}

// ListEnrollmentTokens lists tokens of a project (hashes are never returned).
func (s *Service) ListEnrollmentTokens(ctx context.Context, projectID string) ([]contract.EnrollmentToken, error) {
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if _, err := auth.Require(ctx, p.OrganizationID, organization.PermManageAgents); err != nil {
		return nil, err
	}
	ts, err := s.store.Tokens.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.EnrollmentToken, 0, len(ts))
	for _, t := range ts {
		out = append(out, tokenDTO(t))
	}
	return out, nil
}

// RevokeEnrollmentToken revokes an unused token.
func (s *Service) RevokeEnrollmentToken(ctx context.Context, id string) error {
	t, err := s.store.Tokens.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, t.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	if err := s.store.Tokens.Revoke(ctx, id, s.now()); err != nil {
		return err
	}
	s.audit.Record(ctx, t.OrganizationID, "enrollment_token.revoke", id, nil)
	return nil
}

// --- Agent-facing ----------------------------------------------------------------

// Enroll exchanges an enrollment token for a dedicated agent identity.
func (s *Service) Enroll(ctx context.Context, req contract.EnrollRequest) (contract.EnrollResponse, error) {
	if strings.TrimSpace(req.HostID) == "" || strings.TrimSpace(req.Hostname) == "" {
		return contract.EnrollResponse{}, fmt.Errorf("%w: host_id and hostname are required", domain.ErrInvalid)
	}
	now := s.now()
	tok, err := s.store.Tokens.GetByHash(ctx, agent.HashSecret(req.Token))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return contract.EnrollResponse{}, fmt.Errorf("%w: invalid enrollment token", domain.ErrUnauthorized)
		}
		return contract.EnrollResponse{}, err
	}
	if !tok.Usable(now) {
		return contract.EnrollResponse{}, fmt.Errorf("%w: enrollment token expired, revoked or already used", domain.ErrUnauthorized)
	}
	mode := req.Mode
	if mode == "" {
		mode = contract.AgentModeHost
	}

	srv, err := s.store.Servers.FindByHost(ctx, tok.ProjectID, req.HostID)
	newServer := errors.Is(err, domain.ErrNotFound)
	if err != nil && !newServer {
		return contract.EnrollResponse{}, err
	}
	if newServer && mode != contract.AgentModeCluster {
		if err := s.checkServerQuota(ctx, tok.OrganizationID); err != nil {
			return contract.EnrollResponse{}, err
		}
	}

	agentID := application.NewID("agt")
	// Single-use: consume atomically before issuing credentials.
	if err := s.store.Tokens.Consume(ctx, tok.ID, agentID, now); err != nil {
		return contract.EnrollResponse{}, fmt.Errorf("%w: enrollment token already used", domain.ErrUnauthorized)
	}

	labels := map[string]string{}
	for k, v := range tok.Labels {
		labels[k] = v
	}
	for k, v := range req.Labels {
		labels[k] = v
	}
	if newServer {
		srv = server.Server{ID: application.NewID("srv"), OrganizationID: tok.OrganizationID, ProjectID: tok.ProjectID, Name: req.Hostname,
			Hostname: req.Hostname, HostID: req.HostID, OS: req.OS, Platform: req.Platform, Arch: req.Arch, Labels: labels, CreatedAt: now, UpdatedAt: now}
		if mode == contract.AgentModeCluster {
			srv.Name = "cluster:" + req.Hostname
		}
		if err := s.store.Servers.Create(ctx, srv); err != nil {
			return contract.EnrollResponse{}, err
		}
	} else if srv.AgentID != "" {
		// Re-enrollment of the same host: revoke the previous identity.
		if old, err := s.store.Agents.Get(ctx, srv.AgentID); err == nil && old.RevokedAt == nil {
			t := now
			old.RevokedAt = &t
			_ = s.store.Agents.Update(ctx, old)
		}
	}

	secret, err := agent.GenerateSecret(contract.AgentCredentialPrefix)
	if err != nil {
		return contract.EnrollResponse{}, err
	}
	a := agent.Agent{ID: agentID, OrganizationID: tok.OrganizationID, ProjectID: tok.ProjectID, ServerID: srv.ID, Hostname: req.Hostname,
		HostID: req.HostID, Mode: mode, Version: req.AgentVersion, CredentialHash: agent.HashSecret(secret),
		CredentialExpiresAt: now.Add(agent.CredentialLifetime), CreatedAt: now, UpdatedAt: now}
	if err := s.store.Agents.Create(ctx, a); err != nil {
		return contract.EnrollResponse{}, err
	}
	srv.AgentID, srv.AgentVersion, srv.UpdatedAt = a.ID, a.Version, now
	srv.OS, srv.Platform, srv.Arch, srv.Hostname = req.OS, req.Platform, req.Arch, req.Hostname
	if err := s.store.Servers.Update(ctx, srv); err != nil {
		return contract.EnrollResponse{}, err
	}
	actx := audit.WithActor(ctx, audit.Actor{ID: a.ID, Type: "agent"})
	s.audit.Record(actx, a.OrganizationID, "agent.enroll", a.ID, map[string]any{"server_id": srv.ID, "hostname": req.Hostname, "token_id": tok.ID})
	s.log.Info("agent enrolled", zap.String("agent_id", a.ID), zap.String("server_id", srv.ID), zap.String("hostname", req.Hostname))

	return contract.EnrollResponse{
		AgentID: a.ID, ServerID: srv.ID, OrganizationID: a.OrganizationID, ProjectID: a.ProjectID,
		Credential: secret, CredentialExpiresAt: a.CredentialExpiresAt, IngestURL: s.opts.IngestURL,
		ControlGRPCAddress: s.opts.ControlGRPCAddress, HeartbeatIntervalS: int(s.opts.HeartbeatInterval.Seconds()),
	}, nil
}

func (s *Service) checkServerQuota(ctx context.Context, orgID string) error {
	org, err := s.store.Orgs.Get(ctx, orgID)
	if err != nil || org.Quota.MaxServers <= 0 {
		return err
	}
	n, err := s.store.Servers.Count(ctx, orgID)
	if err != nil {
		return err
	}
	if n >= org.Quota.MaxServers {
		return fmt.Errorf("%w: organization allows at most %d servers", domain.ErrQuota, org.Quota.MaxServers)
	}
	return nil
}

// Authenticate validates an agent credential. The organization / project of
// the returned identity is the only tenant information the platform trusts.
func (s *Service) Authenticate(ctx context.Context, agentID, credential string) (agent.Agent, error) {
	if agentID == "" || credential == "" {
		return agent.Agent{}, domain.ErrUnauthorized
	}
	a, err := s.store.Agents.Get(ctx, agentID)
	if err != nil {
		return agent.Agent{}, domain.ErrUnauthorized
	}
	if a.RevokedAt != nil || !a.CredentialMatches(credential) {
		return agent.Agent{}, domain.ErrUnauthorized
	}
	if s.now().After(a.CredentialExpiresAt) {
		return agent.Agent{}, fmt.Errorf("%w: agent credential expired", domain.ErrUnauthorized)
	}
	return a, nil
}

// Heartbeat records liveness and returns control-plane instructions.
func (s *Service) Heartbeat(ctx context.Context, a agent.Agent, req contract.HeartbeatRequest) (contract.HeartbeatResponse, error) {
	now := s.now()
	a.LastHeartbeat = &now
	if req.AgentVersion != "" {
		a.Version = req.AgentVersion
	}
	if req.Mode != "" {
		a.Mode = req.Mode
	}
	a.AppliedConfig = req.ConfigVersion
	a.UpdatedAt = now
	if raw, err := json.Marshal(req); err == nil {
		a.StatusJSON = raw
	}
	if err := s.store.Agents.Update(ctx, a); err != nil {
		return contract.HeartbeatResponse{}, err
	}
	if s.presence != nil {
		_ = s.presence.Touch(ctx, a.ID, now)
	}
	if srv, err := s.store.Servers.Get(ctx, a.ServerID); err == nil {
		srv.LastHeartbeat, srv.AgentVersion, srv.UpdatedAt = &now, a.Version, now
		if req.Hostname != "" {
			srv.Hostname = req.Hostname
		}
		_ = s.store.Servers.Update(ctx, srv)
	}
	cfgVersion, _ := s.effectiveVersion(ctx, a)
	return contract.HeartbeatResponse{
		ServerTime: now, ConfigVersion: cfgVersion, DesiredVersion: a.DesiredVersion,
		RotateCredential: a.RotateRequested || a.CredentialExpiresAt.Sub(now) < agent.CredentialLifetime/5,
	}, nil
}

// RotateCredential issues a new credential. The previous one stays valid
// until the next rotation so in-flight requests do not fail.
func (s *Service) RotateCredential(ctx context.Context, a agent.Agent) (contract.RotateCredentialResponse, error) {
	secret, err := agent.GenerateSecret(contract.AgentCredentialPrefix)
	if err != nil {
		return contract.RotateCredentialResponse{}, err
	}
	now := s.now()
	a.PrevCredentialHash = a.CredentialHash
	a.CredentialHash = agent.HashSecret(secret)
	a.CredentialExpiresAt = now.Add(agent.CredentialLifetime)
	a.RotateRequested = false
	a.UpdatedAt = now
	if err := s.store.Agents.Update(ctx, a); err != nil {
		return contract.RotateCredentialResponse{}, err
	}
	actx := audit.WithActor(ctx, audit.Actor{ID: a.ID, Type: "agent"})
	s.audit.Record(actx, a.OrganizationID, "agent.credential.rotate", a.ID, nil)
	return contract.RotateCredentialResponse{Credential: secret, CredentialExpiresAt: a.CredentialExpiresAt}, nil
}

// --- Remote configuration --------------------------------------------------------

func (s *Service) effectiveVersion(ctx context.Context, a agent.Agent) (int64, error) {
	pc, err1 := s.store.Configs.Get(ctx, a.ProjectID, "")
	ac, err2 := s.store.Configs.Get(ctx, a.ProjectID, a.ID)
	var v int64
	if err1 == nil {
		v += pc.Version
	}
	if err2 == nil {
		v += ac.Version
	}
	if err1 != nil && !errors.Is(err1, domain.ErrNotFound) {
		return 0, err1
	}
	return v, nil
}

// Config returns the effective configuration for an agent: the project
// default merged with the agent-specific override.
func (s *Service) Config(ctx context.Context, a agent.Agent) (contract.RemoteConfig, error) {
	out := contract.RemoteConfig{Collectors: map[string]contract.CollectorOverride{}, Labels: map[string]string{}}
	for _, scope := range []string{"", a.ID} {
		c, err := s.store.Configs.Get(ctx, a.ProjectID, scope)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		var doc contract.RemoteConfig
		if err := json.Unmarshal(c.Document, &doc); err != nil {
			return out, err
		}
		mergeConfig(&out, doc)
		out.Version += c.Version
		if c.UpdatedAt.After(out.UpdatedAt) {
			out.UpdatedAt = c.UpdatedAt
		}
	}
	return out, nil
}

func mergeConfig(dst *contract.RemoteConfig, src contract.RemoteConfig) {
	if src.Environment != "" {
		dst.Environment = src.Environment
	}
	if src.Region != "" {
		dst.Region = src.Region
	}
	for k, v := range src.Labels {
		dst.Labels[k] = v
	}
	for k, v := range src.Collectors {
		dst.Collectors[k] = v
	}
	dst.ExcludeMetrics = append(dst.ExcludeMetrics, src.ExcludeMetrics...)
	dst.RedactPatterns = append(dst.RedactPatterns, src.RedactPatterns...)
}

// PutConfig stores a configuration document for a project (agentID empty)
// or a single agent and notifies connected agents.
func (s *Service) PutConfig(ctx context.Context, projectID, agentID string, doc contract.RemoteConfig) (contract.RemoteConfig, error) {
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return doc, err
	}
	principal, err := auth.Require(ctx, p.OrganizationID, organization.PermManageAgents)
	if err != nil {
		return doc, err
	}
	if agentID != "" {
		a, err := s.store.Agents.Get(ctx, agentID)
		if err != nil || a.ProjectID != projectID {
			return doc, fmt.Errorf("%w: agent not in project", domain.ErrNotFound)
		}
	}
	for name, ov := range doc.Collectors {
		if ov.Interval != "" {
			if d, err := time.ParseDuration(ov.Interval); err != nil || d < time.Second {
				return doc, fmt.Errorf("%w: collector %s interval %q invalid", domain.ErrInvalid, name, ov.Interval)
			}
		}
	}
	doc.Version = 0
	raw, err := json.Marshal(doc)
	if err != nil {
		return doc, err
	}
	saved, err := s.store.Configs.Put(ctx, agent.RemoteConfig{ProjectID: projectID, AgentID: agentID, Document: raw, UpdatedBy: principal.User.ID, UpdatedAt: s.now()})
	if err != nil {
		return doc, err
	}
	doc.Version = saved.Version
	doc.UpdatedAt = saved.UpdatedAt
	s.audit.Record(ctx, p.OrganizationID, "agent.config.update", firstNonEmpty(agentID, projectID), map[string]any{"version": saved.Version})
	if s.bus != nil {
		_ = s.bus.Publish(ctx, port.AgentCommand{AgentID: agentID, ProjectID: projectID, Type: "config_changed"})
	}
	return doc, nil
}

// GetConfigDocument returns the stored document for a project / agent scope.
func (s *Service) GetConfigDocument(ctx context.Context, projectID, agentID string) (contract.RemoteConfig, error) {
	p, err := s.store.Projects.Get(ctx, projectID)
	if err != nil {
		return contract.RemoteConfig{}, err
	}
	if _, err := auth.Require(ctx, p.OrganizationID, organization.PermRead); err != nil {
		return contract.RemoteConfig{}, err
	}
	c, err := s.store.Configs.Get(ctx, projectID, agentID)
	if errors.Is(err, domain.ErrNotFound) {
		return contract.RemoteConfig{}, nil
	}
	if err != nil {
		return contract.RemoteConfig{}, err
	}
	var doc contract.RemoteConfig
	_ = json.Unmarshal(c.Document, &doc)
	doc.Version, doc.UpdatedAt = c.Version, c.UpdatedAt
	return doc, nil
}

// EffectiveConfigFor returns the agent's merged config version (used by the control stream).
func (s *Service) EffectiveConfigFor(ctx context.Context, agentID string) (int64, error) {
	a, err := s.store.Agents.Get(ctx, agentID)
	if err != nil {
		return 0, err
	}
	return s.effectiveVersion(ctx, a)
}

// --- Management (human-facing) ----------------------------------------------------

// List lists agents visible to the caller.
func (s *Service) List(ctx context.Context, orgID, projectID string) ([]contract.Agent, error) {
	if _, err := auth.Require(ctx, orgID, organization.PermRead); err != nil {
		return nil, err
	}
	as, err := s.store.Agents.List(ctx, orgID, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Agent, 0, len(as))
	for _, a := range as {
		out = append(out, s.DTO(ctx, a, false))
	}
	return out, nil
}

// Get returns one agent with full status.
func (s *Service) Get(ctx context.Context, id string) (contract.Agent, error) {
	a, err := s.store.Agents.Get(ctx, id)
	if err != nil {
		return contract.Agent{}, err
	}
	if _, err := auth.Require(ctx, a.OrganizationID, organization.PermRead); err != nil {
		return contract.Agent{}, err
	}
	return s.DTO(ctx, a, true), nil
}

// Revoke disables an agent identity (non-destructive for the host).
func (s *Service) Revoke(ctx context.Context, id string) error {
	a, err := s.store.Agents.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, a.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	now := s.now()
	a.RevokedAt = &now
	if err := s.store.Agents.Update(ctx, a); err != nil {
		return err
	}
	s.audit.Record(ctx, a.OrganizationID, "agent.revoke", id, nil)
	return nil
}

// RequestRotation asks an agent to rotate its credential.
func (s *Service) RequestRotation(ctx context.Context, id string) error {
	a, err := s.store.Agents.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, a.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	a.RotateRequested = true
	if err := s.store.Agents.Update(ctx, a); err != nil {
		return err
	}
	if s.bus != nil {
		_ = s.bus.Publish(ctx, port.AgentCommand{AgentID: id, ProjectID: a.ProjectID, Type: "rotate_credential"})
	}
	s.audit.Record(ctx, a.OrganizationID, "agent.credential.rotate_requested", id, nil)
	return nil
}

// SetDesiredVersion requests an upgrade (applied by agents with auto-upgrade enabled).
func (s *Service) SetDesiredVersion(ctx context.Context, id, version string) error {
	a, err := s.store.Agents.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := auth.Require(ctx, a.OrganizationID, organization.PermManageAgents); err != nil {
		return err
	}
	a.DesiredVersion = version
	if err := s.store.Agents.Update(ctx, a); err != nil {
		return err
	}
	if s.bus != nil {
		_ = s.bus.Publish(ctx, port.AgentCommand{AgentID: id, ProjectID: a.ProjectID, Type: "upgrade_available", Version: version})
	}
	s.audit.Record(ctx, a.OrganizationID, "agent.upgrade.requested", id, map[string]any{"version": version})
	return nil
}

// UpgradeInfo returns the release matching the agent's desired version.
func (s *Service) UpgradeInfo(ctx context.Context, a agent.Agent, os, arch string) (*contract.UpgradeInfo, error) {
	if a.DesiredVersion == "" || a.DesiredVersion == a.Version {
		return nil, nil
	}
	r, err := s.store.Releases.Find(ctx, a.DesiredVersion, os, arch)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &contract.UpgradeInfo{Version: r.Version, URL: r.URL, SHA256: r.SHA256, OS: r.OS, Arch: r.Arch}, nil
}

// DetectStale records offline transitions in the incident history so the
// platform surfaces agents that stopped reporting (Phase 4 acceptance).
func (s *Service) DetectStale(ctx context.Context) (int, error) {
	now := s.now()
	stale, err := s.store.Agents.ListStale(ctx, now.Add(-agent.StaleAfter))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range stale {
		if a.RevokedAt != nil {
			continue
		}
		if s.presence != nil {
			if seen, ok, _ := s.presence.LastSeen(ctx, a.ID); ok && now.Sub(seen) <= agent.StaleAfter {
				continue // another API replica got the heartbeat; DB update pending
			}
		}
		labels := map[string]string{"agent_id": a.ID, "server_id": a.ServerID, "hostname": a.Hostname, "alertname": "AgentOffline"}
		fp := alert.Fingerprint("agent-offline", labels)
		existing, _ := s.store.Alerts.ListAlertsForRule(ctx, "agent-offline")
		already := false
		for _, e := range existing {
			if e.Fingerprint == fp && e.State == alert.StateFiring {
				already = true
			}
		}
		if already {
			continue
		}
		al := alert.Alert{ID: application.NewID("alr"), RuleID: "agent-offline", RuleName: "AgentOffline", ProjectID: a.ProjectID, OrgID: a.OrganizationID,
			Fingerprint: fp, State: alert.StateFiring, Severity: "warning", Labels: labels, Value: now.Sub(*a.LastHeartbeat).Seconds(),
			ActiveSince: *a.LastHeartbeat, StartsAt: now, LastEval: now}
		if err := s.store.Alerts.UpsertAlert(ctx, al); err != nil {
			return n, err
		}
		_ = s.store.Alerts.AppendEvent(ctx, alert.Event{ID: application.NewID("evt"), AlertID: al.ID, RuleName: al.RuleName, ProjectID: al.ProjectID,
			OrgID: al.OrgID, Severity: al.Severity, State: alert.StateFiring, Labels: labels, Value: al.Value, CreatedAt: now})
		s.log.Warn("agent stopped reporting", zap.String("agent_id", a.ID), zap.String("hostname", a.Hostname), zap.Time("last_heartbeat", *a.LastHeartbeat))
		n++
	}
	// Resolve offline alerts of agents that came back.
	active, _ := s.store.Alerts.ListAlertsForRule(ctx, "agent-offline")
	for _, al := range active {
		if al.State != alert.StateFiring {
			continue
		}
		a, err := s.store.Agents.Get(ctx, al.Labels["agent_id"])
		if err != nil || a.Status(now) != agent.StatusOnline {
			continue
		}
		t := now
		al.State, al.EndsAt, al.LastEval = alert.StateResolved, &t, now
		_ = s.store.Alerts.UpsertAlert(ctx, al)
		_ = s.store.Alerts.AppendEvent(ctx, alert.Event{ID: application.NewID("evt"), AlertID: al.ID, RuleName: al.RuleName, ProjectID: al.ProjectID,
			OrgID: al.OrgID, Severity: al.Severity, State: alert.StateResolved, Labels: al.Labels, CreatedAt: now})
	}
	return n, nil
}

// DTO maps an agent. full includes collectors / capabilities / stats.
func (s *Service) DTO(ctx context.Context, a agent.Agent, full bool) contract.Agent {
	now := s.now()
	dto := contract.Agent{ID: a.ID, OrganizationID: a.OrganizationID, ProjectID: a.ProjectID, ServerID: a.ServerID, Hostname: a.Hostname,
		Mode: a.Mode, Version: a.Version, DesiredVersion: a.DesiredVersion, Status: a.Status(now), LastHeartbeat: a.LastHeartbeat,
		AppliedConfig: a.AppliedConfig, CreatedAt: a.CreatedAt}
	exp := a.CredentialExpiresAt
	dto.CredentialExpiresAt = &exp
	if v, err := s.effectiveVersion(ctx, a); err == nil {
		dto.ConfigVersion = v
	}
	if len(a.StatusJSON) > 0 {
		var hb contract.HeartbeatRequest
		if json.Unmarshal(a.StatusJSON, &hb) == nil {
			st := hb.Stats
			dto.Stats = &st
			if full {
				dto.Collectors, dto.Capabilities = hb.Collectors, hb.Capabilities
			}
		}
	}
	return dto
}

func tokenDTO(t agent.EnrollmentToken) contract.EnrollmentToken {
	return contract.EnrollmentToken{ID: t.ID, ProjectID: t.ProjectID, Description: t.Description, ExpiresAt: t.ExpiresAt,
		UsedAt: t.UsedAt, RevokedAt: t.RevokedAt, CreatedAt: t.CreatedAt}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
