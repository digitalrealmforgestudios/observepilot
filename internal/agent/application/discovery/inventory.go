// Package discovery implements the discovery manager: it runs discovery
// modules at start-up, periodically (reconciliation) and on events, keeps a
// unified inventory and publishes changes (AGENTS.md §3).
package discovery

import (
	"sort"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// Inventory is the in-memory unified resource inventory. Each resource is
// owned by exactly one discovery module.
type Inventory struct {
	mu        sync.RWMutex
	resources map[string]entry
	owners    map[string]map[string]struct{} // module -> resource IDs
	// dirty holds IDs changed since the last publish; removed holds IDs
	// removed since the last publish.
	dirty   map[string]struct{}
	removed map[string]struct{}
}

type entry struct {
	res         resource.Resource
	fingerprint string
	owner       string
}

// NewInventory creates an empty inventory.
func NewInventory() *Inventory {
	return &Inventory{
		resources: map[string]entry{},
		owners:    map[string]map[string]struct{}{},
		dirty:     map[string]struct{}{},
		removed:   map[string]struct{}{},
	}
}

// Reconcile replaces the set of resources owned by module with found and
// returns the resulting events (added / updated / removed).
func (inv *Inventory) Reconcile(module string, found []resource.Resource, now time.Time) []event.ResourceEvent {
	inv.mu.Lock()
	defer inv.mu.Unlock()

	var events []event.ResourceEvent
	seen := make(map[string]struct{}, len(found))
	owned := inv.owners[module]
	if owned == nil {
		owned = map[string]struct{}{}
		inv.owners[module] = owned
	}

	for _, r := range found {
		if r.ID == "" {
			continue
		}
		if _, dup := seen[r.ID]; dup {
			continue
		}
		seen[r.ID] = struct{}{}
		fp := r.Fingerprint()
		prev, exists := inv.resources[r.ID]
		if exists && prev.owner != module {
			// Another module owns this resource; keep the first owner.
			continue
		}
		r = r.Clone()
		r.LastSeen = now
		if exists {
			r.FirstSeen = prev.res.FirstSeen
		} else {
			r.FirstSeen = now
		}
		inv.resources[r.ID] = entry{res: r, fingerprint: fp, owner: module}
		owned[r.ID] = struct{}{}
		switch {
		case !exists:
			inv.dirty[r.ID] = struct{}{}
			delete(inv.removed, r.ID)
			events = append(events, event.ResourceEvent{Kind: event.Added, Source: module, Resource: r, Time: now})
		case prev.fingerprint != fp:
			inv.dirty[r.ID] = struct{}{}
			events = append(events, event.ResourceEvent{Kind: event.Updated, Source: module, Resource: r, Time: now})
		}
	}

	for id := range owned {
		if _, ok := seen[id]; ok {
			continue
		}
		prev := inv.resources[id]
		delete(inv.resources, id)
		delete(owned, id)
		delete(inv.dirty, id)
		inv.removed[id] = struct{}{}
		rr := prev.res
		rr.State = resource.StateRemoved
		events = append(events, event.ResourceEvent{Kind: event.Removed, Source: module, Resource: rr, Time: now})
	}
	return events
}

// Delta returns changed and removed resources since the last call to
// MarkPublished. When full is true all resources are returned.
func (inv *Inventory) Delta(full bool) (changed []resource.Resource, removed []string) {
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	if full {
		changed = make([]resource.Resource, 0, len(inv.resources))
		for _, e := range inv.resources {
			changed = append(changed, e.res)
		}
	} else {
		for id := range inv.dirty {
			if e, ok := inv.resources[id]; ok {
				changed = append(changed, e.res)
			}
		}
	}
	for id := range inv.removed {
		removed = append(removed, id)
	}
	sort.Slice(changed, func(i, j int) bool { return changed[i].ID < changed[j].ID })
	sort.Strings(removed)
	return changed, removed
}

// MarkPublished clears the given IDs from the dirty / removed sets.
func (inv *Inventory) MarkPublished(changed []resource.Resource, removed []string) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	for _, r := range changed {
		if cur, ok := inv.resources[r.ID]; ok && cur.fingerprint == r.Fingerprint() {
			delete(inv.dirty, r.ID)
		}
	}
	for _, id := range removed {
		delete(inv.removed, id)
	}
}

// HasPending reports whether there are unpublished changes.
func (inv *Inventory) HasPending() bool {
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	return len(inv.dirty) > 0 || len(inv.removed) > 0
}

// List returns all resources, optionally filtered by type.
func (inv *Inventory) List(types ...resource.Type) []resource.Resource {
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	want := map[resource.Type]bool{}
	for _, t := range types {
		want[t] = true
	}
	out := make([]resource.Resource, 0, len(inv.resources))
	for _, e := range inv.resources {
		if len(want) == 0 || want[e.res.Type] {
			out = append(out, e.res)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns a resource by ID.
func (inv *Inventory) Get(id string) (resource.Resource, bool) {
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	e, ok := inv.resources[id]
	return e.res, ok
}

// Len returns the number of tracked resources.
func (inv *Inventory) Len() int {
	inv.mu.RLock()
	defer inv.mu.RUnlock()
	return len(inv.resources)
}
