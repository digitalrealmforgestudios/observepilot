// Package otlpforward forwards validated OTLP payloads to the OpenTelemetry
// Collector gateway, which owns batching, retry and export to
// VictoriaMetrics / Loki / Tempo (AGENTS.md §15.2: do not reimplement them).
package otlpforward

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

// Forwarder implements port.TelemetryForwarder over OTLP/HTTP.
type Forwarder struct {
	base   string
	client *http.Client
}

// New creates the forwarder (base e.g. http://otel-collector:4318).
func New(base string, timeout time.Duration) *Forwarder {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Forwarder{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: timeout}}
}

var _ port.TelemetryForwarder = (*Forwarder)(nil)

// Forward implements port.TelemetryForwarder. The organization ID travels in
// X-Scope-OrgID so the collector can route logs to the right Loki tenant
// (headers_setter extension).
func (f *Forwarder) Forward(ctx context.Context, signal, orgID string, body []byte) error {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.base+"/v1/"+signal, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("X-Scope-OrgID", orgID)
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("collector unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return &Error{Status: resp.StatusCode, Message: strings.TrimSpace(string(msg))}
	}
	return nil
}

// Error is a non-2xx collector response; the gateway propagates retryable
// status codes to the agent so it keeps the batch in its persistent queue.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("collector returned %d: %s", e.Status, e.Message) }

// Discard is a forwarder used when no collector is configured (development).
type Discard struct{}

// Forward implements port.TelemetryForwarder.
func (Discard) Forward(context.Context, string, string, []byte) error { return nil }
