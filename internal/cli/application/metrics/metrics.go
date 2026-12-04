// Package metrics contains CLI use cases for metric queries.
package metrics

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/api"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Summary condenses a time series for terminal display.
type Summary struct {
	Labels map[string]string `json:"labels"`
	Last   float64           `json:"last"`
	Min    float64           `json:"min"`
	Max    float64           `json:"max"`
	Avg    float64           `json:"avg"`
	Points int               `json:"points"`
	Spark  string            `json:"sparkline"`
}

// Summarize computes summary statistics.
func Summarize(s contract.MetricSeries) Summary {
	out := Summary{Labels: s.Labels, Min: math.Inf(1), Max: math.Inf(-1), Points: len(s.Points)}
	if len(s.Points) == 0 {
		return Summary{Labels: s.Labels}
	}
	sum := 0.0
	vals := make([]float64, 0, len(s.Points))
	for _, p := range s.Points {
		v := p[1]
		vals = append(vals, v)
		sum += v
		out.Min = math.Min(out.Min, v)
		out.Max = math.Max(out.Max, v)
	}
	out.Last = s.Points[len(s.Points)-1][1]
	out.Avg = sum / float64(len(s.Points))
	out.Spark = Sparkline(vals, 24)
	return out
}

// Sparkline renders values as unicode block characters.
func Sparkline(vals []float64, width int) string {
	if len(vals) == 0 {
		return ""
	}
	blocks := []rune("▁▂▃▄▅▆▇█")
	if len(vals) > width {
		step := float64(len(vals)) / float64(width)
		sampled := make([]float64, width)
		for i := range sampled {
			sampled[i] = vals[int(float64(i)*step)]
		}
		vals = sampled
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range vals {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	var b strings.Builder
	for _, v := range vals {
		idx := 0
		if hi > lo {
			idx = int((v - lo) / (hi - lo) * float64(len(blocks)-1))
		}
		b.WriteRune(blocks[idx])
	}
	return b.String()
}

// Query runs a range query.
func Query(ctx context.Context, c *api.Client, query string, since time.Duration, step string) (contract.MetricQueryResult, error) {
	var out contract.MetricQueryResult
	end := time.Now()
	err := c.Do(ctx, http.MethodPost, "/api/v1/metrics/query", nil, contract.MetricQueryRequest{Query: query, Start: end.Add(-since), End: end, Step: step}, &out)
	return out, err
}

// TopRow is one top-N entry.
type TopRow struct {
	Labels map[string]string `json:"labels"`
	Value  float64           `json:"value"`
}

// Top returns top-N consumers.
func Top(ctx context.Context, c *api.Client, kind, metric string, limit int) ([]TopRow, error) {
	var out []TopRow
	q := url.Values{"kind": {kind}, "metric": {metric}}
	if limit > 0 {
		q.Set("limit", itoa(limit))
	}
	err := c.Get(ctx, "/api/v1/metrics/top", q, &out)
	return out, err
}

// ServerMetrics fetches the predefined host dashboard queries.
func ServerMetrics(ctx context.Context, c *api.Client, server, period string) (map[string][]contract.MetricSeries, error) {
	var out map[string][]contract.MetricSeries
	err := c.Get(ctx, "/api/v1/servers/"+url.PathEscape(server)+"/metrics", url.Values{"period": {period}}, &out)
	return out, err
}

// SortedKeys returns map keys sorted.
func SortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func itoa(i int) string {
	const d = "0123456789"
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{d[i%10]}, b...)
		i /= 10
	}
	return string(b)
}
