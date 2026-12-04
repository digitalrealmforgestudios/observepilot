package integration

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Status tracks the health of every integration instance so detected
// applications can be reported as covered or requiring configuration.
type Status struct {
	mu    sync.Mutex
	items map[string]entry
}

type entry struct {
	kind, name string
	ok         bool
	err        string
	at         time.Time
	auto       bool
}

// NewStatus creates an empty status registry.
func NewStatus() *Status { return &Status{items: map[string]entry{}} }

// Declare registers an integration instance before its first run.
func (s *Status) Declare(kind, name string, auto bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[kind+"/"+name]; !ok {
		s.items[kind+"/"+name] = entry{kind: kind, name: name, auto: auto}
	}
}

// Record stores the result of a collection.
func (s *Status) Record(kind, name string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.items[kind+"/"+name]
	e.kind, e.name, e.at, e.ok = kind, name, time.Now(), err == nil
	e.err = ""
	if err != nil {
		e.err = err.Error()
	}
	s.items[kind+"/"+name] = e
}

// Configured reports whether a working integration exists for kind.
func (s *Status) Configured(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.items {
		if e.kind == kind && (e.ok || !e.auto) {
			return true
		}
	}
	return false
}

// Capabilities implements CapabilityReporter.
func (s *Status) Capabilities(context.Context) []collector.Capability {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]collector.Capability, 0, len(s.items))
	for _, e := range s.items {
		c := collector.Capability{Name: "integration:" + e.kind + ":" + e.name}
		switch {
		case e.at.IsZero():
			c.Status, c.Detail = contract.CapabilitySupported, "pending first collection"
		case e.ok:
			c.Status = contract.CapabilitySupported
		case e.auto:
			c.Status, c.Detail = contract.CapabilityRequiresIntegration, "auto-detection failed: "+e.err
		default:
			c.Status, c.Detail = contract.CapabilityError, e.err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
