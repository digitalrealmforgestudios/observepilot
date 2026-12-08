// Package tempo queries Grafana Tempo. Organizations are Tempo tenants
// (X-Scope-OrgID), giving hard isolation at the storage layer like Loki;
// projects are filtered with the observepilot.project.id resource attribute
// by the application layer.
package tempo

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

// TenantHeader is Tempo's multi-tenancy header.
const TenantHeader = "X-Scope-OrgID"

// Client is a Tempo query client.
type Client struct {
	base   string
	client *http.Client
}

// New creates the client (base e.g. http://tempo:3200). An empty base
// returns nil: tracing is not configured.
func New(base string, timeout time.Duration) *Client {
	if strings.TrimSpace(base) == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{base: strings.TrimRight(base, "/"), client: &http.Client{Timeout: timeout}}
}

var _ port.TraceStore = (*Client)(nil)

func (c *Client) get(ctx context.Context, scope port.Scope, path string, v url.Values, accept string) ([]byte, int, error) {
	if scope.OrganizationID == "" {
		return nil, 0, fmt.Errorf("%w: tenant scope required", domain.ErrForbidden)
	}
	u := c.base + path
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set(TenantHeader, scope.OrganizationID)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: trace storage (Tempo) unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, resp.StatusCode, fmt.Errorf("%w: trace not found", domain.ErrNotFound)
	case resp.StatusCode == http.StatusBadRequest:
		return nil, resp.StatusCode, fmt.Errorf("%w: %s", domain.ErrInvalid, strings.TrimSpace(string(body)))
	case resp.StatusCode >= 300:
		return nil, resp.StatusCode, fmt.Errorf("%w: tempo returned %d: %s", domain.ErrUnavailable, resp.StatusCode, truncate(string(body)))
	}
	return body, resp.StatusCode, nil
}

func timeParams(v url.Values, start, end time.Time) {
	if !start.IsZero() {
		v.Set("start", strconv.FormatInt(start.Unix(), 10))
	}
	if !end.IsZero() {
		v.Set("end", strconv.FormatInt(end.Unix(), 10))
	}
}

// --- search ----------------------------------------------------------------------

type kv struct {
	Key   string `json:"key"`
	Value struct {
		StringValue string  `json:"stringValue"`
		IntValue    string  `json:"intValue"`
		DoubleValue float64 `json:"doubleValue"`
		BoolValue   *bool   `json:"boolValue"`
	} `json:"value"`
}

func (a kv) str() string {
	switch {
	case a.Value.StringValue != "":
		return a.Value.StringValue
	case a.Value.IntValue != "":
		return a.Value.IntValue
	case a.Value.BoolValue != nil:
		return strconv.FormatBool(*a.Value.BoolValue)
	case a.Value.DoubleValue != 0:
		return strconv.FormatFloat(a.Value.DoubleValue, 'f', -1, 64)
	}
	return ""
}

type searchSpan struct {
	SpanID            string `json:"spanID"`
	Name              string `json:"name"`
	StartTimeUnixNano string `json:"startTimeUnixNano"`
	DurationNanos     string `json:"durationNanos"`
	Attributes        []kv   `json:"attributes"`
}

type spanSet struct {
	Spans   []searchSpan `json:"spans"`
	Matched int          `json:"matched"`
}

type searchResponse struct {
	Traces []struct {
		TraceID           string   `json:"traceID"`
		RootServiceName   string   `json:"rootServiceName"`
		RootTraceName     string   `json:"rootTraceName"`
		StartTimeUnixNano string   `json:"startTimeUnixNano"`
		DurationMs        float64  `json:"durationMs"`
		SpanSet           *spanSet `json:"spanSet"`
		SpanSets          []spanSet
		ServiceStats      map[string]struct {
			SpanCount  int `json:"spanCount"`
			ErrorCount int `json:"errorCount"`
		} `json:"serviceStats"`
	} `json:"traces"`
}

