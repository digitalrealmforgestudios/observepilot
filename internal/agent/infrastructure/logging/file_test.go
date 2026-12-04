package logging

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

type memSink struct {
	mu   sync.Mutex
	logs []telemetry.LogRecord
}

func (m *memSink) EmitMetrics(context.Context, ...telemetry.Metric) {}
func (m *memSink) EmitLogs(_ context.Context, ls ...telemetry.LogRecord) {
	m.mu.Lock()
	m.logs = append(m.logs, ls...)
	m.mu.Unlock()
}
func (m *memSink) bodies() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.logs))
	for i, l := range m.logs {
		out[i] = l.Body
	}
	return out
}

func TestCRIParsingWithPartialLines(t *testing.T) {
	ft := &FileTailer{maxLine: 1024}
	tf := &tailedFile{src: &FileSource{Format: FormatCRI}, attrs: map[string]string{}}
	if _, ok := ft.parse(tf, "2024-01-02T15:04:05.000000001Z stdout P hello "); ok {
		t.Fatal("partial line should not be emitted")
	}
	rec, ok := ft.parse(tf, "2024-01-02T15:04:05.000000002Z stdout F world")
	if !ok || rec.Body != "hello world" || rec.Attributes["log.iostream"] != "stdout" {
		t.Fatalf("unexpected record %+v ok=%v", rec, ok)
	}
	rec, ok = ft.parse(tf, "2024-01-02T15:04:05Z stderr F ERROR failed to connect")
	if !ok || rec.Severity != telemetry.SeverityError {
		t.Fatalf("severity not inferred: %+v", rec)
	}
}

func TestTailerFollowsAppendsAndRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sink := &memSink{}
	cp := OpenCheckpoints(filepath.Join(dir, "cp.json"))
	ft := NewFileTailer("test", zap.NewNop(), sink, cp, []FileSource{{Glob: filepath.Join(dir, "*.log"), Format: FormatPlain}}, 10)
	ft.rescan()
	ctx := context.Background()
	ft.readAll(ctx)
	if got := sink.bodies(); len(got) != 2 {
		t.Fatalf("initial read = %v", got)
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("three\npartial")
	_ = f.Close()
	ft.readAll(ctx)
	if got := sink.bodies(); len(got) != 3 || got[2] != "three" {
		t.Fatalf("append read = %v", got)
	}
	// Rotate: move file away and create a new one.
	_ = os.Rename(path, path+".1")
	time.Sleep(10 * time.Millisecond)
	_ = os.WriteFile(path, []byte("after-rotation\n"), 0o644)
	ft.readAll(ctx)
	got := sink.bodies()
	if got[len(got)-1] != "after-rotation" {
		t.Fatalf("rotation not handled: %v", got)
	}
	_ = ft.Stop(ctx)
}

func TestDockerLogsReportsUnsupportedDrivers(t *testing.T) {
	dl := NewDockerLogs(zap.NewNop(), nil, &memSink{}, "h", OpenCheckpoints(filepath.Join(t.TempDir(), "cp")), 10, 0)
	dl.started = true
	dl.ctx, dl.cancel = context.WithCancel(context.Background())
	defer dl.cancel()
	mk := func(name, driver, cacheDisabled string) resource.Resource {
		r := resource.ContainerInfo{ID: name, Name: name, Runtime: "docker", State: "running", LogDriver: driver,
			Labels: map[string]string{"observepilot.log.cache_disabled": cacheDisabled}}.ToResource("h")
		return r
	}
	dl.OnResourceEvent(event.ResourceEvent{Kind: event.Added, Resource: mk("syslogged", "syslog", "true")})
	dl.OnResourceEvent(event.ResourceEvent{Kind: event.Added, Resource: mk("silent", "none", "")})
	caps := dl.Capabilities(context.Background())
	found := map[string]string{}
	for _, c := range caps {
		found[c.Name] = c.Status
	}
	if found["docker_logs:syslogged"] != "unsupported" || found["docker_logs:silent"] != "unsupported" {
		t.Fatalf("unsupported drivers not reported: %+v", caps)
	}
	if len(dl.tails) != 0 {
		t.Fatal("tail started for unsupported driver")
	}
}
