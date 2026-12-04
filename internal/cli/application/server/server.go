// Package server contains CLI use cases for servers and inventory.
package server

import (
	"context"
	"net/url"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/api"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// List lists servers.
func List(ctx context.Context, c *api.Client, search string) (contract.Page[contract.Server], error) {
	var out contract.Page[contract.Server]
	q := url.Values{}
	if search != "" {
		q.Set("search", search)
	}
	err := c.Get(ctx, "/api/v1/servers", q, &out)
	return out, err
}

// Get returns one server (ID, name or hostname).
func Get(ctx context.Context, c *api.Client, id string) (contract.Server, error) {
	var out contract.Server
	err := c.Get(ctx, "/api/v1/servers/"+url.PathEscape(id), nil, &out)
	return out, err
}

// Resources lists resources of a server filtered by type.
func Resources(ctx context.Context, c *api.Client, server string, types ...string) ([]contract.Resource, error) {
	var out contract.Page[contract.Resource]
	q := url.Values{"limit": {"5000"}}
	if len(types) > 0 {
		q.Set("type", join(types))
	}
	err := c.Get(ctx, "/api/v1/servers/"+url.PathEscape(server)+"/resources", q, &out)
	return out.Items, err
}

// ResourcesOfType lists resources across servers (optionally filtered by server).
func ResourcesOfType(ctx context.Context, c *api.Client, path, server string, extra url.Values) ([]contract.Resource, error) {
	var out contract.Page[contract.Resource]
	q := url.Values{"limit": {"5000"}}
	for k, v := range extra {
		q[k] = v
	}
	if server != "" {
		q.Set("server", server)
	}
	err := c.Get(ctx, path, q, &out)
	return out.Items, err
}

func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}
