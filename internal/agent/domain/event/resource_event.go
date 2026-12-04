// Package event defines resource lifecycle events emitted by discovery.
package event

import (
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Kind of a resource event.
type Kind string

// Event kinds.
const (
	Added   Kind = "added"
	Updated Kind = "updated"
	Removed Kind = "removed"
)

// ResourceEvent signals a change in the inventory.
type ResourceEvent struct {
	Kind     Kind
	Source   string // discovery module name
	Resource resource.Resource
	Time     time.Time
}

// Listener reacts to resource events. Implementations must not block.
type Listener interface {
	OnResourceEvent(ev ResourceEvent)
}

// ListenerFunc adapts a function to the Listener interface.
type ListenerFunc func(ev ResourceEvent)

// OnResourceEvent implements Listener.
func (f ListenerFunc) OnResourceEvent(ev ResourceEvent) { f(ev) }
