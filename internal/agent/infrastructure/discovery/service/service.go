// Package service implements system service discovery through an
// extensible ServiceManager interface (systemd, launchd, Windows SCM …),
// supporting non-systemd environments (AGENTS.md §4.2).
package service

import (
	"context"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Manager abstracts an OS service manager.
type Manager interface {
	Name() string
	// Available returns collector.ErrUnavailable when the manager is not
	// present or collector.ErrPermissionDenied when it cannot be queried.
	Available(ctx context.Context) error
	List(ctx context.Context) ([]resource.SystemServiceInfo, error)
}

// Watcher is optionally implemented by managers supporting change notifications.
type Watcher interface {
	Watch(ctx context.Context, trigger func(reason string)) error
}

// Lister caches the service list so discovery and metrics share one query.
type Lister struct {
	mgr Manager
	ttl time.Duration

	mu   sync.Mutex
	at   time.Time
	last []resource.SystemServiceInfo
}

// NewLister creates a cached lister.
func NewLister(mgr Manager, ttl time.Duration) *Lister { return &Lister{mgr: mgr, ttl: ttl} }

// Manager returns the underlying service manager.
func (l *Lister) Manager() Manager { return l.mgr }

// List returns the cached or fresh list.
func (l *Lister) List(ctx context.Context) ([]resource.SystemServiceInfo, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last != nil && time.Since(l.at) < l.ttl {
		return l.last, nil
	}
	if err := l.mgr.Available(ctx); err != nil {
		return nil, err
	}
	list, err := l.mgr.List(ctx)
	if err != nil {
		return nil, err
	}
	l.last, l.at = list, time.Now()
	return list, nil
}

// Invalidate drops the cache (used on change notifications).
func (l *Lister) Invalidate() {
	l.mu.Lock()
	l.last = nil
	l.mu.Unlock()
}

// Discovery is the system service discovery module.
type Discovery struct {
	hostID string
	lister *Lister
}

// NewDiscovery creates the module.
func NewDiscovery(hostID string, lister *Lister) *Discovery {
	return &Discovery{hostID: hostID, lister: lister}
}

// Name implements Discovery.
func (d *Discovery) Name() string { return "service" }

// Discover implements Discovery.
func (d *Discovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	list, err := d.lister.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Resource, 0, len(list))
	for _, s := range list {
		out = append(out, s.ToResource(d.hostID))
	}
	return out, nil
}

// Watch implements WatchableDiscovery when the manager supports it.
func (d *Discovery) Watch(ctx context.Context, trigger func(reason string)) error {
	w, ok := d.lister.mgr.(Watcher)
	if !ok {
		<-ctx.Done() // polling only
		return nil
	}
	return w.Watch(ctx, func(reason string) {
		d.lister.Invalidate()
		trigger(reason)
	})
}

// Capabilities implements CapabilityReporter.
func (d *Discovery) Capabilities(ctx context.Context) []collector.Capability {
	err := d.lister.mgr.Available(ctx)
	c := collector.Capability{Name: "service_manager:" + d.lister.mgr.Name(), Status: contract.CapabilitySupported}
	switch {
	case err == nil:
	case err == collector.ErrPermissionDenied:
		c.Status, c.Detail = contract.CapabilityPermissionDenied, "agent cannot query the service manager; grant D-Bus / launchctl access"
	default:
		c.Status, c.Detail = contract.CapabilityUnavailable, err.Error()
	}
	return []collector.Capability{c}
}

// noopManager is used on platforms without a supported service manager.
type noopManager struct{ name string }

func (n noopManager) Name() string { return n.name }
func (n noopManager) Available(context.Context) error {
	return collector.ErrUnavailable
}
func (n noopManager) List(context.Context) ([]resource.SystemServiceInfo, error) {
	return nil, collector.ErrUnavailable
}
