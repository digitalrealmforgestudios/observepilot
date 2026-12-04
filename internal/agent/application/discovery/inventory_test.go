package discovery

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

func ctr(id, state string) resource.Resource {
	return resource.ContainerInfo{ID: id, Name: "c-" + id, Runtime: "docker", State: state}.ToResource("host1")
}

func TestReconcileDetectsAddedUpdatedRemoved(t *testing.T) {
	inv := NewInventory()
	now := time.Now()
	evs := inv.Reconcile("docker", []resource.Resource{ctr("a", "running"), ctr("b", "running")}, now)
	if len(evs) != 2 || evs[0].Kind != event.Added {
		t.Fatalf("expected 2 added events, got %+v", evs)
	}
	evs = inv.Reconcile("docker", []resource.Resource{ctr("a", "exited"), ctr("b", "running")}, now.Add(time.Second))
	if len(evs) != 1 || evs[0].Kind != event.Updated || evs[0].Resource.State != resource.StateStopped {
		t.Fatalf("expected 1 update event, got %+v", evs)
	}
	first := evs[0].Resource.FirstSeen
	if !first.Equal(now) {
		t.Fatalf("first seen not preserved: %v vs %v", first, now)
	}
	evs = inv.Reconcile("docker", []resource.Resource{ctr("b", "running")}, now.Add(2*time.Second))
	if len(evs) != 1 || evs[0].Kind != event.Removed {
		t.Fatalf("expected removal, got %+v", evs)
	}
	changed, removed := inv.Delta(false)
	if len(removed) != 1 || len(changed) != 1 {
		t.Fatalf("delta changed=%d removed=%d", len(changed), len(removed))
	}
	inv.MarkPublished(changed, removed)
	if inv.HasPending() {
		t.Fatal("pending after publish")
	}
}

func TestModulesOwnTheirResources(t *testing.T) {
	inv := NewInventory()
	inv.Reconcile("docker", []resource.Resource{ctr("a", "running")}, time.Now())
	// Another module reconciling an empty set must not remove docker's resources.
	evs := inv.Reconcile("process", nil, time.Now())
	if len(evs) != 0 || inv.Len() != 1 {
		t.Fatalf("cross-module removal: %+v", evs)
	}
}

func TestStableResourceIDs(t *testing.T) {
	a := resource.NewID("host1", resource.TypeContainer, "docker://abc")
	b := resource.NewID("host1", resource.TypeContainer, "docker://abc")
	c := resource.NewID("host2", resource.TypeContainer, "docker://abc")
	if a != b || a == c {
		t.Fatalf("IDs not stable/unique: %s %s %s", a, b, c)
	}
	// Two containers with the same name but different IDs get different identities.
	x := resource.ContainerInfo{ID: "1", Name: "web", Runtime: "docker"}.ToResource("h")
	y := resource.ContainerInfo{ID: "2", Name: "web", Runtime: "docker"}.ToResource("h")
	if x.ID == y.ID {
		t.Fatal("resource identity relies on container name only")
	}
}

type fakeDisc struct {
	mu   sync.Mutex
	name string
	res  []resource.Resource
	err  error
}

func (f *fakeDisc) Name() string { return f.name }
func (f *fakeDisc) Discover(context.Context) ([]resource.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.res, f.err
}

type fakePub struct {
	mu    sync.Mutex
	calls int
	full  int
	fail  bool
}

func (p *fakePub) PublishInventory(_ context.Context, full bool, _ []resource.Resource, _ []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.fail {
		return errors.New("platform down")
	}
	if full {
		p.full++
	}
	return nil
}

func TestManagerKeepsInventoryOnTransientErrorsAndClearsOnUnavailable(t *testing.T) {
	pub := &fakePub{}
	m := NewManager(zap.NewNop(), NewInventory(), pub, Options{})
	d := &fakeDisc{name: "docker", res: []resource.Resource{ctr("a", "running")}}
	_ = m.Register(Module{Discovery: d, Interval: time.Hour, Enabled: true})
	ctx := context.Background()
	m.RunInitial(ctx)
	if m.Inventory().Len() != 1 {
		t.Fatal("initial discovery missing")
	}
	d.err = errors.New("timeout")
	m.RunInitial(ctx)
	if m.Inventory().Len() != 1 {
		t.Fatal("transient error removed resources")
	}
	d.err = collector.ErrUnavailable
	m.RunInitial(ctx)
	if m.Inventory().Len() != 0 {
		t.Fatal("resources of an unavailable technology should be removed")
	}
	// Publishing failure keeps pending state for retry.
	pub.fail = true
	m.PublishNow(ctx)
	if !m.Inventory().HasPending() {
		t.Fatal("pending changes lost after failed publish")
	}
	pub.fail = false
	m.PublishNow(ctx)
	if m.Inventory().HasPending() || pub.full == 0 {
		t.Fatalf("publish did not complete: %+v", pub)
	}
}