// Search implements port.TraceStore.
func (c *Client) Search(ctx context.Context, scope port.Scope, q port.TraceSearch) (contract.TraceSearchResult, error) {
	v := url.Values{}
	v.Set("q", q.Query)
	timeParams(v, q.Start, q.End)
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.SpansPerSpanSet > 0 {
		v.Set("spss", strconv.Itoa(q.SpansPerSpanSet))
	}
	body, _, err := c.get(ctx, scope, "/api/search", v, "application/json")
	if err != nil {
		return contract.TraceSearchResult{}, err
	}
	var sr searchResponse
	if err := json.Unmarshal(body, &sr); err != nil {
		return contract.TraceSearchResult{}, fmt.Errorf("%w: invalid tempo search response: %v", domain.ErrUnavailable, err)
	}
	out := contract.TraceSearchResult{Query: q.Query, Traces: make([]contract.TraceSummary, 0, len(sr.Traces))}
	for _, t := range sr.Traces {
		ts := contract.TraceSummary{TraceID: NormalizeTraceID(t.TraceID), RootService: t.RootServiceName, RootName: t.RootTraceName,
			Start: nanos(t.StartTimeUnixNano), DurationMs: t.DurationMs}
		for name, st := range t.ServiceStats {
			ts.Services = append(ts.Services, contract.TraceServiceStat{Name: name, SpanCount: st.SpanCount, ErrorCount: st.ErrorCount})
			ts.SpanCount += st.SpanCount
			ts.ErrorCount += st.ErrorCount
		}
		sort.Slice(ts.Services, func(i, j int) bool { return ts.Services[i].SpanCount > ts.Services[j].SpanCount })
		sets := t.SpanSets
		if len(sets) == 0 && t.SpanSet != nil {
			sets = []spanSet{*t.SpanSet}
		}
		for _, set := range sets {
			ts.Matched += set.Matched
			for _, sp := range set.Spans {
				ss := contract.SpanSummary{TraceID: ts.TraceID, SpanID: sp.SpanID, Name: sp.Name, Start: nanos(sp.StartTimeUnixNano),
					Attributes: map[string]string{}}
				ss.DurationNs, _ = strconv.ParseInt(sp.DurationNanos, 10, 64)
				for _, a := range sp.Attributes {
					val := a.str()
					switch a.Key {
					case "service.name", "resource.service.name":
						ss.Service = val
					case "status":
						ss.Status = strings.ToLower(strings.TrimPrefix(val, "STATUS_CODE_"))
					case "kind":
						ss.Kind = strings.ToLower(strings.TrimPrefix(val, "SPAN_KIND_"))
					case "name":
						if ss.Name == "" {
							ss.Name = val
						}
					default:
						ss.Attributes[a.Key] = val
					}
				}
				if ss.Service == "" && len(ts.Services) == 1 {
					ss.Service = ts.Services[0].Name
				}
				ts.Spans = append(ts.Spans, ss)
			}
		}
		out.Traces = append(out.Traces, ts)
	}
	return out, nil
}

// Trace implements port.TraceStore: the response is tempopb.Trace, which is
// wire-compatible with OTLP TracesData (field 1 = resource spans).
func (c *Client) Trace(ctx context.Context, scope port.Scope, traceID string, start, end time.Time) ([]byte, error) {
	id := NormalizeTraceID(traceID)
	if !validTraceID(id) {
		return nil, fmt.Errorf("%w: invalid trace id", domain.ErrInvalid)
	}
	v := url.Values{}
	timeParams(v, start, end)
	body, _, err := c.get(ctx, scope, "/api/traces/"+id, v, "application/protobuf")
	return body, err
}

// Tags implements port.TraceStore.
func (c *Client) Tags(ctx context.Context, scope port.Scope, attrScope string, start, end time.Time) ([]string, error) {
	v := url.Values{}
	if attrScope != "" {
		v.Set("scope", attrScope)
	}
	timeParams(v, start, end)
	body, _, err := c.get(ctx, scope, "/api/v2/search/tags", v, "application/json")
	if err != nil {
		return nil, err
	}
	var r struct {
		Scopes []struct {
			Name string   `json:"name"`
			Tags []string `json:"tags"`
		} `json:"scopes"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	var out []string
	for _, s := range r.Scopes {
		for _, t := range s.Tags {
			if s.Name == "intrinsic" {
				out = append(out, t)
			} else {
				out = append(out, s.Name+"."+t)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// TagValues implements port.TraceStore.
func (c *Client) TagValues(ctx context.Context, scope port.Scope, tag, query string, start, end time.Time) ([]string, error) {
	v := url.Values{}
	if query != "" {
		v.Set("q", query)
	}
	timeParams(v, start, end)
	body, _, err := c.get(ctx, scope, "/api/v2/search/tag/"+url.PathEscape(tag)+"/values", v, "application/json")
	if err != nil {
		return nil, err
	}
	var r struct {
		TagValues []struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"tagValues"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.TagValues))
	for _, t := range r.TagValues {
		out = append(out, t.Value)
	}
	sort.Strings(out)
	return out, nil
}

// Ping implements port.TraceStore.
func (c *Client) Ping(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/ready", nil)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tempo ready returned %d", resp.StatusCode)
	}
	return nil
}

// NormalizeTraceID returns a lower-case, 32-character hex trace ID (Tempo
// may omit leading zeros).
func NormalizeTraceID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if len(id) < 32 && len(id) > 0 {
		id = strings.Repeat("0", 32-len(id)) + id
	}
	return id
}

func validTraceID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func nanos(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

func truncate(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
