// Package handler implements the Platform API HTTP handlers.
package handler

import (
	"go.uber.org/zap"

	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	alertapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/apm"
	assistantapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/assistant"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	dashboardapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/dashboard"
	finopsapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/finops"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/ingest"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/inventory"
	orgapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	securityapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/security"
	serverapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/telemetry"
	terminalapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/terminal"
)

// AuthInfo is published to CLI and dashboard for OIDC login discovery.
type AuthInfo struct {
	Mode        string `json:"mode"`
	Issuer      string `json:"issuer"`
	CLIClientID string `json:"cli_client_id"`
	WebClientID string `json:"web_client_id"`
}

// Handler holds every use case needed by the HTTP API.
type Handler struct {
	Log        *zap.Logger
	Store      port.Store
	Auth       *auth.Service
	Orgs       *orgapp.Service
	Agents     *agentapp.Service
	Tasks      *agentapp.TaskService
	Servers    *serverapp.Service
	Inventory  *inventory.Service
	Telemetry  *telemetry.Service
	Alerts     *alertapp.Service
	Audit      *audit.Service
	Ingest     *ingest.Service
	Terminal   *terminalapp.Service
	APM        *apm.Service
	Dashboards *dashboardapp.Service
	Security   *securityapp.Service
	FinOps     *finopsapp.Service
	Assistant  *assistantapp.Service
	IngestKeys *ingest.KeyService
	// TerminalOpts configure the terminal WebSocket.
	TerminalOpts TerminalOptions
	AuthInfo     AuthInfo
	Version      string
	Checks       map[string]func() error // readiness checks
	Now          port.Clock
}
