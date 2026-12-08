// Package apm implements Application Performance Monitoring on top of
// OpenTelemetry traces: RED metrics (rate, errors, duration) and Apdex from
// span metrics in VictoriaMetrics, service maps from service-graph metrics,
// and trace search / trace detail from Grafana Tempo. The dashboard and CLI
// never query Tempo or VictoriaMetrics directly (AGENTS.md §13.1).
package apm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Span-metric names produced by the OpenTelemetry Collector spanmetrics
// connector (namespace "apm") and the servicegraph connector, after the
// Prometheus remote-write conversion (deployments/observability/otel-collector).
const (
	MetricCalls          = "apm_calls"
	MetricDurationBucket = "apm_duration_bucket"
	MetricEvents         = "apm_events"
	MetricGraphRequests  = "traces_service_graph_request_total"
	MetricGraphFailed    = "traces_service_graph_request_failed_total"
	MetricGraphServerDur = "traces_service_graph_request_server_seconds_bucket"

	entryKinds  = `span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"`
	errStatus   = `status_code="STATUS_CODE_ERROR"`
	okStatus    = `status_code!="STATUS_CODE_ERROR"`
	settingsKey = "apm"

	// DefaultApdexT is the default Apdex threshold (seconds).
	DefaultApdexT = 0.5
)

// Options configure the service.
type Options struct {
	IngestHTTP string // public OTLP/HTTP ingest URL
	IngestGRPC string // public OTLP/gRPC ingest address
}

// Service is the APM use case.
type Service struct {
	metrics port.MetricsStore
	traces  port.TraceStore // nil when Tempo is not configured
	logs    port.LogStore
	store   port.Store
	opts    Options
	now     port.Clock
}

// NewService creates the service.
func NewService(m port.MetricsStore, t port.TraceStore, l port.LogStore, store port.Store, opts Options, now port.Clock) *Service {
	return &Service{metrics: m, traces: t, logs: l, store: store, opts: opts, now: now}
}

// ErrTracingDisabled is returned when no trace storage is configured.
var ErrTracingDisabled = fmt.Errorf("%w: trace storage (Tempo) is not configured: set telemetry.tempo_url", domain.ErrUnavailable)

func (s *Service) read(ctx context.Context, scope port.Scope) error {
	_, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead)
	return err
}

// Window is a query time window.
type Window struct {
	Start, End time.Time
}

// Normalize defaults and bounds the window.
func (s *Service) Normalize(w Window) (Window, error) {
	if w.End.IsZero() {
		w.End = s.now()
	}
	if w.Start.IsZero() {
		w.Start = w.End.Add(-time.Hour)
	}
	if !w.End.After(w.Start) || w.End.Sub(w.Start) > 31*24*time.Hour {
		return w, fmt.Errorf("%w: invalid time range", domain.ErrInvalid)
	}
	return w, nil
}

func (w Window) seconds() float64 { return w.End.Sub(w.Start).Seconds() }

// rangeStr is the PromQL lookbehind covering the window.
func (w Window) rangeStr() string {
	return strconv.Itoa(int(math.Max(60, math.Round(w.seconds())))) + "s"
}

func (w Window) step() time.Duration {
	st := w.End.Sub(w.Start) / 120
	if st < 15*time.Second {
		st = 15 * time.Second
	}
	return st.Round(time.Second)
}

// rateWindow is the rate() window for range queries.
func (w Window) rateWindow() string {
	rw := w.step() * 4
	if rw < time.Minute {
		rw = time.Minute
	}
	return strconv.Itoa(int(rw.Seconds())) + "s"
}

// pq quotes a PromQL label value.
func pq(v string) string { return strconv.Quote(v) }

// matchers joins label matchers into a selector body.
func matchers(ms ...string) string {
	out := ms[:0]
	for _, m := range ms {
		if m != "" {
			out = append(out, m)
		}
	}
	return strings.Join(out, ",")
}

func svcMatcher(service string) string {
	if service == "" {
		return ""
	}
	return "service_name=" + pq(service)
}

func envMatcher(env string) string {
	if env == "" {
		return ""
	}
	return "deployment_environment=" + pq(env)
}

