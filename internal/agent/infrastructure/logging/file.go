package logging

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Format of a tailed log file.
type Format string

// Supported formats.
const (
	FormatPlain      Format = "plain"
	FormatCRI        Format = "cri"         // containerd / CRI-O: "<ts> <stream> <P|F> <msg>"
	FormatDockerJSON Format = "docker-json" // {"log":"…","stream":"stdout","time":"…"}
)

// FileSource is a set of files matched by a glob.
type FileSource struct {
	Glob   string
	Format Format
	// Attributes returns resource attributes for a concrete path (e.g. pod
	// metadata parsed from the Kubernetes log path). May be nil.
	Attributes func(path string) map[string]string
	Static     map[string]string
}

// FileTailer tails files matched by globs with rotation handling and
// persisted offsets.
type FileTailer struct {
	name     string
	log      *zap.Logger
	sink     telemetry.Sink
	sources  []FileSource
	cp       *Checkpoints
	maxFiles int
	poll     time.Duration
	maxLine  int

	mu      sync.Mutex
	files   map[string]*tailedFile
	cancel  context.CancelFunc
	stop    chan struct{}
	wg      sync.WaitGroup
	lastErr error
	skipped int
}

type tailedFile struct {
	path    string
	src     *FileSource
	attrs   map[string]string
	partial strings.Builder
	f       *os.File
	id      string
	offset  int64
}

// NewFileTailer creates a tailer.
func NewFileTailer(name string, log *zap.Logger, sink telemetry.Sink, cp *Checkpoints, sources []FileSource, maxFiles int) *FileTailer {
	if maxFiles <= 0 {
		maxFiles = 500
	}
	return &FileTailer{name: name, log: log, sink: sink, sources: sources, cp: cp, maxFiles: maxFiles, poll: time.Second, maxLine: 64 * 1024, files: map[string]*tailedFile{}}
}

// Name implements Collector.
func (t *FileTailer) Name() string { return t.name }

// Start implements Collector.
func (t *FileTailer) Start(ctx context.Context) error {
	if len(t.sources) == 0 {
		return collector.ErrUnavailable
	}
	ctx, t.cancel = context.WithCancel(context.WithoutCancel(ctx))
	t.stop = make(chan struct{})
	t.wg.Add(2)
	go func() { defer t.wg.Done(); t.cp.RunFlusher(t.stop, 5*time.Second) }()
	go func() { defer t.wg.Done(); t.loop(ctx) }()
	return nil
}

// Stop implements Collector.
func (t *FileTailer) Stop(context.Context) error {
	if t.cancel == nil {
		return nil
	}
	t.cancel()
	close(t.stop)
	t.wg.Wait()
	t.mu.Lock()
	for p, f := range t.files {
		if f.f != nil {
			_ = f.f.Close()
		}
		delete(t.files, p)
	}
	t.mu.Unlock()
	t.cancel = nil
	return nil
}

// Health implements Collector.
func (t *FileTailer) Health(context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastErr
}

// Capabilities implements CapabilityReporter.
func (t *FileTailer) Capabilities(context.Context) []collector.Capability {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := collector.Capability{Name: t.name, Status: contract.CapabilitySupported, Detail: fmt.Sprintf("%d files tailed", len(t.files))}
	if t.lastErr != nil {
		c.Status, c.Detail = contract.CapabilityPermissionDenied, t.lastErr.Error()
	}
	if t.skipped > 0 {
		c.Detail += fmt.Sprintf(", %d files skipped (limit %d)", t.skipped, t.maxFiles)
	}
	return []collector.Capability{c}
}

func (t *FileTailer) loop(ctx context.Context) {
	rescan := time.NewTicker(10 * time.Second)
	defer rescan.Stop()
	poll := time.NewTicker(t.poll)
	defer poll.Stop()
	t.rescan()
	for {
		select {
		case <-ctx.Done():
			return
		case <-rescan.C:
			t.rescan()
		case <-poll.C:
			t.readAll(ctx)
		}
	}
}

func (t *FileTailer) rescan() {
	seen := map[string]bool{}
	var permErr error
	skipped := 0
	for i := range t.sources {
		src := &t.sources[i]
		matches, err := filepath.Glob(src.Glob)
		if err != nil {
			continue
		}
		for _, p := range matches {
			if fi, err := os.Stat(p); err != nil || fi.IsDir() {
				if err != nil && errors.Is(err, os.ErrPermission) {
					permErr = err
				}
				continue
			}
			seen[p] = true
			t.mu.Lock()
			_, ok := t.files[p]
			n := len(t.files)
			t.mu.Unlock()
			if ok {
				continue
			}
			if n >= t.maxFiles {
				skipped++
				continue
			}
			tf := &tailedFile{path: p, src: src, attrs: map[string]string{}}
			for k, v := range src.Static {
				tf.attrs[k] = v
			}
			if src.Attributes != nil {
				for k, v := range src.Attributes(p) {
					tf.attrs[k] = v
				}
			}
			tf.attrs["log.file.path"] = p
			t.mu.Lock()
			t.files[p] = tf
			t.mu.Unlock()
		}
	}
	t.mu.Lock()
	for p, f := range t.files {
		if !seen[p] {
			if f.f != nil {
				_ = f.f.Close()
			}
			delete(t.files, p)
			t.cp.Delete("file:" + p)
		}
	}
	t.lastErr = permErr
	t.skipped = skipped
	t.mu.Unlock()
}

