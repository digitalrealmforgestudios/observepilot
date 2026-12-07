// Package port defines the repository and external-system interfaces used by
// platform use cases. Infrastructure packages implement them.
package port

import (
	"context"
	"io"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/project"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/terminal"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/user"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// OrganizationRepository persists organizations and memberships.
type OrganizationRepository interface {
	Create(ctx context.Context, o organization.Organization) error
	Get(ctx context.Context, id string) (organization.Organization, error)
	GetBySlug(ctx context.Context, slug string) (organization.Organization, error)
	List(ctx context.Context) ([]organization.Organization, error)
	UpdateQuota(ctx context.Context, id string, q organization.Quota) error
	AddMember(ctx context.Context, m organization.Membership) error
	RemoveMember(ctx context.Context, orgID, userID string) error
	Membership(ctx context.Context, orgID, userID string) (organization.Membership, error)
	MembershipsForUser(ctx context.Context, userID string) ([]organization.Membership, error)
	Members(ctx context.Context, orgID string) ([]organization.Membership, error)
}

// ProjectRepository persists projects.
type ProjectRepository interface {
	Create(ctx context.Context, p project.Project) error
	Get(ctx context.Context, id string) (project.Project, error)
	ListByOrg(ctx context.Context, orgID string) ([]project.Project, error)
}

// UserRepository persists users.
type UserRepository interface {
	Upsert(ctx context.Context, u user.User) error
	Get(ctx context.Context, id string) (user.User, error)
}

// EnrollmentTokenRepository persists enrollment tokens.
type EnrollmentTokenRepository interface {
	Create(ctx context.Context, t agent.EnrollmentToken) error
	GetByHash(ctx context.Context, hash string) (agent.EnrollmentToken, error)
	// Consume marks the token used atomically; it fails with domain.ErrConflict
	// when the token was already used, revoked or expired (single-use).
	Consume(ctx context.Context, id, agentID string, at time.Time) error
	Revoke(ctx context.Context, id string, at time.Time) error
	ListByProject(ctx context.Context, projectID string) ([]agent.EnrollmentToken, error)
	Get(ctx context.Context, id string) (agent.EnrollmentToken, error)
}

// AgentRepository persists agent identities.
type AgentRepository interface {
	Create(ctx context.Context, a agent.Agent) error
	Get(ctx context.Context, id string) (agent.Agent, error)
	Update(ctx context.Context, a agent.Agent) error
	List(ctx context.Context, orgID, projectID string) ([]agent.Agent, error)
	ListStale(ctx context.Context, before time.Time) ([]agent.Agent, error)
}

// ServerRepository persists servers.
type ServerRepository interface {
	Create(ctx context.Context, s server.Server) error
	Get(ctx context.Context, id string) (server.Server, error)
	FindByHost(ctx context.Context, projectID, hostID string) (server.Server, error)
	Update(ctx context.Context, s server.Server) error
	List(ctx context.Context, f server.Filter) ([]server.Server, int, error)
	Delete(ctx context.Context, id string) error
	Count(ctx context.Context, orgID string) (int, error)
}

// ResourceRepository persists the inventory.
type ResourceRepository interface {
	Upsert(ctx context.Context, rs []resource.Resource) error
	MarkRemoved(ctx context.Context, agentID string, ids []string, at time.Time) (int, error)
	// MarkRemovedExcept marks every active resource of the agent not in keep as removed.
	MarkRemovedExcept(ctx context.Context, agentID string, keep []string, at time.Time) (int, error)
	Get(ctx context.Context, id string) (resource.Resource, error)
	List(ctx context.Context, f resource.Filter) ([]resource.Resource, int, error)
	Counts(ctx context.Context, f resource.Filter) ([]resource.Count, error)
	PurgeRemovedBefore(ctx context.Context, orgID string, before time.Time) (int, error)
}

// ConfigRepository persists remote agent configuration documents.
type ConfigRepository interface {
	Get(ctx context.Context, projectID, agentID string) (agent.RemoteConfig, error)
	Put(ctx context.Context, c agent.RemoteConfig) (agent.RemoteConfig, error) // increments the version
}

// ReleaseRepository lists available agent releases for upgrades.
type ReleaseRepository interface {
	Find(ctx context.Context, version, os, arch string) (agent.Release, error)
	Put(ctx context.Context, r agent.Release) error
}

// AlertRepository persists alerting state.
type AlertRepository interface {
	CreateRule(ctx context.Context, r alert.Rule) error
	UpdateRule(ctx context.Context, r alert.Rule) error
	DeleteRule(ctx context.Context, id string) error
	GetRule(ctx context.Context, id string) (alert.Rule, error)
	ListRules(ctx context.Context, orgID, projectID string) ([]alert.Rule, error)
	ListEnabledRules(ctx context.Context) ([]alert.Rule, error)

	UpsertAlert(ctx context.Context, a alert.Alert) error
	GetAlert(ctx context.Context, id string) (alert.Alert, error)
	ListAlerts(ctx context.Context, orgID, projectID string, activeOnly bool) ([]alert.Alert, error)
	ListAlertsForRule(ctx context.Context, ruleID string) ([]alert.Alert, error)

	AppendEvent(ctx context.Context, e alert.Event) error
	ListEvents(ctx context.Context, orgID, projectID string, limit int) ([]alert.Event, error)

	CreateSilence(ctx context.Context, s alert.Silence) error
	ListSilences(ctx context.Context, orgID, projectID string, activeAt *time.Time) ([]alert.Silence, error)
	DeleteSilence(ctx context.Context, id string) error

	CreateChannel(ctx context.Context, c alert.Channel) error
	ListChannels(ctx context.Context, orgID, projectID string) ([]alert.Channel, error)
	DeleteChannel(ctx context.Context, id string) error
}

// AuditRepository persists the audit log.
type AuditRepository interface {
	Append(ctx context.Context, e contract.AuditLog) error
	List(ctx context.Context, orgID string, limit int) ([]contract.AuditLog, error)
	PurgeBefore(ctx context.Context, before time.Time) (int, error)
}

// TerminalRepository persists SSH terminal credentials and sessions.
type TerminalRepository interface {
	PutCredential(ctx context.Context, c terminal.Credential) error
	GetCredential(ctx context.Context, serverID string) (terminal.Credential, error)
	ListCredentials(ctx context.Context, orgID string) ([]terminal.Credential, error)
	DeleteCredential(ctx context.Context, serverID string) error
	// PinHostKey stores the host key fingerprint only when none is pinned yet.
	PinHostKey(ctx context.Context, serverID, fingerprint string) error

	CreateSession(ctx context.Context, s terminal.Session) error
	GetSession(ctx context.Context, id string) (terminal.Session, error)
	// ActivateSession moves a pending session to active atomically (single-use
	// ticket); it fails with domain.ErrConflict when it is no longer pending.
	ActivateSession(ctx context.Context, id string, at time.Time, clientIP string) error
	UpdateSession(ctx context.Context, s terminal.Session) error
	ListSessions(ctx context.Context, f terminal.Filter) ([]terminal.Session, error)
	// PurgeSessionsBefore deletes ended sessions and returns their recording keys.
	PurgeSessionsBefore(ctx context.Context, before time.Time) ([]string, error)
}

// Store aggregates all repositories.
type Store struct {
	Orgs      OrganizationRepository
	Projects  ProjectRepository
	Users     UserRepository
	Tokens    EnrollmentTokenRepository
	Agents    AgentRepository
	Servers   ServerRepository
	Resources ResourceRepository
	Configs   ConfigRepository
	Releases  ReleaseRepository
	Alerts    AlertRepository
	Audit     AuditRepository
	Terminal  TerminalRepository
	Ping      func(ctx context.Context) error
	Close     func() error
}

// --- External systems --------------------------------------------------------

// Scope restricts telemetry queries to a tenant (AGENTS.md §18.3).
type Scope struct {
	OrganizationID string
	ProjectID      string // optional
}

// MetricsStore queries metrics storage (VictoriaMetrics).
type MetricsStore interface {
	QueryRange(ctx context.Context, scope Scope, query string, start, end time.Time, step time.Duration) ([]contract.MetricSeries, error)
	QueryInstant(ctx context.Context, scope Scope, query string, at time.Time) ([]contract.MetricSeries, error)
	Ping(ctx context.Context) error
}

// LogStore queries log storage (Loki).
type LogStore interface {
	Query(ctx context.Context, scope Scope, logql string, start, end time.Time, limit int, forward bool) ([]contract.LogEntry, error)
	Ping(ctx context.Context) error
}

// TelemetryForwarder forwards validated OTLP payloads to the collector gateway.
type TelemetryForwarder interface {
	Forward(ctx context.Context, signal string, orgID string, body []byte) error
}

// Presence tracks short-lived agent liveness (Redis).
type Presence interface {
	Touch(ctx context.Context, agentID string, at time.Time) error
	LastSeen(ctx context.Context, agentID string) (time.Time, bool, error)
}

// RateLimiter enforces per-tenant ingest quotas.
type RateLimiter interface {
	Allow(ctx context.Context, key string, perSecond int) (bool, error)
}

// Locker provides distributed leader election for background jobs (HA).
type Locker interface {
	TryLock(ctx context.Context, name string, ttl time.Duration) (bool, error)
	Unlock(ctx context.Context, name string) error
}

// Bus publishes control-plane notifications (config changes, rotations).
type Bus interface {
	Publish(ctx context.Context, msg AgentCommand) error
	Subscribe(ctx context.Context) (<-chan AgentCommand, error)
}

// AgentCommand is pushed to agents through the gRPC control stream.
type AgentCommand struct {
	AgentID       string // empty = all agents of the project
	ProjectID     string
	Type          string // config_changed, rotate_credential, upgrade_available, task, task_result
	ConfigVersion int64
	Version       string
	// On-demand tasks: Type "task" carries Task to the replica holding the
	// agent's stream; Type "task_result" carries Result back to the waiting replica.
	TaskID string                    `json:",omitempty"`
	Task   *contract.AgentTask       `json:",omitempty"`
	Result *contract.AgentTaskResult `json:",omitempty"`
}

// Notifier delivers alert notifications.
type Notifier interface {
	Notify(ctx context.Context, ch alert.Channel, a alert.Alert, transition string) error
}

// TokenVerifier verifies human (Keycloak) access tokens.
type TokenVerifier interface {
	Verify(ctx context.Context, rawToken string) (Claims, error)
}

// Claims are the identity claims of a verified human token.
type Claims struct {
	Subject string
	Email   string
	Name    string
	Groups  []string
}

// Clock abstracts time for tests.
type Clock func() time.Time

// --- Terminal ------------------------------------------------------------------

// SecretBox encrypts secrets at rest (SSH credentials). aad binds the
// ciphertext to its owner so it cannot be moved to another record.
type SecretBox interface {
	Seal(plaintext, aad []byte) ([]byte, error)
	Open(ciphertext, aad []byte) ([]byte, error)
}

// SSHTarget describes where and how to log in.
type SSHTarget struct {
	Address    string
	Username   string
	Password   string
	PrivateKey []byte
	Passphrase []byte
	// HostKey is the pinned SHA256 fingerprint; empty = trust on first use.
	HostKey    string
	Cols, Rows int
	Term       string
	// Timeout bounds the network part (TCP connect, handshake, login); key
	// decryption is not counted. 0 = only ctx.
	Timeout time.Duration
}

// SSHDialer opens interactive shells over SSH.
type SSHDialer interface {
	// Open logs in, requests a PTY and starts the login shell. It returns
	// the host key fingerprint presented by the server.
	Open(ctx context.Context, t SSHTarget) (Shell, string, error)
	// Check connects and logs in without starting a shell (connection test).
	// It returns the host key fingerprint presented by the server.
	Check(ctx context.Context, t SSHTarget) (string, error)
	// CheckPrivateKey validates a private key (and passphrase) without dialing.
	CheckPrivateKey(key, passphrase []byte) error
}

// Shell is an interactive remote shell with a PTY.
type Shell interface {
	io.Reader // PTY output
	io.Writer // keyboard input
	Resize(cols, rows int) error
	// Wait blocks until the remote shell exits and returns its exit code
	// (-1 when unknown).
	Wait() (int, error)
	Close() error
}

// RecordingStore stores terminal session recordings (asciicast v2). It is
// object storage, never PostgreSQL.
type RecordingStore interface {
	Create(ctx context.Context, key string) (io.WriteCloser, error)
	Open(ctx context.Context, key string) (io.ReadCloser, int64, error)
	Delete(ctx context.Context, key string) error
}
