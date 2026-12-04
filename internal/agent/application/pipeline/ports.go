// Package pipeline implements the agent telemetry pipeline:
// collectors → enrichment → processors → batching → persistent queue → exporter
// (AGENTS.md §10).
package pipeline

import (
	"context"
	"errors"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Signal identifies a telemetry signal type.
type Signal byte

// Signals.
const (
	SignalMetrics Signal = 'm'
	SignalLogs    Signal = 'l'
	SignalTraces  Signal = 't'
)

func (s Signal) String() string {
	switch s {
	case SignalMetrics:
		return "metrics"
	case SignalLogs:
		return "logs"
	case SignalTraces:
		return "traces"
	}
	return "unknown"
}

// QueueItem is a persisted, encoded batch.
type QueueItem struct {
	ID      uint64
	Signal  Signal
	Payload []byte
	Created time.Time
}

// QueueStats exposes queue metrics.
type QueueStats struct {
	Items    int64
	Bytes    int64
	MaxBytes int64
	Dropped  int64 // items evicted because the queue was full or expired
}

// Queue is a durable, bounded FIFO queue (port implemented by the buffer adapter).
type Queue interface {
	Enqueue(ctx context.Context, sig Signal, payload []byte) error
	Peek(ctx context.Context, max int) ([]QueueItem, error)
	Ack(ids ...uint64) error
	Stats() QueueStats
	Close() error
}

// Encoder converts domain telemetry into the wire format (OTLP protobuf).
type Encoder interface {
	EncodeMetrics(metrics []telemetry.Metric) ([]byte, error)
	EncodeLogs(logs []telemetry.LogRecord) ([]byte, error)
}

// Exporter sends an encoded payload to the ingestion endpoint.
type Exporter interface {
	Export(ctx context.Context, sig Signal, payload []byte) error
}

// ErrPermanent marks an export error that must not be retried (e.g. HTTP 400).
var ErrPermanent = errors.New("permanent export error")

// ErrNotReady marks an exporter that cannot send yet (e.g. not enrolled).
var ErrNotReady = errors.New("exporter not ready")
