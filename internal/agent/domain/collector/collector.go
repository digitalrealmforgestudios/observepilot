// Package collector defines the contracts every collector and discovery
// module implements (AGENTS.md §9). Collectors have independent lifecycles;
// one failing collector must never stop the others.
package collector

import (
	"context"
	"errors"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Collector is a long-running component with an explicit lifecycle
// (log tailers, event watchers, control streams).
//
// Start must return quickly after starting background work; Health reports
// whether the background work is still functioning; Stop releases resources.
type Collector interface {
	Name() string
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Health(ctx context.Context) error
}

// Discovery discovers resources. It is invoked at start-up and periodically
// for reconciliation.
type Discovery interface {
	Name() string
	Discover(ctx context.Context) ([]resource.Resource, error)
}

// WatchableDiscovery additionally supports event-driven discovery (Docker
// events, Kubernetes watch, D-Bus signals). Watch blocks until ctx is done or
// the watch fails, calling trigger whenever the inventory may have changed.
type WatchableDiscovery interface {
	Discovery
	Watch(ctx context.Context, trigger func(reason string)) error
}

// MetricCollector collects metrics on a schedule and emits them to a sink
// injected at construction time.
type MetricCollector interface {
	Name() string
	Collect(ctx context.Context) error
}

// LogCollector streams logs to a sink injected at construction time.
type LogCollector interface {
	Name() string
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// Capability describes observability coverage of a technology.
type Capability struct {
	Name       string
	Status     string // see contract.Capability* constants
	Detail     string
	Attributes map[string]string // machine-readable details (optional)
}

// CapabilityReporter is implemented by modules that can explain what they
// can and cannot observe (AGENTS.md §23 "report capability coverage").
type CapabilityReporter interface {
	Capabilities(ctx context.Context) []Capability
}

// Availability lets a module declare whether its technology exists on the
// host. Modules returning ErrUnavailable are reported but not treated as failures.
type Availability interface {
	Available(ctx context.Context) error
}

// Sentinel errors.
var (
	// ErrUnavailable means the observed technology is not installed / reachable.
	ErrUnavailable = errors.New("technology unavailable on this host")
	// ErrPermissionDenied means the agent lacks permissions for the module.
	ErrPermissionDenied = errors.New("permission denied")
)

// State of a collector.
type State string

// Collector states.
const (
	StateRunning     State = "running"
	StateDegraded    State = "degraded"
	StateFailed      State = "failed"
	StateStopped     State = "stopped"
	StateDisabled    State = "disabled"
	StateUnavailable State = "unavailable"
)

// Status is a snapshot of a collector's health.
type Status struct {
	Name        string
	Kind        string
	State       State
	LastError   string
	LastSuccess time.Time
	Interval    time.Duration
	Runs        int64
	Failures    int64
}
