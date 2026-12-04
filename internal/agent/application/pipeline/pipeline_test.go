package pipeline_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/buffer"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/otel"
)

type flakyExporter struct {
	down     atomic.Bool
	mu       sync.Mutex
	received int
	attempts atomic.Int64
}

func (f *flakyExporter) Export(_ context.Context, _ pipeline.Signal, _ []byte) error {
	f.attempts.Add(1)
	if f.down.Load() {
		return errors.New("connection refused")
	}
	f.mu.Lock()
	f.received++
	f.mu.Unlock()
	return nil
}

func (f *flakyExporter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

func newPipeline(t *testing.T, exp pipeline.Exporter, q pipeline.Queue) *pipeline.Pipeline {
	t.Helper()
	return pipeline.New(zap.NewNop(), pipeline.Options{BatchSize: 10, FlushInterval: 20 * time.Millisecond, MaxMemoryItems: 1000, MaxBackoff: 50 * time.Millisecond},
		pipeline.NewEnricher(map[string]string{"host.id": "h1"}), nil, &otel.Encoder{Version: "test"}, q, exp)
}

// Acceptance (Phase 2): telemetry survives a temporary network failure
// within the configured buffer limits.
func TestTelemetrySurvivesNetworkFailure(t *testing.T) {
	q, err := buffer.Open(buffer.Options{Path: filepath.Join(t.TempDir(), "q.db"), MaxBytes: 8 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	exp := &flakyExporter{}
	exp.down.Store(true)
	p := newPipeline(t, exp, q)
	ctx, cancel := context.WithCancel(context.Background())
	p.Start(ctx)

	for i := 0; i < 50; i++ {
		p.EmitMetrics(ctx, telemetry.NewGauge("system.cpu.utilization", "1", float64(i), nil))
	}
	deadline := time.Now().Add(3 * time.Second)
	for q.Stats().Items < 5 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if q.Stats().Items < 5 {
		t.Fatalf("expected batches to be buffered while offline, got %d", q.Stats().Items)
	}
	if exp.attempts.Load() == 0 {
		t.Fatal("exporter was never attempted")
	}
	exp.down.Store(false) // network recovers
	p.Wake()
	deadline = time.Now().Add(5 * time.Second)
	for q.Stats().Items > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	p.Stop()
	if q.Stats().Items != 0 {
		t.Fatalf("queue not drained after recovery: %d items", q.Stats().Items)
	}
	if exp.count() < 5 {
		t.Fatalf("exporter received %d batches, want >= 5", exp.count())
	}
	if st := p.Stats(); st.ExportRetries == 0 {
		t.Fatalf("expected export retries to be counted, got %+v", st)
	}
}

func TestMemoryBufferIsBounded(t *testing.T) {
	q, _ := buffer.Open(buffer.Options{Path: filepath.Join(t.TempDir(), "q.db"), MaxBytes: 8 << 20})
	defer q.Close()
	exp := &flakyExporter{}
	p := pipeline.New(zap.NewNop(), pipeline.Options{BatchSize: 10, FlushInterval: time.Hour, MaxMemoryItems: 20},
		pipeline.NewEnricher(nil), nil, &otel.Encoder{}, q, exp)
	// Not started: nothing drains the staging buffer.
	for i := 0; i < 100; i++ {
		p.EmitMetrics(context.Background(), telemetry.NewGauge("m", "1", 1, nil))
	}
	st := p.Stats()
	if st.Pending > 20 || st.DroppedMemory == 0 {
		t.Fatalf("memory buffer not bounded: %+v", st)
	}
}

func TestRedaction(t *testing.T) {
	r, err := pipeline.NewRedactionProcessor(nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"login password=hunter2 ok":             "password=***",
		`{"token":"abc123"}`:                    `"token":"***`,
		"Authorization: Bearer eyJhbGciOi.xyz":  "Bearer ***",
		"dsn postgres://app:s3cret@db:5432/app": "postgres://app:***@db",
		"key AKIAABCDEFGHIJKLMNOP used":         "***REDACTED***",
	}
	for in, want := range cases {
		got := r.Redact(in)
		if !strings.Contains(got, want) {
			t.Errorf("Redact(%q) = %q, want to contain %q", in, got, want)
		}
		if strings.Contains(got, "hunter2") || strings.Contains(got, "s3cret") || strings.Contains(got, "abc123") {
			t.Errorf("secret leaked: %q", got)
		}
	}
}

func TestFilterProcessor(t *testing.T) {
	f, err := pipeline.NewFilterProcessor(nil, []string{`^process\.`})
	if err != nil {
		t.Fatal(err)
	}
	out := f.ProcessMetrics([]telemetry.Metric{{Name: "process.cpu.utilization"}, {Name: "system.cpu.utilization"}})
	if len(out) != 1 || out[0].Name != "system.cpu.utilization" {
		t.Fatalf("unexpected filter result %+v", out)
	}
}

func TestEnricherAttachesGlobalAttributes(t *testing.T) {
	e := pipeline.NewEnricher(map[string]string{"host.id": "h1"})
	e.Set(map[string]string{pipeline.AttrOrganizationID: "org1"})
	ms := []telemetry.Metric{{Name: "x", Resource: map[string]string{"container.id": "c1"}}}
	e.EnrichMetrics(ms)
	r := ms[0].Resource
	if r["host.id"] != "h1" || r[pipeline.AttrOrganizationID] != "org1" || r["container.id"] != "c1" {
		t.Fatalf("unexpected resource attrs %v", r)
	}
}