// query runs instant queries concurrently.
func (s *Service) instant(ctx context.Context, scope port.Scope, at time.Time, qs map[string]string) (map[string][]contract.MetricSeries, error) {
	out := make(map[string][]contract.MetricSeries, len(qs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	sem := make(chan struct{}, 6)
	for name, q := range qs {
		wg.Add(1)
		go func(name, q string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := s.metrics.QueryInstant(ctx, scope, q, at)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			out[name] = res
		}(name, q)
	}
	wg.Wait()
	return out, firstErr
}

func (s *Service) ranged(ctx context.Context, scope port.Scope, w Window, qs map[string]string) (map[string][]contract.MetricSeries, error) {
	out := make(map[string][]contract.MetricSeries, len(qs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	sem := make(chan struct{}, 6)
	step := w.step()
	for name, q := range qs {
		wg.Add(1)
		go func(name, q string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := s.metrics.QueryRange(ctx, scope, q, w.Start, w.End, step)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			out[name] = res
		}(name, q)
	}
	wg.Wait()
	return out, firstErr
}

// byLabels indexes the last value of each series by the given labels.
func byLabels(series []contract.MetricSeries, labels ...string) map[string]float64 {
	out := map[string]float64{}
	for _, se := range series {
		if len(se.Points) == 0 {
			continue
		}
		v := se.Points[len(se.Points)-1][1]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out[key(se.Labels, labels...)] = v
	}
	return out
}

func key(l map[string]string, labels ...string) string {
	parts := make([]string, len(labels))
	for i, n := range labels {
		parts[i] = l[n]
	}
	return strings.Join(parts, "\x00")
}

// --- settings ------------------------------------------------------------------------

// Settings returns the APM settings of the scope.
func (s *Service) Settings(ctx context.Context, scope port.Scope) (contract.APMSettings, error) {
	if err := s.read(ctx, scope); err != nil {
		return contract.APMSettings{}, err
	}
	return s.settings(ctx, scope), nil
}

func (s *Service) settings(ctx context.Context, scope port.Scope) contract.APMSettings {
	out := contract.APMSettings{DefaultApdexT: DefaultApdexT, ApdexT: map[string]float64{}}
	if s.store.Settings == nil {
		return out
	}
	if b, err := s.store.Settings.Get(ctx, scope.OrganizationID, scope.ProjectID, settingsKey); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out.DefaultApdexT <= 0 {
		out.DefaultApdexT = DefaultApdexT
	}
	if out.ApdexT == nil {
		out.ApdexT = map[string]float64{}
	}
	return out
}

// PutSettings stores the APM settings (alerts:manage permission).
func (s *Service) PutSettings(ctx context.Context, scope port.Scope, in contract.APMSettings) (contract.APMSettings, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermManageAlerts); err != nil {
		return in, err
	}
	if in.DefaultApdexT <= 0 || in.DefaultApdexT > 60 {
		return in, fmt.Errorf("%w: default_apdex_t must be between 0 and 60 seconds", domain.ErrInvalid)
	}
	for k, v := range in.ApdexT {
		if v <= 0 || v > 60 {
			return in, fmt.Errorf("%w: apdex threshold of %s must be between 0 and 60 seconds", domain.ErrInvalid, k)
		}
	}
	b, _ := json.Marshal(in)
	if err := s.store.Settings.Put(ctx, scope.OrganizationID, scope.ProjectID, settingsKey, b, s.now()); err != nil {
		return in, err
	}
	return in, nil
}

// Endpoints describes where applications send telemetry.
func (s *Service) Endpoints() contract.APMEndpoints {
	return contract.APMEndpoints{Enabled: s.traces != nil, IngestHTTP: s.opts.IngestHTTP, IngestGRPC: s.opts.IngestGRPC,
		AgentHTTP: "http://localhost:4318", AgentGRPC: "localhost:4317", HeaderName: "Authorization: Bearer <ingestion key>",
		SpanMetricsName: MetricCalls}
}

// --- services ------------------------------------------------------------------------

// Services lists services with RED metrics and Apdex over the window.
func (s *Service) Services(ctx context.Context, scope port.Scope, w Window, env string) ([]contract.APMService, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	R := w.rangeStr()
	e := envMatcher(env)
	build := func(prefix, kinds string) map[string]string {
		sel := func(extra ...string) string { return "{" + matchers(append([]string{kinds, e}, extra...)...) + "}" }
		return map[string]string{
			prefix + "calls":  fmt.Sprintf(`sum by (service_name) (increase(%s%s[%s]))`, MetricCalls, sel(), R),
			prefix + "errors": fmt.Sprintf(`sum by (service_name) (increase(%s%s[%s]))`, MetricCalls, sel(errStatus), R),
			prefix + "p50":    fmt.Sprintf(`histogram_quantile(0.5, sum by (service_name, le) (increase(%s%s[%s])))`, MetricDurationBucket, sel(), R),
			prefix + "p90":    fmt.Sprintf(`histogram_quantile(0.9, sum by (service_name, le) (increase(%s%s[%s])))`, MetricDurationBucket, sel(), R),
			prefix + "p99":    fmt.Sprintf(`histogram_quantile(0.99, sum by (service_name, le) (increase(%s%s[%s])))`, MetricDurationBucket, sel(), R),
			prefix + "apdex":  apdexQuery(set.DefaultApdexT, sel, R, "service_name"),
		}
	}
	qs := build("e_", entryKinds)
	for k, v := range build("a_", "") {
		qs[k] = v
	}
	qs["env"] = fmt.Sprintf(`count by (service_name, deployment_environment) (%s{%s})`, MetricCalls, matchers(e, `service_name!=""`))
	res, err := s.instant(ctx, scope, w.End, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	idx := map[string]map[string]float64{}
	for k, v := range res {
		idx[k] = byLabels(v, "service_name")
	}
	envOf := map[string]string{}
	for _, se := range res["env"] {
		if envOf[se.Labels["service_name"]] == "" {
			envOf[se.Labels["service_name"]] = se.Labels["deployment_environment"]
		}
	}
	var out []contract.APMService
	for name := range idx["a_calls"] {
		if name == "" {
			continue
		}
		p := "a_"
		if idx["e_calls"][name] > 0 {
			p = "e_"
		}
		calls, errs := idx[p+"calls"][name], idx[p+"errors"][name]
		svc := contract.APMService{Name: name, Environment: envOf[name], Calls: calls, Errors: errs, Rate: calls / w.seconds(),
			P50: idx[p+"p50"][name], P90: idx[p+"p90"][name], P99: idx[p+"p99"][name], Apdex: idx[p+"apdex"][name], ApdexT: set.DefaultApdexT,
			EntrySpans: p == "e_"}
		if calls > 0 {
			svc.ErrorRate = errs / calls
		}
		out = append(out, svc)
	}
	// Per-service Apdex thresholds.
	for i := range out {
		t, ok := set.ApdexT[out[i].Name]
		if !ok || t == set.DefaultApdexT {
			continue
		}
		kinds := ""
		if out[i].EntrySpans {
			kinds = entryKinds
		}
		sel := func(extra ...string) string {
			return "{" + matchers(append([]string{kinds, e, svcMatcher(out[i].Name)}, extra...)...) + "}"
		}
		if r, err := s.metrics.QueryInstant(ctx, scope, apdexQuery(t, sel, R, "service_name"), w.End); err == nil {
			out[i].Apdex = byLabels(r, "service_name")[out[i].Name]
			out[i].ApdexT = t
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rate > out[j].Rate })
	return out, nil
}

// apdexQuery builds an Apdex expression with VictoriaMetrics histogram_share:
// (satisfied + tolerating/2) / total, errors counted as frustrated.
func apdexQuery(t float64, sel func(extra ...string) string, window, by string) string {
	byClause := "le"
	if by != "" {
		byClause = by + ", le"
	}
	okBuckets := fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, byClause, MetricDurationBucket, sel(okStatus), window)
	group := ""
	if by != "" {
		group = " by (" + by + ")"
	}
	okCalls := fmt.Sprintf(`sum%s (increase(%s%s[%s]))`, group, MetricCalls, sel(okStatus), window)
	allCalls := fmt.Sprintf(`sum%s (increase(%s%s[%s]))`, group, MetricCalls, sel(), window)
	ts := strconv.FormatFloat(t, 'f', -1, 64)
	t4 := strconv.FormatFloat(4*t, 'f', -1, 64)
	return fmt.Sprintf(`((histogram_share(%s, %s) + histogram_share(%s, %s)) / 2) * (%s / %s)`, ts, okBuckets, t4, okBuckets, okCalls, allCalls)
}

// ServiceSeries returns the RED + Apdex time series of a service (or of one
// operation when operation is set).
func (s *Service) ServiceSeries(ctx context.Context, scope port.Scope, service, operation string, entry bool, w Window) (map[string][]contract.MetricSeries, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if service == "" {
		return nil, fmt.Errorf("%w: service required", domain.ErrInvalid)
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	set := s.settings(ctx, scope)
	apdexT := set.DefaultApdexT
	if t, ok := set.ApdexT[service]; ok {
		apdexT = t
	}
	kinds := ""
	if entry && operation == "" {
		kinds = entryKinds
	}
	op := ""
	if operation != "" {
		op = "span_name=" + pq(operation)
	}
	sel := func(extra ...string) string {
		return "{" + matchers(append([]string{svcMatcher(service), kinds, op}, extra...)...) + "}"
	}
	rw := w.rateWindow()
	qs := map[string]string{
		"p50":        fmt.Sprintf(`histogram_quantile(0.5, sum by (le) (rate(%s%s[%s])))`, MetricDurationBucket, sel(), rw),
		"p90":        fmt.Sprintf(`histogram_quantile(0.9, sum by (le) (rate(%s%s[%s])))`, MetricDurationBucket, sel(), rw),
		"p99":        fmt.Sprintf(`histogram_quantile(0.99, sum by (le) (rate(%s%s[%s])))`, MetricDurationBucket, sel(), rw),
		"rate":       fmt.Sprintf(`sum(rate(%s%s[%s]))`, MetricCalls, sel(), rw),
		"errors":     fmt.Sprintf(`sum(rate(%s%s[%s]))`, MetricCalls, sel(errStatus), rw),
		"error_rate": fmt.Sprintf(`sum(rate(%s%s[%s])) / sum(rate(%s%s[%s]))`, MetricCalls, sel(errStatus), rw, MetricCalls, sel(), rw),
		"apdex":      apdexQuery(apdexT, sel, rw, ""),
	}
	if operation == "" {
		qs["rate_by_operation"] = fmt.Sprintf(`topk(10, sum by (span_name) (rate(%s%s[%s])))`, MetricCalls, sel(), rw)
		qs["p99_by_operation"] = fmt.Sprintf(`topk(10, histogram_quantile(0.99, sum by (span_name, le) (rate(%s%s[%s]))))`, MetricDurationBucket, sel(), rw)
		qs["db_rate"] = fmt.Sprintf(`sum by (db_system) (rate(%s{%s}[%s]))`, MetricCalls, matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system!=""`), rw)
		qs["db_p99"] = fmt.Sprintf(`histogram_quantile(0.99, sum by (db_system, le) (rate(%s{%s}[%s])))`, MetricDurationBucket, matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system!=""`), rw)
		qs["external_rate"] = fmt.Sprintf(`sum(rate(%s{%s}[%s]))`, MetricCalls, matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system=""`), rw)
		qs["external_p99"] = fmt.Sprintf(`histogram_quantile(0.99, sum by (le) (rate(%s{%s}[%s])))`, MetricDurationBucket, matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system=""`), rw)
		qs["exceptions"] = fmt.Sprintf(`sum by (exception_type) (rate(%s{%s}[%s]))`, MetricEvents, matchers(svcMatcher(service), `exception_type!=""`), rw)
	}
	res, err := s.ranged(ctx, scope, w, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	for k, v := range res {
		res[k] = cleanSeries(v)
	}
	return res, nil
}

// cleanSeries removes NaN/Inf points (division by zero, empty histograms).
func cleanSeries(in []contract.MetricSeries) []contract.MetricSeries {
	out := in[:0]
	for _, s := range in {
		pts := s.Points[:0]
		for _, p := range s.Points {
			if !math.IsNaN(p[1]) && !math.IsInf(p[1], 0) {
				pts = append(pts, p)
			}
		}
		s.Points = pts
		if len(pts) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// Operations lists the operations (span names) of a service.
func (s *Service) Operations(ctx context.Context, scope port.Scope, service string, entry bool, w Window) ([]contract.APMOperation, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if service == "" {
		return nil, fmt.Errorf("%w: service required", domain.ErrInvalid)
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	kinds := ""
	if entry {
		kinds = entryKinds
	}
	R := w.rangeStr()
	sel := func(extra ...string) string {
		return "{" + matchers(append([]string{svcMatcher(service), kinds}, extra...)...) + "}"
	}
	by := "span_name, span_kind"
	qs := map[string]string{
		"calls":  fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, by, MetricCalls, sel(), R),
		"errors": fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, by, MetricCalls, sel(errStatus), R),
		"p50":    fmt.Sprintf(`histogram_quantile(0.5, sum by (%s, le) (increase(%s%s[%s])))`, by, MetricDurationBucket, sel(), R),
		"p90":    fmt.Sprintf(`histogram_quantile(0.9, sum by (%s, le) (increase(%s%s[%s])))`, by, MetricDurationBucket, sel(), R),
		"p99":    fmt.Sprintf(`histogram_quantile(0.99, sum by (%s, le) (increase(%s%s[%s])))`, by, MetricDurationBucket, sel(), R),
	}
	res, err := s.instant(ctx, scope, w.End, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	idx := map[string]map[string]float64{}
	for k, v := range res {
		idx[k] = byLabels(v, "span_name", "span_kind")
	}
	var out []contract.APMOperation
	for k, calls := range idx["calls"] {
		if calls <= 0 {
			continue
		}
		parts := strings.SplitN(k, "\x00", 2)
		op := contract.APMOperation{Name: parts[0], Kind: kindLabel(parts[1]), Calls: calls, Errors: idx["errors"][k], Rate: calls / w.seconds(),
			P50: idx["p50"][k], P90: idx["p90"][k], P99: idx["p99"][k]}
		op.ErrorRate = op.Errors / calls
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Calls > out[j].Calls })
	return out, nil
}

func kindLabel(v string) string {
	return strings.ToLower(strings.TrimPrefix(v, "SPAN_KIND_"))
}

// Dependencies lists the databases, external services and messaging
// destinations called by a service.
func (s *Service) Dependencies(ctx context.Context, scope port.Scope, service string, w Window) ([]contract.APMDependency, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if service == "" {
		return nil, fmt.Errorf("%w: service required", domain.ErrInvalid)
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	R := w.rangeStr()
	type group struct {
		kind, sel, by string
	}
	groups := []group{
		{"database", matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system!=""`), "db_system, db_name"},
		{"external", matchers(svcMatcher(service), `span_kind="SPAN_KIND_CLIENT"`, `db_system=""`, `messaging_system=""`), "server_address, net_peer_name, peer_service, rpc_system"},
		{"messaging", matchers(svcMatcher(service), `span_kind=~"SPAN_KIND_PRODUCER|SPAN_KIND_CLIENT"`, `messaging_system!=""`), "messaging_system, messaging_destination_name"},
	}
	qs := map[string]string{}
	for _, g := range groups {
		sel := "{" + g.sel + "}"
		errSel := "{" + matchers(g.sel, errStatus) + "}"
		qs[g.kind+"|calls"] = fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, g.by, MetricCalls, sel, R)
		qs[g.kind+"|errors"] = fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, g.by, MetricCalls, errSel, R)
		qs[g.kind+"|p50"] = fmt.Sprintf(`histogram_quantile(0.5, sum by (%s, le) (increase(%s%s[%s])))`, g.by, MetricDurationBucket, sel, R)
		qs[g.kind+"|p99"] = fmt.Sprintf(`histogram_quantile(0.99, sum by (%s, le) (increase(%s%s[%s])))`, g.by, MetricDurationBucket, sel, R)
	}
	res, err := s.instant(ctx, scope, w.End, qs)
	if err != nil && len(res) == 0 {
		return nil, err
	}
	var out []contract.APMDependency
	for _, g := range groups {
		labels := strings.Split(strings.ReplaceAll(g.by, " ", ""), ",")
		calls := byLabels(res[g.kind+"|calls"], labels...)
		errs := byLabels(res[g.kind+"|errors"], labels...)
		p50 := byLabels(res[g.kind+"|p50"], labels...)
		p99 := byLabels(res[g.kind+"|p99"], labels...)
		merged := map[string]*contract.APMDependency{}
		for k, c := range calls {
			if c <= 0 {
				continue
			}
			vals := strings.Split(k, "\x00")
			d := contract.APMDependency{Kind: g.kind}
			switch g.kind {
			case "database":
				d.System, d.Name = vals[0], firstNonEmpty(vals[1], vals[0])
			case "external":
				d.Name = firstNonEmpty(vals[2], vals[0], vals[1], "unknown")
				d.System = firstNonEmpty(vals[3], "http")
			case "messaging":
				d.System, d.Name = vals[0], firstNonEmpty(vals[1], vals[0])
			}
			id := d.Kind + "|" + d.System + "|" + d.Name
			cur := merged[id]
			if cur == nil {
				cur = &d
				merged[id] = cur
			}
			cur.Calls += c
			cur.ErrorRate += errs[k] // accumulated errors, divided below
			cur.P50 = math.Max(cur.P50, p50[k])
			cur.P99 = math.Max(cur.P99, p99[k])
		}
		for _, d := range merged {
			d.Rate = d.Calls / w.seconds()
			if d.Calls > 0 {
				d.ErrorRate /= d.Calls
			}
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Calls > out[j].Calls })
	return out, nil
}

// ServiceMap builds the dependency graph from service-graph metrics.
func (s *Service) ServiceMap(ctx context.Context, scope port.Scope, w Window, env string) (contract.ServiceMap, error) {
	if err := s.read(ctx, scope); err != nil {
		return contract.ServiceMap{}, err
	}
	w, err := s.Normalize(w)
	if err != nil {
		return contract.ServiceMap{}, err
	}
	R := w.rangeStr()
	by := "client, server, connection_type"
	qs := map[string]string{
		"req":    fmt.Sprintf(`sum by (%s) (increase(%s[%s]))`, by, MetricGraphRequests, R),
		"failed": fmt.Sprintf(`sum by (%s) (increase(%s[%s]))`, by, MetricGraphFailed, R),
		"p50":    fmt.Sprintf(`histogram_quantile(0.5, sum by (%s, le) (increase(%s[%s])))`, by, MetricGraphServerDur, R),
		"p99":    fmt.Sprintf(`histogram_quantile(0.99, sum by (%s, le) (increase(%s[%s])))`, by, MetricGraphServerDur, R),
	}
	res, err := s.instant(ctx, scope, w.End, qs)
	if err != nil && len(res) == 0 {
		return contract.ServiceMap{}, err
	}
	labels := []string{"client", "server", "connection_type"}
	req, failed := byLabels(res["req"], labels...), byLabels(res["failed"], labels...)
	p50, p99 := byLabels(res["p50"], labels...), byLabels(res["p99"], labels...)

	services, _ := s.Services(ctx, scope, w, env)
	svcIdx := map[string]contract.APMService{}
	for _, sv := range services {
		svcIdx[sv.Name] = sv
	}
	m := contract.ServiceMap{Nodes: []contract.ServiceMapNode{}, Edges: []contract.ServiceMapEdge{}}
	nodes := map[string]*contract.ServiceMapNode{}
	node := func(name, typ string) {
		if name == "" {
			return
		}
		if n, ok := nodes[name]; ok {
			if n.Type == "service" || typ == "service" {
				n.Type = "service"
			}
			return
		}
		n := &contract.ServiceMapNode{ID: name, Name: name, Type: typ}
		if sv, ok := svcIdx[name]; ok {
			n.Type, n.Rate, n.ErrorRate, n.P99 = "service", sv.Rate, sv.ErrorRate, sv.P99
		}
		nodes[name] = n
	}
	for k, c := range req {
		if c <= 0 {
			continue
		}
		v := strings.Split(k, "\x00")
		client, server, ct := v[0], v[1], v[2]
		serverType := "service"
		switch ct {
		case "database":
			serverType = "database"
		case "virtual_node", "messaging_system":
			serverType = "external"
		}
		node(client, "service")
		node(server, serverType)
		e := contract.ServiceMapEdge{Source: client, Target: server, Rate: c / w.seconds(), P50: p50[k], P99: p99[k]}
		if c > 0 {
			e.ErrorRate = failed[k] / c
		}
		m.Edges = append(m.Edges, e)
	}
	for _, sv := range services {
		node(sv.Name, "service")
	}
	for _, n := range nodes {
		m.Nodes = append(m.Nodes, *n)
	}
	sort.Slice(m.Nodes, func(i, j int) bool { return m.Nodes[i].Name < m.Nodes[j].Name })
	return m, nil
}

// Exceptions groups exceptions (span events "exception") by service and type.
func (s *Service) Exceptions(ctx context.Context, scope port.Scope, service string, w Window) ([]contract.APMException, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	sel := "{" + matchers(svcMatcher(service), `exception_type!=""`) + "}"
	by := "service_name, exception_type, span_name"
	count := fmt.Sprintf(`sum by (%s) (increase(%s%s[%s]))`, by, MetricEvents, sel, w.rangeStr())
	res, err := s.metrics.QueryInstant(ctx, scope, count, w.End)
	if err != nil {
		return nil, err
	}
	// Last occurrence: last step with a non-zero increase.
	step := w.step()
	last := map[string]time.Time{}
	if rs, err := s.metrics.QueryRange(ctx, scope, fmt.Sprintf(`sum by (%s) (increase(%s%s[%ds]))`, by, MetricEvents, sel, int(step.Seconds())), w.Start, w.End, step); err == nil {
		for _, se := range rs {
			for i := len(se.Points) - 1; i >= 0; i-- {
				if se.Points[i][1] > 0 {
					last[key(se.Labels, "service_name", "exception_type", "span_name")] = time.Unix(int64(se.Points[i][0]), 0).UTC()
					break
				}
			}
		}
	}
	var out []contract.APMException
	for _, se := range res {
		if len(se.Points) == 0 || se.Points[0][1] < 0.5 {
			continue
		}
		k := key(se.Labels, "service_name", "exception_type", "span_name")
		out = append(out, contract.APMException{Service: se.Labels["service_name"], Type: se.Labels["exception_type"], Operation: se.Labels["span_name"],
			Count: math.Round(se.Points[0][1]), LastSeen: last[k]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

// --- traces ----------------------------------------------------------------------------

// SearchTraces runs a structured or TraceQL trace search.
func (s *Service) SearchTraces(ctx context.Context, scope port.Scope, req contract.TraceSearchRequest) (contract.TraceSearchResult, error) {
	if err := s.read(ctx, scope); err != nil {
		return contract.TraceSearchResult{}, err
	}
	if s.traces == nil {
		return contract.TraceSearchResult{}, ErrTracingDisabled
	}
	w, err := s.Normalize(Window{Start: req.Start, End: req.End})
	if err != nil {
		return contract.TraceSearchResult{}, err
	}
	q, err := BuildTraceQL(req, scope)
	if err != nil {
		return contract.TraceSearchResult{}, err
	}
	limit := req.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	spss := req.SpansPerTrace
	if spss <= 0 || spss > 100 {
		spss = 10
	}
	raw := strings.TrimSpace(req.Query) != ""
	final := q
	if !raw || !strings.Contains(q, "|") {
		final = WithSelect(q, true)
	}
	res, err := s.traces.Search(ctx, scope, port.TraceSearch{Query: final, Start: w.Start, End: w.End, Limit: limit, SpansPerSpanSet: spss})
	if err != nil && errors.Is(err, domain.ErrInvalid) && final != q {
		// Older Tempo versions cannot select intrinsics: retry without them.
		final = WithSelect(q, false)
		res, err = s.traces.Search(ctx, scope, port.TraceSearch{Query: final, Start: w.Start, End: w.End, Limit: limit, SpansPerSpanSet: spss})
	}
	if err != nil {
		return contract.TraceSearchResult{}, err
	}
	res.Query = q
	sort.Slice(res.Traces, func(i, j int) bool { return res.Traces[i].Start.After(res.Traces[j].Start) })
	return res, nil
}

// Trace returns a complete trace.
func (s *Service) Trace(ctx context.Context, scope port.Scope, traceID string) (contract.Trace, error) {
	if err := s.read(ctx, scope); err != nil {
		return contract.Trace{}, err
	}
	if s.traces == nil {
		return contract.Trace{}, ErrTracingDisabled
	}
	body, err := s.traces.Trace(ctx, scope, traceID, time.Time{}, time.Time{})
	if err != nil {
		return contract.Trace{}, err
	}
	t, err := DecodeTrace(normalizeID(traceID), body)
	if err != nil {
		return t, err
	}
	if scope.ProjectID != "" {
		// Project isolation inside the organization tenant.
		for _, sp := range t.Spans {
			if p, _ := sp.Resource["observepilot.project.id"].(string); p != "" && p != scope.ProjectID {
				return contract.Trace{}, fmt.Errorf("%w: trace not found", domain.ErrNotFound)
			}
		}
	}
	return t, nil
}

func normalizeID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if len(id) < 32 {
		id = strings.Repeat("0", 32-len(id)) + id
	}
	return id
}

// TraceLogs returns the logs correlated with a trace (trace_id structured
// metadata set by OpenTelemetry log appenders, or the ID in the log line).
func (s *Service) TraceLogs(ctx context.Context, scope port.Scope, traceID string, start, end time.Time) ([]contract.LogEntry, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	id := normalizeID(traceID)
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return nil, fmt.Errorf("%w: invalid trace id", domain.ErrInvalid)
		}
	}
	if start.IsZero() || end.IsZero() {
		end = s.now()
		start = end.Add(-time.Hour)
	}
	start, end = start.Add(-5*time.Minute), end.Add(5*time.Minute)
	sel := `{observepilot_organization_id=~".+"}`
	if scope.ProjectID != "" {
		sel = `{observepilot_project_id=` + pq(scope.ProjectID) + `}`
	}
	logs, err := s.logs.Query(ctx, scope, sel+` | trace_id="`+id+`"`, start, end, 500, true)
	if err == nil && len(logs) > 0 {
		return logs, nil
	}
	logs2, err2 := s.logs.Query(ctx, scope, sel+" |= `"+id+"`", start, end, 500, true)
	if err2 != nil {
		if err != nil {
			return nil, err
		}
		return nil, err2
	}
	return logs2, nil
}

// Attributes lists trace attribute names (span, resource or intrinsic).
func (s *Service) Attributes(ctx context.Context, scope port.Scope, attrScope string, w Window) ([]string, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if s.traces == nil {
		return nil, ErrTracingDisabled
	}
	switch attrScope {
	case "", "span", "resource", "intrinsic", "event", "link":
	default:
		return nil, fmt.Errorf("%w: scope must be span, resource, intrinsic, event or link", domain.ErrInvalid)
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	tags, err := s.traces.Tags(ctx, scope, attrScope, w.Start, w.End)
	if err != nil {
		return nil, err
	}
	out := tags[:0]
	for _, t := range tags {
		if !strings.HasPrefix(t, "resource.observepilot.") {
			out = append(out, t)
		}
	}
	return out, nil
}

// AttributeValues lists the values of a trace attribute.
func (s *Service) AttributeValues(ctx context.Context, scope port.Scope, attr string, w Window) ([]string, error) {
	if err := s.read(ctx, scope); err != nil {
		return nil, err
	}
	if s.traces == nil {
		return nil, ErrTracingDisabled
	}
	if !intrinsics[attr] && !attrKeyRe.MatchString(attr) {
		return nil, fmt.Errorf("%w: invalid attribute %q", domain.ErrInvalid, attr)
	}
	w, err := s.Normalize(w)
	if err != nil {
		return nil, err
	}
	q := ""
	if scope.ProjectID != "" {
		q = "{ " + attrProject + " = " + quote(scope.ProjectID) + " }"
	}
	return s.traces.TagValues(ctx, scope, attr, q, w.Start, w.End)
}

// Health checks the trace store.
func (s *Service) Health(ctx context.Context) string {
	if s.traces == nil {
		return "disabled"
	}
	if err := s.traces.Ping(ctx); err != nil {
		return err.Error()
	}
	return "ok"
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