func (t *FileTailer) readAll(ctx context.Context) {
	t.mu.Lock()
	files := make([]*tailedFile, 0, len(t.files))
	for _, f := range t.files {
		files = append(files, f)
	}
	t.mu.Unlock()
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		if err := t.readFile(ctx, f); err != nil && errors.Is(err, os.ErrPermission) {
			t.mu.Lock()
			t.lastErr = fmt.Errorf("cannot read %s: %w", f.path, err)
			t.mu.Unlock()
		}
	}
}

func (t *FileTailer) readFile(ctx context.Context, tf *tailedFile) error {
	fi, err := os.Stat(tf.path)
	if err != nil {
		return err
	}
	id := fileID(fi)
	if tf.f == nil {
		f, err := os.Open(tf.path)
		if err != nil {
			return err
		}
		tf.f, tf.id = f, id
		// Resume from checkpoint when the file identity matches.
		if cp := t.cp.Get("file:" + tf.path); cp != "" {
			parts := strings.SplitN(cp, "@", 2)
			if len(parts) == 2 && parts[0] == id {
				if off, err := strconv.ParseInt(parts[1], 10, 64); err == nil && off <= fi.Size() {
					tf.offset = off
				}
			}
		} else if fi.Size() > 1<<20 {
			// First time we see a large file: start near the end to avoid flooding.
			tf.offset = fi.Size() - 64*1024
		}
	}
	// Rotation: new inode or truncation.
	if (id != "" && id != tf.id) || fi.Size() < tf.offset {
		_ = tf.f.Close()
		f, err := os.Open(tf.path)
		if err != nil {
			return err
		}
		tf.f, tf.id, tf.offset = f, id, 0
	}
	if fi.Size() == tf.offset {
		return nil
	}
	if _, err := tf.f.Seek(tf.offset, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(tf.f, 64*1024)
	var batch []telemetry.LogRecord
	for {
		line, err := r.ReadString('\n')
		if len(line) > 0 && strings.HasSuffix(line, "\n") {
			tf.offset += int64(len(line))
			if rec, ok := t.parse(tf, strings.TrimRight(line, "\r\n")); ok {
				batch = append(batch, rec)
			}
			if len(batch) >= 500 {
				t.sink.EmitLogs(ctx, batch...)
				batch = nil
			}
		}
		if err != nil {
			break // partial trailing line is re-read on the next poll
		}
	}
	if len(batch) > 0 {
		t.sink.EmitLogs(ctx, batch...)
	}
	t.cp.Set("file:"+tf.path, tf.id+"@"+strconv.FormatInt(tf.offset, 10))
	return nil
}

func (t *FileTailer) parse(tf *tailedFile, line string) (telemetry.LogRecord, bool) {
	if len(line) > t.maxLine {
		line = line[:t.maxLine]
	}
	rec := telemetry.LogRecord{Time: time.Now(), ObservedTime: time.Now(), Resource: tf.attrs, Attributes: map[string]string{}}
	stream := ""
	switch tf.src.Format {
	case FormatCRI:
		// 2024-01-02T15:04:05.999999999Z stdout F message
		parts := strings.SplitN(line, " ", 4)
		if len(parts) < 4 {
			return rec, false
		}
		if ts, err := time.Parse(time.RFC3339Nano, parts[0]); err == nil {
			rec.Time = ts
		}
		stream = parts[1]
		if parts[2] == "P" { // partial line: accumulate
			tf.partial.WriteString(parts[3])
			return rec, false
		}
		if tf.partial.Len() > 0 {
			tf.partial.WriteString(parts[3])
			rec.Body = tf.partial.String()
			tf.partial.Reset()
		} else {
			rec.Body = parts[3]
		}
	case FormatDockerJSON:
		var j struct {
			Log    string `json:"log"`
			Stream string `json:"stream"`
			Time   string `json:"time"`
		}
		if err := json.Unmarshal([]byte(line), &j); err != nil {
			rec.Body = line
			break
		}
		rec.Body = strings.TrimRight(j.Log, "\n")
		stream = j.Stream
		if ts, err := time.Parse(time.RFC3339Nano, j.Time); err == nil {
			rec.Time = ts
		}
	default:
		rec.Body = line
	}
	if rec.Body == "" {
		return rec, false
	}
	if stream != "" {
		rec.Attributes["log.iostream"] = stream
	}
	rec.Severity = telemetry.InferSeverity(rec.Body, stream)
	return rec, true
}
