// Package logs contains CLI use cases for log queries and live tail.
package logs

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/api"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Filter is a structured log query.
type Filter struct {
	Server, Source, Container, Namespace, Pod, Service, Severity, Search, Query, Since string
	Limit                                                                              int
}

func (f Filter) values() url.Values {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("server", f.Server)
	set("source", f.Source)
	set("container", f.Container)
	set("namespace", f.Namespace)
	set("pod", f.Pod)
	set("service", f.Service)
	set("severity", f.Severity)
	set("search", f.Search)
	set("query", f.Query)
	set("since", f.Since)
	if f.Limit > 0 {
		q.Set("limit", itoaN(f.Limit))
	}
	return q
}

// Query runs a historical log query.
func Query(ctx context.Context, c *api.Client, f Filter) (contract.LogQueryResult, error) {
	var out contract.LogQueryResult
	err := c.Get(ctx, "/api/v1/logs", f.values(), &out)
	return out, err
}

// Follow streams new log lines until ctx is cancelled.
func Follow(ctx context.Context, c *api.Client, f Filter, fn func(contract.LogEntry)) error {
	return c.Stream(ctx, "/api/v1/logs/stream", f.values(), func(data []byte) error {
		var e contract.LogEntry
		if err := json.Unmarshal(data, &e); err != nil {
			return nil
		}
		fn(e)
		return nil
	})
}

func itoaN(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
