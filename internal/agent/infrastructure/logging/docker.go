package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Log drivers whose logs can be read through the Docker Engine API. Other
// drivers are readable only via Docker's dual-logging cache (Engine ≥ 20.10)
// unless the cache is disabled.
var apiReadableDrivers = map[string]bool{"json-file": true, "local": true, "journald": true, "": true}

// DockerLogs tails stdout/stderr of running containers via the Engine API.
// It reacts to inventory events so new containers are picked up immediately.
type DockerLogs struct {
	log     *zap.Logger
	cli     *client.Client
	sink    telemetry.Sink
	hostID  string
	cp      *Checkpoints
	max     int
	tail    int
	maxLine int
	started bool

	mu          sync.Mutex
	tails       map[string]context.CancelFunc
	unsupported map[string]string // container name -> reason
	ctx         context.Context
	cancel      context.CancelFunc
	stop        chan struct{}
	lastErr     error
}

// NewDockerLogs creates the Docker log collector.
func NewDockerLogs(log *zap.Logger, cli *client.Client, sink telemetry.Sink, hostID string, cp *Checkpoints, maxContainers, tailOnStart int) *DockerLogs {
	if maxContainers <= 0 {
		maxContainers = 200
	}
	return &DockerLogs{log: log, cli: cli, sink: sink, hostID: hostID, cp: cp, max: maxContainers, tail: tailOnStart, maxLine: 64 * 1024,
		tails: map[string]context.CancelFunc{}, unsupported: map[string]string{}}
}

// Name implements Collector.
func (d *DockerLogs) Name() string { return "docker_logs" }

// Start implements Collector. Existing containers are attached through
// inventory events replayed by Sync.
func (d *DockerLogs) Start(ctx context.Context) error {
	if _, err := d.cli.Ping(ctx); err != nil {
		return errors.Join(collector.ErrUnavailable, err)
	}
	d.mu.Lock()
	d.ctx, d.cancel = context.WithCancel(context.WithoutCancel(ctx))
	d.stop = make(chan struct{})
	d.started = true
	d.mu.Unlock()
	go d.cp.RunFlusher(d.stop, 5*time.Second)
	return nil
}

// Stop implements Collector.
func (d *DockerLogs) Stop(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.started {
		return nil
	}
	d.started = false
	d.cancel()
	close(d.stop)
	d.tails = map[string]context.CancelFunc{}
	return nil
}

// Health implements Collector.
func (d *DockerLogs) Health(ctx context.Context) error {
	if _, err := d.cli.Ping(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastErr
}

// Sync attaches to all currently running containers (used after start / restart).
func (d *DockerLogs) Sync(containers []resource.Resource) {
	for _, r := range containers {
		d.OnResourceEvent(event.ResourceEvent{Kind: event.Updated, Resource: r})
	}
}

// OnResourceEvent implements event.Listener.
func (d *DockerLogs) OnResourceEvent(ev event.ResourceEvent) {
	r := ev.Resource
	if r.Type != resource.TypeContainer || r.Attributes["container.runtime"] != "docker" {
		return
	}
	id := r.Attributes["container.id"]
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.started {
		return
	}
	running := r.State == resource.StateRunning && ev.Kind != event.Removed
	if cancel, ok := d.tails[id]; ok && !running {
		cancel()
		delete(d.tails, id)
	}
	if ev.Kind == event.Removed {
		d.cp.Delete("docker:" + id)
		delete(d.unsupported, r.Attributes["container.name"])
		return
	}
	if !running {
		return
	}
	if _, ok := d.tails[id]; ok {
		return
	}
	driver := r.Attributes["container.log_driver"]
	if driver == "none" {
		d.unsupported[r.Attributes["container.name"]] = `logging disabled for this container (log driver "none")`
		return
	}
	if !apiReadableDrivers[driver] && r.Attributes["label.observepilot.log.cache_disabled"] == "true" {
		// Never silently report success (AGENTS.md §5.3).
		d.unsupported[r.Attributes["container.name"]] = fmt.Sprintf("log driver %q with dual-logging cache disabled; collect from the driver's destination or journald", driver)
		return
	}
	if len(d.tails) >= d.max {
		d.unsupported[r.Attributes["container.name"]] = fmt.Sprintf("log tail limit (%d containers) reached", d.max)
		return
	}
	delete(d.unsupported, r.Attributes["container.name"])
	ctx, cancel := context.WithCancel(d.ctx)
	d.tails[id] = cancel
	go d.follow(ctx, r)
}

// Capabilities implements CapabilityReporter.
func (d *DockerLogs) Capabilities(context.Context) []collector.Capability {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.started {
		return []collector.Capability{{Name: "docker_logs", Status: contract.CapabilityUnavailable, Detail: "Docker Engine not reachable"}}
	}
	out := []collector.Capability{{Name: "docker_logs", Status: contract.CapabilitySupported, Detail: strconv.Itoa(len(d.tails)) + " containers tailed"}}
	names := make([]string, 0, len(d.unsupported))
	for n := range d.unsupported {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, collector.Capability{Name: "docker_logs:" + n, Status: contract.CapabilityUnsupported, Detail: d.unsupported[n]})
	}
	return out
}

