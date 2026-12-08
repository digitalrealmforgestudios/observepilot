package pipeline

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Options configure the pipeline.
type Options struct {
	BatchSize      int           // max items per encoded batch
	FlushInterval  time.Duration // max time an item waits in memory
	MaxMemoryItems int           // bound of the in-memory staging buffer
	ExportTimeout  time.Duration
	MaxBackoff     time.Duration
	SendBatch      int // queue items per send loop iteration
}

// Stats is the pipeline self-monitoring snapshot.
type Stats struct {
	Queue         QueueStats
	DroppedMemory int64 // items dropped because the in-memory buffer was full
	DroppedExport int64 // batches dropped due to permanent export errors
	EncodeErrors  int64
	Exported      int64
	ExportRetries int64
	LastExport    time.Time
	LastError     string
	Pending       int
}

// Pipeline is the telemetry.Sink used by all collectors. Emit calls never
// block on the network: data is staged in a bounded memory buffer, flushed
// in batches into the persistent queue and sent asynchronously.
type Pipeline struct {
	log        *zap.Logger
	opts       Options
	enricher   *Enricher
	processors []Processor
	encoder    Encoder
	queue      Queue
	exporter   Exporter

	mu      sync.Mutex
	metrics []telemetry.Metric
	logs    []telemetry.LogRecord
	nItems  int // points + log records currently staged

	flushCh chan struct{}
	wakeCh  chan struct{}
	wg      sync.WaitGroup
	cancel  context.CancelFunc

	droppedMemory atomic.Int64
	droppedExport atomic.Int64
	encodeErrors  atomic.Int64
	exported      atomic.Int64
	retries       atomic.Int64
	lastExport    atomic.Int64
	lastErr       atomic.Value
}

// New creates a pipeline.
func New(log *zap.Logger, opts Options, enricher *Enricher, processors []Processor, enc Encoder, q Queue, exp Exporter) *Pipeline {
	if opts.BatchSize <= 0 {
		opts.BatchSize = 500
	}
	if opts.FlushInterval <= 0 {
		opts.FlushInterval = 10 * time.Second
	}
	if opts.MaxMemoryItems < opts.BatchSize {
		opts.MaxMemoryItems = opts.BatchSize * 10
	}
	if opts.ExportTimeout <= 0 {
		opts.ExportTimeout = 30 * time.Second
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = 5 * time.Minute
	}
	if opts.SendBatch <= 0 {
		opts.SendBatch = 16
	}
	p := &Pipeline{log: log, opts: opts, enricher: enricher, processors: processors, encoder: enc, queue: q, exporter: exp,
		flushCh: make(chan struct{}, 1), wakeCh: make(chan struct{}, 1)}
	p.lastErr.Store("")
	return p
}

// EmitMetrics implements telemetry.Sink.
func (p *Pipeline) EmitMetrics(_ context.Context, ms ...telemetry.Metric) {
	if len(ms) == 0 {
		return
	}
	p.enricher.EnrichMetrics(ms)
	for _, pr := range p.processors {
		ms = pr.ProcessMetrics(ms)
	}
	n := 0
	for _, m := range ms {
		n += len(m.Points)
	}
	p.mu.Lock()
	if p.nItems+n > p.opts.MaxMemoryItems {
		p.mu.Unlock()
		p.droppedMemory.Add(int64(n))
		p.signalFlush()
		return
	}
	p.metrics = append(p.metrics, ms...)
	p.nItems += n
	full := p.nItems >= p.opts.BatchSize
	p.mu.Unlock()
	if full {
		p.signalFlush()
	}
}

// EmitLogs implements telemetry.Sink.
func (p *Pipeline) EmitLogs(_ context.Context, ls ...telemetry.LogRecord) {
	if len(ls) == 0 {
		return
	}
	p.enricher.EnrichLogs(ls)
	for _, pr := range p.processors {
		ls = pr.ProcessLogs(ls)
	}
	p.mu.Lock()
	if p.nItems+len(ls) > p.opts.MaxMemoryItems {
		p.mu.Unlock()
		p.droppedMemory.Add(int64(len(ls)))
		p.signalFlush()
		return
	}
	p.logs = append(p.logs, ls...)
	p.nItems += len(ls)
	full := p.nItems >= p.opts.BatchSize
	p.mu.Unlock()
	if full {
		p.signalFlush()
	}
}

// Start launches the flush and send loops.
func (p *Pipeline) Start(ctx context.Context) {
	ctx, p.cancel = context.WithCancel(ctx)
	p.wg.Add(2)
	go p.flushLoop(ctx)
	go p.sendLoop(ctx)
}

// Stop flushes staged data into the persistent queue and stops the loops.
// Unsent data remains in the queue and is delivered after restart.
func (p *Pipeline) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	p.flush(context.Background())
}

// Wake asks the sender to retry immediately (e.g. after enrollment).
func (p *Pipeline) Wake() {
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

// Stats returns the pipeline statistics.
func (p *Pipeline) Stats() Stats {
	p.mu.Lock()
	pending := p.nItems
	p.mu.Unlock()
	var last time.Time
	if ns := p.lastExport.Load(); ns > 0 {
		last = time.Unix(0, ns)
	}
	return Stats{
		Queue:         p.queue.Stats(),
		DroppedMemory: p.droppedMemory.Load(),
		DroppedExport: p.droppedExport.Load(),
		EncodeErrors:  p.encodeErrors.Load(),
		Exported:      p.exported.Load(),
		ExportRetries: p.retries.Load(),
		LastExport:    last,
		LastError:     p.lastErr.Load().(string),
		Pending:       pending,
	}
}

func (p *Pipeline) signalFlush() {
	select {
	case p.flushCh <- struct{}{}:
	default:
	}
}

func (p *Pipeline) flushLoop(ctx context.Context) {
	defer p.wg.Done()
	t := time.NewTicker(p.opts.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.flush(ctx)
		case <-p.flushCh:
			p.flush(ctx)
		}
	}
}

