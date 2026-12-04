package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/client"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
	dockerdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/docker"
)

var versionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

// fakeEngine emulates the subset of the Docker Engine API used by the agent.
func fakeEngine(t *testing.T) *httptest.Server {
	t.Helper()
	labels := map[string]string{"com.docker.compose.project": "shop", "com.docker.compose.service": "web", "com.docker.compose.project.working_dir": "/srv/shop"}
	routes := map[string]any{
		"/_ping":   "OK",
		"/version": map[string]any{"Version": "27.3.1", "ApiVersion": "1.47", "Os": "linux", "Arch": "amd64", "KernelVersion": "6.8.0"},
		"/info":    map[string]any{"Driver": "overlay2", "LoggingDriver": "json-file", "Containers": 2, "Images": 1, "CgroupVersion": "2"},
		"/containers/json": []map[string]any{
			{"Id": "aaa111", "Names": []string{"/shop-web-1"}, "Image": "nginx:1.27", "ImageID": "sha256:img", "Created": 1700000000, "State": "running", "Status": "Up 1 hour", "Labels": labels,
				"Ports": []map[string]any{{"PrivatePort": 80, "PublicPort": 8080, "Type": "tcp", "IP": "0.0.0.0"}}},
			{"Id": "bbb222", "Names": []string{"/batch"}, "Image": "busybox", "Created": 1700000000, "State": "exited", "Status": "Exited (0)", "Labels": map[string]string{}},
		},
		"/containers/aaa111/json": map[string]any{"Id": "aaa111", "Name": "/shop-web-1", "RestartCount": 2,
			"State":      map[string]any{"Status": "running", "Running": true, "StartedAt": "2024-01-01T00:00:00Z", "Health": map[string]any{"Status": "healthy"}},
			"HostConfig": map[string]any{"RestartPolicy": map[string]any{"Name": "unless-stopped"}, "LogConfig": map[string]any{"Type": "json-file"}},
			"Config":     map[string]any{"Tty": false, "Labels": labels}},
		"/containers/bbb222/json": map[string]any{"Id": "bbb222", "Name": "/batch", "State": map[string]any{"Status": "exited"},
			"HostConfig": map[string]any{"LogConfig": map[string]any{"Type": "syslog", "Config": map[string]string{"cache-disabled": "true"}}}},
		"/images/json": []map[string]any{{"Id": "sha256:img", "RepoTags": []string{"nginx:1.27"}, "Size": 1000, "Created": 1700000000}},
		"/networks":    []map[string]any{{"Name": "shop_default", "Id": "net1", "Driver": "bridge", "Scope": "local", "Labels": map[string]string{"com.docker.compose.project": "shop"}}},
		"/volumes":     map[string]any{"Volumes": []map[string]any{{"Name": "shop_data", "Driver": "local", "Mountpoint": "/var/lib/docker/volumes/shop_data", "Scope": "local"}}},
		"/containers/aaa111/stats": map[string]any{
			"read": "2024-01-01T00:00:10Z", "pids_stats": map[string]any{"current": 5},
			"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": 2_000_000_000}, "system_cpu_usage": 20_000_000_000, "online_cpus": 2},
			"memory_stats": map[string]any{"usage": 200 << 20, "limit": 1 << 30, "stats": map[string]any{"inactive_file": 100 << 20}},
			"networks":     map[string]any{"eth0": map[string]any{"rx_bytes": 1000, "tx_bytes": 2000}},
			"blkio_stats":  map[string]any{"io_service_bytes_recursive": []map[string]any{{"op": "read", "value": 4096}, {"op": "write", "value": 8192}}},
		},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := versionPrefix.ReplaceAllString(r.URL.Path, "")
		body, ok := routes[path]
		if !ok {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("API-Version", "1.47")
		if s, isStr := body.(string); isStr {
			_, _ = w.Write([]byte(s))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
}

type sink struct {
	mu sync.Mutex
	ms []telemetry.Metric
}

func (s *sink) EmitMetrics(_ context.Context, ms ...telemetry.Metric) {
	s.mu.Lock()
	s.ms = append(s.ms, ms...)
	s.mu.Unlock()
}
func (s *sink) EmitLogs(context.Context, ...telemetry.LogRecord) {}

func (s *sink) find(name, containerID string) (telemetry.Metric, bool) {
	for _, m := range s.ms {
		if m.Name == name && (containerID == "" || m.Resource["container.id"] == containerID) {
			return m, true
		}
	}
	return telemetry.Metric{}, false
}

func TestDockerDiscoveryAndMetrics(t *testing.T) {
	srv := fakeEngine(t)
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	d := dockerdisc.NewDiscovery("host1", cli)
	res, err := d.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byType := map[resource.Type][]resource.Resource{}
	for _, r := range res {
		byType[r.Type] = append(byType[r.Type], r)
	}
	if len(byType[resource.TypeDockerEngine]) != 1 || byType[resource.TypeDockerEngine][0].Attributes["docker.version"] != "27.3.1" {
		t.Fatalf("engine not discovered: %+v", byType[resource.TypeDockerEngine])
	}
	if len(byType[resource.TypeContainer]) != 2 {
		t.Fatalf("containers = %d", len(byType[resource.TypeContainer]))
	}
	var web resource.Resource
	for _, c := range byType[resource.TypeContainer] {
		if c.Name == "shop-web-1" {
			web = c
		}
	}
	if web.State != resource.StateRunning || web.Attributes["container.health"] != "healthy" || web.Attributes["container.restart_count"] != "2" ||
		web.Attributes["compose.project"] != "shop" || web.Attributes["container.restart_policy"] != "unless-stopped" {
		t.Fatalf("unexpected web container attributes: %+v", web)
	}
	cp := byType[resource.TypeComposeProject]
	if len(cp) != 1 || cp[0].Attributes["compose.services"] != "web" || cp[0].Attributes["compose.working_dir"] != "/srv/shop" {
		t.Fatalf("compose project not discovered: %+v", cp)
	}
	if len(byType[resource.TypeImage]) != 1 || len(byType[resource.TypeDockerNetwork]) != 1 || len(byType[resource.TypeDockerVolume]) != 1 {
		t.Fatal("images / networks / volumes not discovered")
	}

	s := &sink{}
	c := New(s, cli, d, "host1", 2, []string{"com.docker.compose.service"}, nil)
	if err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Collect(context.Background()); err != nil { // second run computes CPU deltas
		t.Fatal(err)
	}
	mem, ok := s.find("container.memory.usage", "aaa111")
	if !ok || mem.Points[0].Value != float64(100<<20) {
		t.Fatalf("memory usage (excluding cache) wrong: %+v", mem)
	}
	if m, ok := s.find("container.memory.utilization", "aaa111"); !ok || m.Points[0].Value <= 0 {
		t.Fatal("memory utilization missing")
	}
	if m, ok := s.find("container.pids.count", "aaa111"); !ok || m.Points[0].Value != 5 {
		t.Fatal("pids missing")
	}
	if m, ok := s.find("container.restarts", "aaa111"); !ok || m.Points[0].Value != 2 {
		t.Fatal("restart count missing")
	}
	if m, ok := s.find("container.up", "bbb222"); !ok || m.Points[0].Value != 0 {
		t.Fatal("stopped container state missing")
	}
	if mem.Resource["compose.project"] != "shop" || mem.Resource["container.label.com.docker.compose.service"] != "web" {
		t.Fatalf("container metric association wrong: %v", mem.Resource)
	}
	for k := range mem.Resource {
		if strings.HasPrefix(k, "label.") {
			t.Fatalf("arbitrary labels leaked into metric attributes: %s", k)
		}
	}
}
