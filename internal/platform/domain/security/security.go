// Package security models the security posture report of a server. The
// agent sends a complete report periodically; the platform keeps the latest
// one per server (inventory-like metadata, never raw telemetry).
package security

import (
	"encoding/json"
	"time"
)

// Report is the latest security report of a server.
type Report struct {
	ServerID       string
	OrganizationID string
	ProjectID      string
	AgentID        string
	Hostname       string
	Score          int // 0-100
	Critical       int // failed checks / vulnerabilities by severity
	High           int
	Medium         int
	Low            int
	CollectedAt    time.Time
	ReceivedAt     time.Time
	// Data is the full report document (contract.SecurityReport).
	Data json.RawMessage
}
