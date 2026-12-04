// Package telemetry contains SDK-independent telemetry models produced by
// collectors. Conversion to OTLP happens in the infrastructure layer.
package telemetry

import (
	"context"
	"time"
)

// MetricType describes the OTLP data model a metric maps to.
type MetricType int

// Metric types.
const (
	Gauge MetricType = iota // instantaneous value
	Sum                     // cumulative sum
)

// Point is a single data point.
type Point struct {
	Attributes map[string]string
	Value      float64
	Time       time.Time
	StartTime  time.Time // for cumulative sums
}

// Metric is a named set of points sharing type and unit.
type Metric struct {
	Name        string
	Description string
	Unit        string
	Type        MetricType
	Monotonic   bool
	// Resource holds resource-scoped attributes for this metric (e.g.
	// container.id). Global host/agent attributes are attached by the pipeline.
	Resource map[string]string
	Points   []Point
}

// NewGauge creates a gauge metric with one point.
func NewGauge(name, unit string, value float64, attrs map[string]string) Metric {
	return Metric{Name: name, Unit: unit, Type: Gauge, Points: []Point{{Attributes: attrs, Value: value, Time: time.Now()}}}
}

// NewCounter creates a monotonic cumulative sum with one point.
func NewCounter(name, unit string, value float64, start time.Time, attrs map[string]string) Metric {
	return Metric{Name: name, Unit: unit, Type: Sum, Monotonic: true,
		Points: []Point{{Attributes: attrs, Value: value, Time: time.Now(), StartTime: start}}}
}

// Builder accumulates metrics with a shared resource and timestamp.
type Builder struct {
	now      time.Time
	resource map[string]string
	start    time.Time
	byName   map[string]int
	metrics  []Metric
}

// NewBuilder returns a metric builder. start is used for cumulative sums.
func NewBuilder(resource map[string]string, start time.Time) *Builder {
	return &Builder{now: time.Now(), resource: resource, start: start, byName: map[string]int{}}
}

// Gauge adds a gauge point.
func (b *Builder) Gauge(name, unit string, v float64, attrs map[string]string) *Builder {
	return b.add(name, unit, Gauge, false, v, attrs)
}

// Counter adds a cumulative monotonic point.
func (b *Builder) Counter(name, unit string, v float64, attrs map[string]string) *Builder {
	return b.add(name, unit, Sum, true, v, attrs)
}

func (b *Builder) add(name, unit string, t MetricType, mono bool, v float64, attrs map[string]string) *Builder {
	idx, ok := b.byName[name]
	if !ok {
		b.metrics = append(b.metrics, Metric{Name: name, Unit: unit, Type: t, Monotonic: mono, Resource: b.resource})
		idx = len(b.metrics) - 1
		b.byName[name] = idx
	}
	p := Point{Attributes: attrs, Value: v, Time: b.now}
	if t == Sum {
		p.StartTime = b.start
	}
	b.metrics[idx].Points = append(b.metrics[idx].Points, p)
	return b
}

// Metrics returns the accumulated metrics.
func (b *Builder) Metrics() []Metric { return b.metrics }

// Sink receives telemetry from collectors. Implementations must be
// non-blocking and bounded (AGENTS.md §10).
type Sink interface {
	EmitMetrics(ctx context.Context, metrics ...Metric)
	EmitLogs(ctx context.Context, logs ...LogRecord)
}

// Attrs is a convenience constructor for attribute maps.
func Attrs(kv ...string) map[string]string {
	m := make(map[string]string, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}
