// Package control contains the agent control-plane use cases: enrollment,
// identity / credential management, remote configuration, inventory
// publishing and credential rotation (AGENTS.md §11).
package control

import (
	"context"
	"errors"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Credentials is the persisted agent identity.
type Credentials struct {
	AgentID            string    `json:"agent_id"`
	ServerID           string    `json:"server_id"`
	OrganizationID     string    `json:"organization_id"`
	ProjectID          string    `json:"project_id"`
	Credential         string    `json:"credential"`
	ExpiresAt          time.Time `json:"expires_at"`
	PlatformURL        string    `json:"platform_url"`
	IngestURL          string    `json:"ingest_url"`
	ControlGRPCAddress string    `json:"control_grpc_address"`
	EnrolledAt         time.Time `json:"enrolled_at"`
}

// Valid reports whether the credentials look usable.
func (c *Credentials) Valid() bool {
	return c != nil && c.AgentID != "" && c.Credential != ""
}

// PlatformClient is the port to the Platform control-plane API.
type PlatformClient interface {
	Enroll(ctx context.Context, req contract.EnrollRequest) (contract.EnrollResponse, error)
	Heartbeat(ctx context.Context, creds Credentials, req contract.HeartbeatRequest) (contract.HeartbeatResponse, error)
	FetchConfig(ctx context.Context, creds Credentials) (contract.RemoteConfig, error)
	PublishInventory(ctx context.Context, creds Credentials, report contract.InventoryReport) (contract.InventoryAck, error)
	RotateCredential(ctx context.Context, creds Credentials) (contract.RotateCredentialResponse, error)
	UpgradeInfo(ctx context.Context, creds Credentials) (*contract.UpgradeInfo, error)
}

// CredentialStore persists the agent identity locally.
type CredentialStore interface {
	Load() (*Credentials, error)
	Save(c Credentials) error
	Delete() error
}

// StreamHandler receives control-stream commands.
type StreamHandler interface {
	OnConfigChanged(version int64)
	OnRotateCredential()
	OnUpgradeAvailable(version string)
	// OnTask runs an on-demand task and returns its result (blocking).
	OnTask(task contract.AgentTask) contract.AgentTaskResult
}

// ControlStream is the port for the bidirectional gRPC control stream.
type ControlStream interface {
	Run(ctx context.Context, creds Credentials, status func() contract.HeartbeatRequest, h StreamHandler) error
}

// Errors.
var (
	// ErrUnauthorized is returned when the platform rejects the credential.
	ErrUnauthorized = errors.New("agent credential rejected")
	// ErrNoEnrollmentToken means the agent cannot enroll yet.
	ErrNoEnrollmentToken = errors.New("no enrollment token configured")
	// ErrNotEnrolled means no credentials are available.
	ErrNotEnrolled = errors.New("agent not enrolled")
)
