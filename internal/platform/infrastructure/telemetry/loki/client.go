// Package loki queries Grafana Loki. Organizations map to Loki tenants via
// the X-Scope-OrgID header, giving hard tenant isolation at the storage
// layer (AGENTS.md §18.3); projects are additionally filtered by label.
package loki

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// TenantHeader is Loki's multi-tenancy header.
const TenantHeader = "X-Scope-OrgID"

// Client is a Loki query client.
type Client struct {
	base   string
	client *http.Client
}

// New creates the client (base e.g. http://loki:3100).
func New(base string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: timeout}}
}

// Query implements port.LogStore.
func (c *Client) Query(ctx context.Context, scope port.Scope, logql string, start, end time.Time, limit int, forward bool) ([]contract.LogEntry, error) {
	if scope.OrganizationID == "" {
		return nil, fmt.Errorf("%w: tenant scope required", domain.ErrForbidden)
	}
	v := url.Values{}
	v.Set("query", logql)
	v.Set("start", strconv.FormatInt(start.UnixNano(), 10))
	v.Set("end", strconv.FormatInt(end.UnixNano(), 10))
	v.Set("limit", strconv.Itoa(limit))
	if forward {
		v.Set("direction", "forward")
	} else {
		v.Set("direction", "backward")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/loki/api/v1/query_range?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(TenantHeader, scope.OrganizationID)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: log storage (Loki) unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode == http.StatusBadRequest {
		return nil, fmt.Errorf("%w: %s", domain.ErrInvalid, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: loki returned %d: %s", domain.ErrUnavailable, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var lr struct {
		Data struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Stream map[string]string `json:"stream"`
				Values [][]any           `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &lr); err != nil {
		return nil, err
	}
	var out []contract.LogEntry
	for _, s := range lr.Data.Result {
		for _, v := range s.Values {
			if len(v) < 2 {
				continue
			}
			tsStr, _ := v[0].(string)
			line, _ := v[1].(string)
			ns, err := strconv.ParseInt(tsStr, 10, 64)
			if err != nil {
				continue
			}
			labels := map[string]string{}
			for k, val := range s.Stream {
				labels[k] = val
			}
			if len(v) > 2 { // structured metadata
				if meta, ok := v[2].(map[string]any); ok {
					for k, mv := range meta {
						if str, ok := mv.(string); ok {
							labels[k] = str
						}
					}
				}
			}
			out = append(out, contract.LogEntry{Timestamp: time.Unix(0, ns), Line: line, Labels: labels})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if forward {
			return out[i].Timestamp.Before(out[j].Timestamp)
		}
		return out[i].Timestamp.After(out[j].Timestamp)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// QueryMetricRange implements port.LogStore.
func (c *Client) QueryMetricRange(ctx context.Context, scope port.Scope, logql string, start, end time.Time, step time.Duration) ([]contract.MetricSeries, error) {
	v := url.Values{}
	v.Set("query", logql)
	v.Set("start", strconv.FormatInt(start.UnixNano(), 10))
	v.Set("end", strconv.FormatInt(end.UnixNano(), 10))
	if step > 0 {
		v.Set("step", strconv.FormatFloat(step.Seconds(), 'f', -1, 64))
	}
	return c.metric(ctx, scope, "/loki/api/v1/query_range", v)
}

// QueryMetricInstant implements port.LogStore.
func (c *Client) QueryMetricInstant(ctx context.Context, scope port.Scope, logql string, at time.Time) ([]contract.MetricSeries, error) {
	v := url.Values{}
	v.Set("query", logql)
	v.Set("time", strconv.FormatInt(at.UnixNano(), 10))
	return c.metric(ctx, scope, "/loki/api/v1/query", v)
}

func (c *Client) metric(ctx context.Context, scope port.Scope, path string, v url.Values) ([]contract.MetricSeries, error) {
	if scope.OrganizationID == "" {
		return nil, fmt.Errorf("%w: tenant scope required", domain.ErrForbidden)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(TenantHeader, scope.OrganizationID)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: log storage (Loki) unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode == http.StatusBadRequest {
		return nil, fmt.Errorf("%w: %s", domain.ErrInvalid, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: loki returned %d: %s", domain.ErrUnavailable, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var lr struct {
		Data struct {
			ResultType string          `json:"resultType"`
			Result     json.RawMessage `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &lr); err != nil {
		return nil, err
	}
	return parseMetricResult(lr.Data.ResultType, lr.Data.Result)
}

func parseMetricResult(kind string, raw json.RawMessage) ([]contract.MetricSeries, error) {
	pt := func(p []any) ([2]float64, bool) {
		if len(p) < 2 {
			return [2]float64{}, false
		}
		ts, ok1 := p[0].(float64)
		vs, ok2 := p[1].(string)
		if !ok1 || !ok2 {
			return [2]float64{}, false
		}
		f, err := strconv.ParseFloat(vs, 64)
		if err != nil {
			return [2]float64{}, false
		}
		return [2]float64{ts, f}, true
	}
	switch kind {
	case "matrix":
		var rs []struct {
			Metric map[string]string `json:"metric"`
			Values [][]any           `json:"values"`
		}
		if err := json.Unmarshal(raw, &rs); err != nil {
			return nil, err
		}
		out := make([]contract.MetricSeries, 0, len(rs))
		for _, r := range rs {
			s := contract.MetricSeries{Labels: r.Metric, Points: make([][2]float64, 0, len(r.Values))}
			for _, p := range r.Values {
				if v, ok := pt(p); ok {
					s.Points = append(s.Points, v)
				}
			}
			out = append(out, s)
		}
		return out, nil
	case "vector":
		var rs []struct {
			Metric map[string]string `json:"metric"`
			Value  []any             `json:"value"`
		}
		if err := json.Unmarshal(raw, &rs); err != nil {
			return nil, err
		}
		out := make([]contract.MetricSeries, 0, len(rs))
		for _, r := range rs {
			s := contract.MetricSeries{Labels: r.Metric}
			if v, ok := pt(r.Value); ok {
				s.Points = [][2]float64{v}
			}
			out = append(out, s)
		}
		return out, nil
	case "streams":
		return nil, fmt.Errorf("%w: a metric query is required (e.g. sum(count_over_time({…}[5m])))", domain.ErrInvalid)
	}
	return nil, nil
}

// Ping implements port.LogStore.
func (c *Client) Ping(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/ready", nil)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("loki ready returned %d", resp.StatusCode)
	}
	return nil
}
