// Package resource models the unified infrastructure inventory stored by the
// platform (AGENTS.md §19).
package resource

import "time"

// Resource is one inventory record. Removed resources are kept (soft-deleted)
// until the retention policy purges them so history stays queryable.
type Resource struct {
	ID             string
	OrganizationID string
	ProjectID      string
	AgentID        string
	ServerID       string
	Type           string
	NativeID       string
	Name           string
	HostID         string
	ParentID       string
	State          string
	Attributes     map[string]string
	FirstSeen      time.Time
	LastSeen       time.Time
	RemovedAt      *time.Time
}

// Filter selects resources.
type Filter struct {
	OrganizationID string
	ProjectID      string
	ServerID       string
	AgentID        string
	Types          []string
	ParentID       string
	Attr           map[string]string // exact attribute matches
	Search         string
	IncludeRemoved bool
	Limit, Offset  int
}

// Count is an aggregate of resources per type.
type Count struct {
	Type  string
	State string
	N     int
}
