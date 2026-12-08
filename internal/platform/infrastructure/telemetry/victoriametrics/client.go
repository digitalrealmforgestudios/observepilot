// Package victoriametrics queries VictoriaMetrics through its Prometheus
// compatible HTTP API. Tenant isolation is enforced with VictoriaMetrics'
// `extra_label` parameter, which adds label filters to every series selector
// of the query server-side, so a user-supplied query cannot escape its scope.
package victoriametrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Tenant label names after OTLP → Prometheus conversion (dots → underscores).
const (
	LabelOrganization = "observepilot_organization_id"
	LabelProject      = "observepilot_project_id"
)

// Client is a VictoriaMetrics query client.
type Client struct {
	base   string
	client *http.Client
}

// New creates the client (base e.g. http://victoriametrics:8428).
func New(base string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: timeout}}
}

type promResponse struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	Data      struct {
		ResultType string          `json:"resultType"`
		Result     json.RawMessage `json:"result"`
	} `json:"data"`
}

func scopeParams(v url.Values, scope port.Scope) error {
	if scope.OrganizationID == "" {
		return fmt.Errorf("%w: tenant scope required", domain.ErrForbidden)
	}
	v.Add("extra_label", LabelOrganization+"="+scope.OrganizationID)
	if scope.ProjectID != "" {
		v.Add("extra_label", LabelProject+"="+scope.ProjectID)
	}
	return nil
}

// QueryRange implements port.MetricsStore.
func (c *Client) QueryRange(ctx context.Context, scope port.Scope, query string, start, end time.Time, step time.Duration) ([]contract.MetricSeries, error) {
	v := url.Values{}
	v.Set("query", query)
	v.Set("start", strconv.FormatInt(start.Unix(), 10))
	v.Set("end", strconv.FormatInt(end.Unix(), 10))
	v.Set("step", strconv.Itoa(int(step.Seconds()))+"s")
	if err := scopeParams(v, scope); err != nil {
		return nil, err
	}
	return c.do(ctx, "/api/v1/query_range", v)
}

// QueryInstant implements port.MetricsStore.
func (c *Client) QueryInstant(ctx context.Context, scope port.Scope, query string, at time.Time) ([]contract.MetricSeries, error) {
	v := url.Values{}
	v.Set("query", query)
	v.Set("time", strconv.FormatInt(at.Unix(), 10))
	if err := scopeParams(v, scope); err != nil {
		return nil, err
	}
	return c.do(ctx, "/api/v1/query", v)
}

// LabelValues implements port.MetricsStore.
func (c *Client) LabelValues(ctx context.Context, scope port.Scope, label string, match []string, start, end time.Time) ([]string, error) {
	v := url.Values{}
	for _, m := range match {
		if strings.TrimSpace(m) != "" {
			v.Add("match[]", m)
		}
	}
	if !start.IsZero() {
		v.Set("start", strconv.FormatInt(start.Unix(), 10))
	}
	if !end.IsZero() {
		v.Set("end", strconv.FormatInt(end.Unix(), 10))
	}
	v.Set("limit", "1000")
	if err := scopeParams(v, scope); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/label/"+url.PathEscape(label)+"/values", strings.NewReader(v.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: metrics storage (VictoriaMetrics) unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	var out struct {
		Status string   `json:"status"`
		Error  string   `json:"error"`
		Data   []string `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("%w: victoriametrics returned %d: %s", domain.ErrUnavailable, resp.StatusCode, truncate(string(body)))
	}
	if out.Status != "success" {
		return nil, fmt.Errorf("%w: %s", domain.ErrInvalid, out.Error)
	}
	return out.Data, nil
}

// Ping implements port.MetricsStore.
func (c *Client) Ping(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/health", nil)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("victoriametrics health returned %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) do(ctx context.Context, path string, v url.Values) ([]contract.MetricSeries, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(v.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: metrics storage (VictoriaMetrics) unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	var pr promResponse
	if err := json.Unmarshal(body, &pr); err != nil {
		return nil, fmt.Errorf("%w: victoriametrics returned %d: %s", domain.ErrUnavailable, resp.StatusCode, truncate(string(body)))
	}
	if pr.Status != "success" {
		if pr.ErrorType == "bad_data" || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == 422 {
			return nil, fmt.Errorf("%w: %s", domain.ErrInvalid, pr.Error)
		}
		return nil, fmt.Errorf("%w: victoriametrics: %s", domain.ErrUnavailable, pr.Error)
	}
	return parseResult(pr.Data.ResultType, pr.Data.Result)
}

func parseResult(kind string, raw json.RawMessage) ([]contract.MetricSeries, error) {
	switch kind {
	case "matrix":
		var rs []struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		}
		if err := json.Unmarshal(raw, &rs); err != nil {
			return nil, err
		}
		out := make([]contract.MetricSeries, 0, len(rs))
		for _, r := range rs {
			s := contract.MetricSeries{Labels: r.Metric, Points: make([][2]float64, 0, len(r.Values))}
			for _, p := range r.Values {
				if pt, ok := point(p); ok {
					s.Points = append(s.Points, pt)
				}
			}
			out = append(out, s)
		}
		return out, nil
	case "vector":
		var rs []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		}
		if err := json.Unmarshal(raw, &rs); err != nil {
			return nil, err
		}
		out := make([]contract.MetricSeries, 0, len(rs))
		for _, r := range rs {
			s := contract.MetricSeries{Labels: r.Metric}
			if pt, ok := point(r.Value); ok {
				s.Points = [][2]float64{pt}
			}
			out = append(out, s)
		}
		return out, nil
	case "scalar":
		var p [2]any
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if pt, ok := point(p); ok {
			return []contract.MetricSeries{{Labels: map[string]string{}, Points: [][2]float64{pt}}}, nil
		}
	}
	return nil, nil
}

func point(p [2]any) ([2]float64, bool) {
	ts, ok1 := p[0].(float64)
	vs, ok2 := p[1].(string)
	if !ok1 || !ok2 {
		return [2]float64{}, false
	}
	v, err := strconv.ParseFloat(vs, 64)
	if err != nil {
		return [2]float64{}, false
	}
	return [2]float64{ts, v}, true
}

func truncate(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
