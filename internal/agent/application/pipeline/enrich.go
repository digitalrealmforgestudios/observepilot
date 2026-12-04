package pipeline

import (
	"sync"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Standard resource attribute keys (AGENTS.md §19.3).
const (
	AttrOrganizationID = "observepilot.organization.id"
	AttrProjectID      = "observepilot.project.id"
	AttrAgentID        = "observepilot.agent.id"
	AttrResourceID     = "observepilot.resource.id"
	AttrResourceType   = "observepilot.resource.type"
	AttrHostID         = "host.id"
	AttrHostName       = "host.name"
	AttrHostArch       = "host.arch"
	AttrOSType         = "os.type"
	AttrOSVersion      = "os.version"
	AttrEnvironment    = "deployment.environment"
	AttrRegion         = "cloud.region"
	AttrServiceName    = "service.name"
)

// Enricher attaches agent-wide resource attributes to every signal.
// Identity attributes are updated after enrollment; the ingest gateway
// re-validates tenant attributes server-side (AGENTS.md §18.3).
type Enricher struct {
	mu    sync.RWMutex
	attrs map[string]string
}

// NewEnricher creates an enricher with initial attributes.
func NewEnricher(attrs map[string]string) *Enricher {
	e := &Enricher{attrs: map[string]string{}}
	e.Set(attrs)
	return e
}

// Set merges attributes (empty values delete the key).
func (e *Enricher) Set(attrs map[string]string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, v := range attrs {
		if v == "" {
			delete(e.attrs, k)
			continue
		}
		e.attrs[k] = v
	}
}

// Attributes returns a copy of the global attributes.
func (e *Enricher) Attributes() map[string]string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[string]string, len(e.attrs))
	for k, v := range e.attrs {
		out[k] = v
	}
	return out
}

// EnrichMetrics merges global attributes into each metric resource. Metric
// specific resource attributes take precedence.
func (e *Enricher) EnrichMetrics(ms []telemetry.Metric) {
	global := e.Attributes()
	for i := range ms {
		ms[i].Resource = merge(global, ms[i].Resource)
	}
}

// EnrichLogs merges global attributes into each log record resource.
func (e *Enricher) EnrichLogs(ls []telemetry.LogRecord) {
	global := e.Attributes()
	for i := range ls {
		ls[i].Resource = merge(global, ls[i].Resource)
	}
}

func merge(base, over map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		if v != "" {
			out[k] = v
		}
	}
	if _, ok := out[AttrResourceType]; !ok {
		out[AttrResourceType] = "host"
	}
	return out
}