func (d *DockerLogs) follow(ctx context.Context, r resource.Resource) {
	id := r.Attributes["container.id"]
	key := "docker:" + id
	res := map[string]string{
		"observepilot.resource.type": "container",
		"observepilot.resource.id":   r.ID,
		"container.id":               id,
		"container.name":             r.Attributes["container.name"],
		"container.image.name":       r.Attributes["container.image.name"],
		"container.runtime":          "docker",
		"compose.project":            r.Attributes["compose.project"],
		"compose.service":            r.Attributes["compose.service"],
		"service.name":               firstNonEmpty(r.Attributes["compose.service"], r.Attributes["container.name"]),
		"log.source":                 "docker",
	}
	backoff := time.Second
	for ctx.Err() == nil {
		opts := container.LogsOptions{ShowStdout: true, ShowStderr: true, Follow: true, Timestamps: true}
		if since := d.cp.Get(key); since != "" {
			opts.Since = since
		} else if d.tail >= 0 {
			opts.Tail = strconv.Itoa(d.tail)
		}
		err := d.stream(ctx, id, key, r.Attributes["container.tty"] == "true", opts, res)
		if ctx.Err() != nil {
			return
		}
		if err != nil && !errors.Is(err, io.EOF) {
			d.mu.Lock()
			d.lastErr = fmt.Errorf("container %s: %w", res["container.name"], err)
			d.mu.Unlock()
			d.log.Debug("docker log stream ended", zap.String("container", res["container.name"]), zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (d *DockerLogs) stream(ctx context.Context, id, key string, tty bool, opts container.LogsOptions, res map[string]string) error {
	rc, err := d.cli.ContainerLogs(ctx, id, opts)
	if err != nil {
		return err
	}
	defer rc.Close()
	stdout := newLineWriter(func(line string) { d.emit(ctx, key, "stdout", line, res) }, d.maxLine)
	stderr := newLineWriter(func(line string) { d.emit(ctx, key, "stderr", line, res) }, d.maxLine)
	if tty {
		_, err = io.Copy(stdout, rc)
	} else {
		_, err = stdcopy.StdCopy(stdout, stderr, rc)
	}
	stdout.Flush()
	stderr.Flush()
	return err
}

func (d *DockerLogs) emit(ctx context.Context, key, stream, line string, res map[string]string) {
	ts := time.Now()
	body := line
	// With Timestamps=true each line starts with an RFC3339Nano timestamp.
	if i := strings.IndexByte(line, ' '); i > 0 {
		if t, err := time.Parse(time.RFC3339Nano, line[:i]); err == nil {
			ts = t
			body = line[i+1:]
		}
	}
	sev := telemetry.InferSeverity(body, stream)
	d.sink.EmitLogs(ctx, telemetry.LogRecord{
		Time: ts, ObservedTime: time.Now(), Severity: sev, Body: body,
		Attributes: map[string]string{"log.iostream": stream},
		Resource:   res,
	})
	// Since is inclusive at second granularity in older engines; store
	// nanosecond precision to avoid duplicates on newer ones.
	d.cp.Set(key, strconv.FormatFloat(float64(ts.UnixNano()+1)/1e9, 'f', 9, 64))
}

// lineWriter splits a byte stream into lines.
type lineWriter struct {
	buf []byte
	fn  func(string)
	max int
}

func newLineWriter(fn func(string), max int) *lineWriter { return &lineWriter{fn: fn, max: max} }

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := indexByte(w.buf, '\n')
		if i < 0 {
			if len(w.buf) > w.max {
				w.fn(string(w.buf[:w.max]))
				w.buf = w.buf[w.max:]
				continue
			}
			return len(p), nil
		}
		line := strings.TrimRight(string(w.buf[:i]), "\r")
		w.buf = w.buf[i+1:]
		if line != "" {
			w.fn(line)
		}
	}
}

// Flush emits any remaining partial line.
func (w *lineWriter) Flush() {
	if len(w.buf) > 0 {
		w.fn(string(w.buf))
		w.buf = nil
	}
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
