// Package dashboard models user-defined dashboards and saved queries. The
// dashboard layout and panels are an opaque JSON document validated by the
// application layer; only metadata is modelled here.
package dashboard

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Dashboard is a user-defined dashboard.
type Dashboard struct {
	ID             string
	OrganizationID string
	ProjectID      string // empty = organization-wide
	UID            string // stable, human readable identifier (dashboard-as-code)
	Title          string
	Description    string
	Tags           []string
	// Definition is the dashboard document (variables, panels, layout).
	Definition json.RawMessage
	Version    int
	CreatedBy  string
	UpdatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Validate checks the metadata.
func (d Dashboard) Validate() error {
	switch {
	case strings.TrimSpace(d.Title) == "":
		return fmt.Errorf("%w: dashboard title required", domain.ErrInvalid)
	case len(d.Title) > 200:
		return fmt.Errorf("%w: dashboard title too long", domain.ErrInvalid)
	case !validUID(d.UID):
		return fmt.Errorf("%w: uid must be 1-64 characters of a-z, 0-9, '-' or '_'", domain.ErrInvalid)
	case len(d.Definition) > 2<<20:
		return fmt.Errorf("%w: dashboard definition larger than 2 MiB", domain.ErrInvalid)
	}
	return nil
}

func validUID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// Query kinds.
const (
	KindMetrics = "metrics" // MetricsQL
	KindLogs    = "logs"    // LogQL
	KindTraces  = "traces"  // TraceQL
)

// SavedQuery is a named query reusable in explorers and dashboards.
type SavedQuery struct {
	ID             string
	OrganizationID string
	ProjectID      string
	Name           string
	Description    string
	Kind           string
	Query          string
	// Options holds explorer state (time range, filters, visualisation).
	Options   json.RawMessage
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Validate checks the saved query.
func (q SavedQuery) Validate() error {
	switch {
	case strings.TrimSpace(q.Name) == "":
		return fmt.Errorf("%w: name required", domain.ErrInvalid)
	case q.Kind != KindMetrics && q.Kind != KindLogs && q.Kind != KindTraces:
		return fmt.Errorf("%w: kind must be metrics, logs or traces", domain.ErrInvalid)
	case strings.TrimSpace(q.Query) == "":
		return fmt.Errorf("%w: query required", domain.ErrInvalid)
	case len(q.Query) > 64<<10:
		return fmt.Errorf("%w: query too long", domain.ErrInvalid)
	}
	return nil
}