// flush encodes staged telemetry into batches and persists them.
func (p *Pipeline) flush(ctx context.Context) {
	p.mu.Lock()
	metrics, logs := p.metrics, p.logs
	p.metrics, p.logs, p.nItems = nil, nil, 0
	p.mu.Unlock()

	for _, chunk := range chunkMetrics(metrics, p.opts.BatchSize) {
		body, err := p.encoder.EncodeMetrics(chunk)
		if err != nil {
			p.encodeErrors.Add(1)
			p.log.Error("encode metrics", zap.Error(err))
			continue
		}
		p.enqueue(ctx, SignalMetrics, body)
	}
	for start := 0; start < len(logs); start += p.opts.BatchSize {
		end := min(start+p.opts.BatchSize, len(logs))
		body, err := p.encoder.EncodeLogs(logs[start:end])
		if err != nil {
			p.encodeErrors.Add(1)
			p.log.Error("encode logs", zap.Error(err))
			continue
		}
		p.enqueue(ctx, SignalLogs, body)
	}
}

// EnqueueOTLP persists an already encoded OTLP/protobuf request (telemetry
// received from instrumented applications by the local OTLP receiver). It
// goes through the same persistent queue, retry and backoff as the agent's
// own telemetry.
func (p *Pipeline) EnqueueOTLP(ctx context.Context, sig Signal, body []byte) error {
	if len(body) == 0 {
		return nil
	}
	if err := p.queue.Enqueue(context.WithoutCancel(ctx), sig, body); err != nil {
		p.droppedExport.Add(1)
		return err
	}
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
	return nil
}

func (p *Pipeline) enqueue(ctx context.Context, sig Signal, body []byte) {
	if err := p.queue.Enqueue(context.WithoutCancel(ctx), sig, body); err != nil {
		p.log.Warn("enqueue failed; batch dropped", zap.String("signal", sig.String()), zap.Error(err))
		p.droppedExport.Add(1)
		return
	}
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

func (p *Pipeline) sendLoop(ctx context.Context) {
	defer p.wg.Done()
	var backoff time.Duration
	for {
		sent, err := p.sendSome(ctx)
		switch {
		case errors.Is(err, ErrNotReady):
			backoff = 5 * time.Second // waiting for enrollment; data stays queued
		case err != nil:
			backoff = nextBackoff(backoff, p.opts.MaxBackoff)
		case sent > 0:
			backoff = 0
			continue // drain the queue quickly
		default:
			backoff = 0
		}
		wait := backoff
		if wait == 0 {
			wait = p.opts.FlushInterval
		}
		select {
		case <-ctx.Done():
			return
		case <-p.wakeCh:
			if backoff == 0 {
				continue
			}
			// still honour backoff on wake-ups caused by new data
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
		case <-time.After(wait):
		}
	}
}

// sendSome exports up to SendBatch queue items. It returns the number of
// items sent and the first retryable error.
func (p *Pipeline) sendSome(ctx context.Context) (int, error) {
	items, err := p.queue.Peek(ctx, p.opts.SendBatch)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, it := range items {
		ectx, cancel := context.WithTimeout(ctx, p.opts.ExportTimeout)
		err := p.exporter.Export(ectx, it.Signal, it.Payload)
		cancel()
		if err != nil {
			if errors.Is(err, ErrPermanent) {
				p.droppedExport.Add(1)
				p.lastErr.Store(err.Error())
				p.log.Warn("export rejected permanently; dropping batch", zap.String("signal", it.Signal.String()), zap.Error(err))
				_ = p.queue.Ack(it.ID)
				continue
			}
			if !errors.Is(err, ErrNotReady) {
				p.retries.Add(1)
				p.lastErr.Store(err.Error())
				p.log.Debug("export failed; will retry", zap.Error(err))
			}
			return sent, err
		}
		if err := p.queue.Ack(it.ID); err != nil {
			return sent, err
		}
		sent++
		p.exported.Add(1)
		p.lastExport.Store(time.Now().UnixNano())
		p.lastErr.Store("")
	}
	return sent, nil
}

func nextBackoff(cur, max time.Duration) time.Duration {
	if cur <= 0 {
		cur = time.Second
	} else {
		cur *= 2
	}
	if cur > max {
		cur = max
	}
	// ±20% jitter avoids synchronized retries from many agents.
	jitter := time.Duration(float64(cur) * (rand.Float64()*0.4 - 0.2))
	return cur + jitter
}

// chunkMetrics splits metrics so each chunk holds at most size points.
func chunkMetrics(ms []telemetry.Metric, size int) [][]telemetry.Metric {
	var out [][]telemetry.Metric
	var cur []telemetry.Metric
	n := 0
	for _, m := range ms {
		for len(m.Points) > 0 {
			room := size - n
			if room <= 0 {
				out = append(out, cur)
				cur, n = nil, 0
				room = size
			}
			take := min(room, len(m.Points))
			part := m
			part.Points = m.Points[:take]
			cur = append(cur, part)
			n += take
			m.Points = m.Points[take:]
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}
