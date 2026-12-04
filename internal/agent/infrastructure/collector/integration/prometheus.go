// Package integration implements Phase 8 integrations (AGENTS.md §7). Deep
// application metrics are obtained from native endpoints or existing
// exporters (postgres_exporter, mysqld_exporter, redis_exporter, RabbitMQ /
// MinIO native Prometheus endpoints) instead of re-implementing protocols.
package integration

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// PrometheusScraper scrapes a Prometheus exposition endpoint and converts
// the samples into agent telemetry.
type PrometheusScraper struct {
	name      string
	kind      string
	url       string
	bearerEnv string
	labels    map[string]string
	allow     []*regexp.Regexp
	maxSeries int
	client    *http.Client
	sink      telemetry.Sink
	start     time.Time
	status    *Status
}

// PrometheusOptions configure a scraper.
type PrometheusOptions struct {
	Name      string
	Kind      string // postgres, redis, rabbitmq, minio, prometheus …
	URL       string
	BearerEnv string
	Labels    map[string]string
	Allow     []string
	MaxSeries int
}

// NewPrometheusScraper creates a scraper.
func NewPrometheusScraper(sink telemetry.Sink, status *Status, o PrometheusOptions) *PrometheusScraper {
	if o.MaxSeries <= 0 {
		o.MaxSeries = 5000
	}
	if o.Kind == "" {
		o.Kind = "prometheus"
	}
	s := &PrometheusScraper{name: o.Name, kind: o.Kind, url: o.URL, bearerEnv: o.BearerEnv, labels: o.Labels, maxSeries: o.MaxSeries,
		client: &http.Client{Timeout: 10 * time.Second}, sink: sink, start: time.Now(), status: status}
	for _, p := range o.Allow {
		if re, err := regexp.Compile(p); err == nil {
			s.allow = append(s.allow, re)
		}
	}
	return s
}

// Name implements MetricCollector.
func (s *PrometheusScraper) Name() string { return "integration:" + s.kind + ":" + s.name }

// Collect implements MetricCollector.
func (s *PrometheusScraper) Collect(ctx context.Context) error {
	err := s.collect(ctx)
	s.status.Record(s.kind, s.name, err)
	return err
}

func (s *PrometheusScraper) collect(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/plain;version=0.0.4")
	if s.bearerEnv != "" {
		if tok := os.Getenv(s.bearerEnv); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("scrape %s returned %d: %s", s.url, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("parse exposition: %w", err)
	}
	res := map[string]string{
		"observepilot.resource.type": "integration", "integration.name": s.name, "integration.kind": s.kind,
		"service.name": s.kind,
	}
	for k, v := range s.labels {
		res[k] = v
	}
	ms := ConvertFamilies(families, res, s.start, s.allow, s.maxSeries)
	up := telemetry.NewBuilder(res, s.start)
	up.Gauge("observepilot.integration.up", "1", 1, nil)
	up.Gauge("observepilot.integration.series", "{series}", float64(countPoints(ms)), nil)
	s.sink.EmitMetrics(ctx, append(ms, up.Metrics()...)...)
	return nil
}

// ConvertFamilies converts Prometheus metric families into telemetry metrics.
func ConvertFamilies(fams map[string]*dto.MetricFamily, res map[string]string, start time.Time, allow []*regexp.Regexp, maxSeries int) []telemetry.Metric {
	b := telemetry.NewBuilder(res, start)
	n := 0
	for name, mf := range fams {
		if len(allow) > 0 && !matchAny(allow, name) {
			continue
		}
		for _, m := range mf.Metric {
			if n >= maxSeries {
				return b.Metrics()
			}
			attrs := map[string]string{}
			for _, lp := range m.Label {
				attrs[lp.GetName()] = lp.GetValue()
			}
			switch mf.GetType() {
			case dto.MetricType_COUNTER:
				b.Counter(name, "", m.GetCounter().GetValue(), attrs)
				n++
			case dto.MetricType_GAUGE:
				b.Gauge(name, "", m.GetGauge().GetValue(), attrs)
				n++
			case dto.MetricType_UNTYPED:
				b.Gauge(name, "", m.GetUntyped().GetValue(), attrs)
				n++
			case dto.MetricType_SUMMARY:
				sm := m.GetSummary()
				b.Counter(name+"_sum", "", sm.GetSampleSum(), attrs)
				b.Counter(name+"_count", "", float64(sm.GetSampleCount()), attrs)
				for _, q := range sm.Quantile {
					qa := copyMap(attrs)
					qa["quantile"] = strconv.FormatFloat(q.GetQuantile(), 'f', -1, 64)
					b.Gauge(name, "", q.GetValue(), qa)
				}
				n += 2 + len(sm.Quantile)
			case dto.MetricType_HISTOGRAM, dto.MetricType_GAUGE_HISTOGRAM:
				h := m.GetHistogram()
				b.Counter(name+"_sum", "", h.GetSampleSum(), attrs)
				b.Counter(name+"_count", "", float64(h.GetSampleCount()), attrs)
				for _, bk := range h.Bucket {
					ba := copyMap(attrs)
					ba["le"] = formatLE(bk.GetUpperBound())
					b.Counter(name+"_bucket", "", float64(bk.GetCumulativeCount()), ba)
				}
				n += 2 + len(h.Bucket)
			}
		}
	}
	return b.Metrics()
}

func formatLE(v float64) string {
	if math.IsInf(v, 1) {
		return "+Inf"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func countPoints(ms []telemetry.Metric) int {
	n := 0
	for _, m := range ms {
		n += len(m.Points)
	}
	return n
}
