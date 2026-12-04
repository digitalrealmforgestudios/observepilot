// Package otel converts domain telemetry into OTLP protobuf payloads. Only
// this infrastructure package depends on OpenTelemetry protocol types.
package otel

import (
	"sort"
	"strings"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// ScopeName is the instrumentation scope reported by the agent.
const ScopeName = "github.com/digitalrealmforgestudios/observepilot/agent"

// Encoder implements pipeline.Encoder producing OTLP/protobuf.
type Encoder struct {
	Version string
}

var _ pipeline.Encoder = (*Encoder)(nil)

// EncodeMetrics encodes metrics as an ExportMetricsServiceRequest.
func (e *Encoder) EncodeMetrics(ms []telemetry.Metric) ([]byte, error) {
	return proto.Marshal(e.MetricsRequest(ms))
}

// EncodeLogs encodes logs as an ExportLogsServiceRequest.
func (e *Encoder) EncodeLogs(ls []telemetry.LogRecord) ([]byte, error) {
	return proto.Marshal(e.LogsRequest(ls))
}

// MetricsRequest builds the OTLP request grouping metrics by resource.
func (e *Encoder) MetricsRequest(ms []telemetry.Metric) *colmetrics.ExportMetricsServiceRequest {
	type group struct {
		res     map[string]string
		metrics map[string]*metricspb.Metric
		order   []string
	}
	groups := map[string]*group{}
	var keys []string
	for _, m := range ms {
		key := attrKey(m.Resource)
		g, ok := groups[key]
		if !ok {
			g = &group{res: m.Resource, metrics: map[string]*metricspb.Metric{}}
			groups[key] = g
			keys = append(keys, key)
		}
		pm, ok := g.metrics[m.Name]
		if !ok {
			pm = &metricspb.Metric{Name: m.Name, Description: m.Description, Unit: m.Unit}
			switch m.Type {
			case telemetry.Sum:
				pm.Data = &metricspb.Metric_Sum{Sum: &metricspb.Sum{
					AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
					IsMonotonic:            m.Monotonic,
				}}
			default:
				pm.Data = &metricspb.Metric_Gauge{Gauge: &metricspb.Gauge{}}
			}
			g.metrics[m.Name] = pm
			g.order = append(g.order, m.Name)
		}
		dps := make([]*metricspb.NumberDataPoint, 0, len(m.Points))
		for _, p := range m.Points {
			ts := p.Time
			if ts.IsZero() {
				ts = time.Now()
			}
			dp := &metricspb.NumberDataPoint{
				Attributes:   kvs(p.Attributes),
				TimeUnixNano: uint64(ts.UnixNano()),
				Value:        &metricspb.NumberDataPoint_AsDouble{AsDouble: p.Value},
			}
			if !p.StartTime.IsZero() {
				dp.StartTimeUnixNano = uint64(p.StartTime.UnixNano())
			}
			dps = append(dps, dp)
		}
		switch d := pm.Data.(type) {
		case *metricspb.Metric_Sum:
			d.Sum.DataPoints = append(d.Sum.DataPoints, dps...)
		case *metricspb.Metric_Gauge:
			d.Gauge.DataPoints = append(d.Gauge.DataPoints, dps...)
		}
	}
	req := &colmetrics.ExportMetricsServiceRequest{}
	for _, k := range keys {
		g := groups[k]
		sm := &metricspb.ScopeMetrics{Scope: e.scope()}
		for _, n := range g.order {
			sm.Metrics = append(sm.Metrics, g.metrics[n])
		}
		req.ResourceMetrics = append(req.ResourceMetrics, &metricspb.ResourceMetrics{
			Resource:     &resourcepb.Resource{Attributes: kvs(g.res)},
			ScopeMetrics: []*metricspb.ScopeMetrics{sm},
		})
	}
	return req
}

// LogsRequest builds the OTLP request grouping logs by resource.
func (e *Encoder) LogsRequest(ls []telemetry.LogRecord) *collogs.ExportLogsServiceRequest {
	groups := map[string]*logspb.ResourceLogs{}
	var keys []string
	for _, l := range ls {
		key := attrKey(l.Resource)
		rl, ok := groups[key]
		if !ok {
			rl = &logspb.ResourceLogs{
				Resource:  &resourcepb.Resource{Attributes: kvs(l.Resource)},
				ScopeLogs: []*logspb.ScopeLogs{{Scope: e.scope()}},
			}
			groups[key] = rl
			keys = append(keys, key)
		}
		ts := l.Time
		if ts.IsZero() {
			ts = time.Now()
		}
		obs := l.ObservedTime
		if obs.IsZero() {
			obs = time.Now()
		}
		sevText := l.SeverityText
		if sevText == "" {
			sevText = l.Severity.String()
		}
		rec := &logspb.LogRecord{
			TimeUnixNano:         uint64(ts.UnixNano()),
			ObservedTimeUnixNano: uint64(obs.UnixNano()),
			SeverityNumber:       logspb.SeverityNumber(l.Severity),
			SeverityText:         sevText,
			Body:                 &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: l.Body}},
			Attributes:           kvs(l.Attributes),
		}
		rl.ScopeLogs[0].LogRecords = append(rl.ScopeLogs[0].LogRecords, rec)
	}
	req := &collogs.ExportLogsServiceRequest{}
	for _, k := range keys {
		req.ResourceLogs = append(req.ResourceLogs, groups[k])
	}
	return req
}

func (e *Encoder) scope() *commonpb.InstrumentationScope {
	return &commonpb.InstrumentationScope{Name: ScopeName, Version: e.Version}
}

func kvs(m map[string]string) []*commonpb.KeyValue {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*commonpb.KeyValue, 0, len(m))
	for _, k := range keys {
		out = append(out, &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: m[k]}}})
	}
	return out
}

func attrKey(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(m[k])
		b.WriteByte(0)
	}
	return b.String()
}
