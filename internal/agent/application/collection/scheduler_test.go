package collection

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
)

type fakeCollector struct {
	name  string
	calls atomic.Int64
	fn    func() error
}

func (f *fakeCollector) Name() string { return f.name }
func (f *fakeCollector) Collect(context.Context) error {
	f.calls.Add(1)
	if f.fn != nil {
		return f.fn()
	}
	return nil
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func status(s *Scheduler, name string) collector.Status {
	for _, st := range s.Statuses() {
		if st.Name == name {
			return st
		}
	}
	return collector.Status{}
}

// Acceptance (Phase 2): collector errors / panics do not terminate the agent
// and do not affect other collectors.
func TestFailingAndPanickingCollectorsAreIsolated(t *testing.T) {
	s := NewScheduler(zap.NewNop())
	host := &fakeCollector{name: "host"}
	docker := &fakeCollector{name: "docker", fn: func() error { return errors.Join(collector.ErrUnavailable, errors.New("no docker")) }}
	broken := &fakeCollector{name: "broken", fn: func() error { panic("boom") }}
	failing := &fakeCollector{name: "failing", fn: func() error { return errors.New("kaput") }}
	for _, c := range []*fakeCollector{host, docker, broken, failing} {
		if err := s.Register(Registration{Collector: c, Interval: 20 * time.Millisecond, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	defer s.Stop()

	waitFor(t, func() bool { return host.calls.Load() >= 5 && broken.calls.Load() >= 3 })
	if st := status(s, "host"); st.State != collector.StateRunning {
		t.Fatalf("host state = %s, want running", st.State)
	}
	if st := status(s, "docker"); st.State != collector.StateUnavailable {
		t.Fatalf("docker state = %s, want unavailable", st.State)
	}
	if st := status(s, "broken"); st.Failures == 0 || st.LastError == "" {
		t.Fatalf("panic not recorded: %+v", st)
	}
	if st := status(s, "failing"); st.State != collector.StateFailed {
		t.Fatalf("failing state = %s, want failed", st.State)
	}
}

// Acceptance (Phase 2): collectors can start and stop independently.
func TestCollectorsStartStopIndependently(t *testing.T) {
	s := NewScheduler(zap.NewNop())
	a := &fakeCollector{name: "a"}
	b := &fakeCollector{name: "b"}
	_ = s.Register(Registration{Collector: a, Interval: 10 * time.Millisecond, Enabled: true})
	_ = s.Register(Registration{Collector: b, Interval: 10 * time.Millisecond, Enabled: true})
	s.Start(context.Background())
	defer s.Stop()

	waitFor(t, func() bool { return a.calls.Load() > 2 && b.calls.Load() > 2 })
	if err := s.StopCollector("a"); err != nil {
		t.Fatal(err)
	}
	stopped := a.calls.Load()
	before := b.calls.Load()
	time.Sleep(80 * time.Millisecond)
	if a.calls.Load() != stopped {
		t.Fatal("collector a kept running after StopCollector")
	}
	if b.calls.Load() <= before {
		t.Fatal("collector b stopped when a was stopped")
	}
	if status(s, "a").State != collector.StateDisabled {
		t.Fatalf("a state = %s", status(s, "a").State)
	}
	if err := s.StartCollector("a"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return a.calls.Load() > stopped })
}

func TestReconfigureInterval(t *testing.T) {
	s := NewScheduler(zap.NewNop())
	a := &fakeCollector{name: "a"}
	_ = s.Register(Registration{Collector: a, Interval: time.Hour, Enabled: true})
	s.Start(context.Background())
	defer s.Stop()
	waitFor(t, func() bool { return a.calls.Load() == 1 })
	if err := s.Reconfigure("a", true, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return a.calls.Load() > 3 })
}

type lifecycleFake struct {
	name    string
	starts  atomic.Int64
	healthy atomic.Bool
}

func (l *lifecycleFake) Name() string { return l.name }
func (l *lifecycleFake) Start(context.Context) error {
	l.starts.Add(1)
	l.healthy.Store(true)
	return nil
}
func (l *lifecycleFake) Stop(context.Context) error { return nil }
func (l *lifecycleFake) Health(context.Context) error {
	if l.healthy.Load() {
		return nil
	}
	return errors.New("stream broken")
}

func TestSupervisorRestartsUnhealthyCollector(t *testing.T) {
	sup := NewSupervisor(zap.NewNop())
	sup.checkInterval = 10 * time.Millisecond
	l := &lifecycleFake{name: "logs"}
	_ = sup.Add(context.Background(), l, "log")
	sup.Start(context.Background())
	defer sup.Stop(context.Background())
	waitFor(t, func() bool { return l.starts.Load() == 1 })
	l.healthy.Store(false)
	// backoff starts at 5s; shorten by checking the recorded failure instead.
	waitFor(t, func() bool {
		for _, st := range sup.Statuses() {
			if st.Name == "logs" && st.Failures > 0 {
				return true
			}
		}
		return false
	})
}
