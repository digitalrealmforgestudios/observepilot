// Package server models monitored servers. A server can host Docker,
// Kubernetes node components and other runtimes simultaneously; it is never
// forced into a single mutually exclusive type (AGENTS.md §19.1).
package server

import (
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/agent"
)

// Server is a monitored machine.
type Server struct {
	ID             string
	OrganizationID string
	ProjectID      string
	Name           string
	Hostname       string
	HostID         string
	OS             string
	Platform       string
	Arch           string
	Labels         map[string]string
	AgentID        string
	LastHeartbeat  *time.Time
	AgentVersion   string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Status derives the online / offline state from the last heartbeat.
func (s Server) Status(now time.Time) string {
	switch {
	case s.LastHeartbeat == nil:
		return agent.StatusPending
	case now.Sub(*s.LastHeartbeat) > agent.StaleAfter:
		return agent.StatusOffline
	default:
		return agent.StatusOnline
	}
}

// Filter selects servers.
type Filter struct {
	OrganizationID string
	ProjectID      string
	Search         string
	Limit, Offset  int
}
