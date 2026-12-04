package logging

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Journald follows the systemd journal through `journalctl -o json -f`.
// It is used for host services and for Docker containers configured with
// the journald log driver (AGENTS.md §5.3 alternative strategy).
type Journald struct {
	log   *zap.Logger
	sink  telemetry.Sink
	cp    *Checkpoints
	units []string

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	lastErr error
}

// NewJournald creates the journald collector.
func NewJournald(log *zap.Logger, sink telemetry.Sink, cp *Checkpoints, units []string) *Journald {
	return &Journald{log: log, sink: sink, cp: cp, units: units}
}

// Name implements Collector.
func (j *Journald) Name() string { return "journald" }

// Start implements Collector.
func (j *Journald) Start(ctx context.Context) error {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return collector.ErrUnavailable
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j.mu.Lock()
	j.cancel, j.done, j.lastErr = cancel, make(chan struct{}), nil
	j.mu.Unlock()
	go j.run(ctx)
	return nil
}

// Stop implements Collector.
func (j *Journald) Stop(context.Context) error {
	j.mu.Lock()
	cancel, done := j.cancel, j.done
	j.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	return j.cp.Flush()
}

// Health implements Collector.
func (j *Journald) Health(context.Context) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.lastErr
}

func (j *Journald) run(ctx context.Context) {
	defer close(j.done)
	args := []string{"-o", "json", "-f", "--no-pager"}
	if cur := j.cp.Get("journald:cursor"); cur != "" {
		args = append(args, "--after-cursor", cur)
	} else {
		args = append(args, "-n", "100")
	}
	for _, u := range j.units {
		args = append(args, "-u", u)
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		j.setErr(err)
		return
	}
	if err := cmd.Start(); err != nil {
		j.setErr(err)
		return
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	last := time.Now()
	for sc.Scan() {
		var e map[string]any
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			continue
		}
		rec := telemetry.LogRecord{ObservedTime: time.Now(), Attributes: map[string]string{}, Resource: map[string]string{"log.source": "journald"}}
		rec.Body = str(e["MESSAGE"])
		if us, err := strconv.ParseInt(str(e["__REALTIME_TIMESTAMP"]), 10, 64); err == nil {
			rec.Time = time.UnixMicro(us)
		}
		if unit := str(e["_SYSTEMD_UNIT"]); unit != "" {
			rec.Resource["service.name"] = unit
			rec.Resource["systemd.unit"] = unit
		}
		if cid := str(e["CONTAINER_ID_FULL"]); cid != "" {
			rec.Resource["container.id"] = cid
			rec.Resource["container.name"] = str(e["CONTAINER_NAME"])
			rec.Resource["observepilot.resource.type"] = "container"
		}
		rec.Attributes["syslog.identifier"] = str(e["SYSLOG_IDENTIFIER"])
		rec.Attributes["process.pid"] = str(e["_PID"])
		rec.Severity = priority(str(e["PRIORITY"]))
		if rec.Body != "" {
			j.sink.EmitLogs(ctx, rec)
		}
		j.cp.Set("journald:cursor", str(e["__CURSOR"]))
		if time.Since(last) > 5*time.Second {
			_ = j.cp.Flush()
			last = time.Now()
		}
	}
	err = cmd.Wait()
	if ctx.Err() == nil {
		if err == nil {
			err = errors.New("journalctl exited")
		}
		j.setErr(err)
	}
}

func (j *Journald) setErr(err error) {
	j.mu.Lock()
	j.lastErr = err
	j.mu.Unlock()
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// priority maps syslog priorities to OTel severities.
func priority(p string) telemetry.Severity {
	switch p {
	case "0", "1", "2":
		return telemetry.SeverityFatal
	case "3":
		return telemetry.SeverityError
	case "4":
		return telemetry.SeverityWarn
	case "5", "6":
		return telemetry.SeverityInfo
	case "7":
		return telemetry.SeverityDebug
	}
	return telemetry.SeverityInfo
}
