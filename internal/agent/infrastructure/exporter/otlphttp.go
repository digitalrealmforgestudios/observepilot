// Package exporter implements the OTLP/HTTP (protobuf) exporter used by the
// agent to ship telemetry to the platform ingestion gateway.
package exporter

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Target describes where and how to send telemetry.
type Target struct {
	BaseURL    string // e.g. https://ingest.example.com (paths /v1/metrics, /v1/logs are appended)
	AgentID    string
	Credential string
}

// OTLPHTTP is a pipeline.Exporter for OTLP over HTTP with protobuf encoding.
type OTLPHTTP struct {
	client      *http.Client
	compression string
	userAgent   string

	mu     sync.RWMutex
	target Target
}

// NewOTLPHTTP creates an exporter. The target is set once the agent is enrolled.
func NewOTLPHTTP(client *http.Client, compression, userAgent string) *OTLPHTTP {
	return &OTLPHTTP{client: client, compression: compression, userAgent: userAgent}
}

// SetTarget updates the destination and credentials (e.g. after rotation).
func (e *OTLPHTTP) SetTarget(t Target) {
	e.mu.Lock()
	e.target = t
	e.mu.Unlock()
}

// Export implements pipeline.Exporter.
func (e *OTLPHTTP) Export(ctx context.Context, sig pipeline.Signal, payload []byte) error {
	e.mu.RLock()
	t := e.target
	e.mu.RUnlock()
	if t.BaseURL == "" || t.Credential == "" {
		return pipeline.ErrNotReady
	}
	var path string
	switch sig {
	case pipeline.SignalMetrics:
		path = "/v1/metrics"
	case pipeline.SignalLogs:
		path = "/v1/logs"
	case pipeline.SignalTraces:
		path = "/v1/traces"
	default:
		return fmt.Errorf("%w: unknown signal %q", pipeline.ErrPermanent, sig)
	}

	body := payload
	encoding := ""
	if strings.EqualFold(e.compression, "gzip") {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(payload); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}
		body = buf.Bytes()
		encoding = "gzip"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", pipeline.ErrPermanent, err)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	req.Header.Set("User-Agent", e.userAgent)
	req.Header.Set(contract.HeaderAuthorization, "Bearer "+t.Credential)
	req.Header.Set(contract.HeaderAgentID, t.AgentID)

	resp, err := e.client.Do(req)
	if err != nil {
		return err // network errors are retryable
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode == http.StatusRequestTimeout,
		resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden,
		resp.StatusCode >= 500:
		// 401/403 are retried: the credential may be rotated or the agent re-enrolled.
		return fmt.Errorf("ingest returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	default:
		return fmt.Errorf("%w: ingest returned %d: %s", pipeline.ErrPermanent, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
}

var _ pipeline.Exporter = (*OTLPHTTP)(nil)
