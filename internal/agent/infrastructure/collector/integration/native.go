package integration

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Nginx collects stub_status metrics (ngx_http_stub_status_module).
type Nginx struct {
	name, url string
	client    *http.Client
	sink      telemetry.Sink
	status    *Status
	start     time.Time
}

// NewNginx creates the nginx integration.
func NewNginx(sink telemetry.Sink, status *Status, name, url string) *Nginx {
	return &Nginx{name: name, url: url, client: &http.Client{Timeout: 5 * time.Second}, sink: sink, status: status, start: time.Now()}
}

// Name implements MetricCollector.
func (n *Nginx) Name() string { return "integration:nginx:" + n.name }

var nginxRe = regexp.MustCompile(`Active connections:\s+(\d+)\s+server accepts handled requests\s+(\d+)\s+(\d+)\s+(\d+)\s+Reading:\s+(\d+)\s+Writing:\s+(\d+)\s+Waiting:\s+(\d+)`)

// Collect implements MetricCollector.
func (n *Nginx) Collect(ctx context.Context) error {
	err := n.collect(ctx)
	n.status.Record("nginx", n.name, err)
	return err
}

func (n *Nginx) collect(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, n.url, nil)
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stub_status %s returned %d", n.url, resp.StatusCode)
	}
	m := nginxRe.FindStringSubmatch(string(body))
	if m == nil {
		return fmt.Errorf("%s is not an nginx stub_status page", n.url)
	}
	v := func(i int) float64 { f, _ := strconv.ParseFloat(m[i], 64); return f }
	b := telemetry.NewBuilder(map[string]string{"observepilot.resource.type": "integration", "integration.kind": "nginx", "integration.name": n.name, "service.name": "nginx"}, n.start)
	b.Gauge("nginx.connections.active", "{connection}", v(1), nil)
	b.Counter("nginx.connections.accepted", "{connection}", v(2), nil)
	b.Counter("nginx.connections.handled", "{connection}", v(3), nil)
	b.Counter("nginx.requests", "{request}", v(4), nil)
	b.Gauge("nginx.connections.current", "{connection}", v(5), telemetry.Attrs("state", "reading"))
	b.Gauge("nginx.connections.current", "{connection}", v(6), telemetry.Attrs("state", "writing"))
	b.Gauge("nginx.connections.current", "{connection}", v(7), telemetry.Attrs("state", "waiting"))
	b.Gauge("observepilot.integration.up", "1", 1, nil)
	n.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}

// Redis collects metrics from the Redis INFO command.
type Redis struct {
	name   string
	client *redis.Client
	sink   telemetry.Sink
	status *Status
	start  time.Time
}

// NewRedis creates the Redis integration. The password is read from an
// environment variable so secrets never live in the config file.
func NewRedis(sink telemetry.Sink, status *Status, name, addr, passwordEnv string, useTLS bool) *Redis {
	opts := &redis.Options{Addr: addr, DialTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, PoolSize: 1, MaxRetries: 0}
	if passwordEnv != "" {
		opts.Password = os.Getenv(passwordEnv)
	}
	if useTLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return &Redis{name: name, client: redis.NewClient(opts), sink: sink, status: status, start: time.Now()}
}

// Name implements MetricCollector.
func (r *Redis) Name() string { return "integration:redis:" + r.name }

// Collect implements MetricCollector.
func (r *Redis) Collect(ctx context.Context) error {
	err := r.collect(ctx)
	r.status.Record("redis", r.name, err)
	return err
}

func (r *Redis) collect(ctx context.Context) error {
	info, err := r.client.Info(ctx).Result()
	if err != nil {
		return err
	}
	kv := ParseRedisInfo(info)
	b := telemetry.NewBuilder(map[string]string{"observepilot.resource.type": "integration", "integration.kind": "redis", "integration.name": r.name,
		"service.name": "redis", "redis.version": kv["redis_version"], "redis.role": kv["role"]}, r.start)
	gauges := map[string][2]string{
		"connected_clients": {"redis.clients.connected", "{client}"}, "blocked_clients": {"redis.clients.blocked", "{client}"},
		"used_memory": {"redis.memory.used", "By"}, "used_memory_rss": {"redis.memory.rss", "By"}, "used_memory_peak": {"redis.memory.peak", "By"},
		"maxmemory": {"redis.memory.max", "By"}, "mem_fragmentation_ratio": {"redis.memory.fragmentation_ratio", "1"},
		"connected_slaves": {"redis.replication.connected_replicas", "{replica}"}, "uptime_in_seconds": {"redis.uptime", "s"},
		"instantaneous_ops_per_sec": {"redis.commands.per_second", "{op}/s"}, "rdb_changes_since_last_save": {"redis.rdb.changes_since_last_save", "{change}"},
		"master_repl_offset": {"redis.replication.offset", "By"},
	}
	counters := map[string][2]string{
		"total_commands_processed": {"redis.commands.processed", "{command}"}, "total_connections_received": {"redis.connections.received", "{connection}"},
		"rejected_connections": {"redis.connections.rejected", "{connection}"}, "expired_keys": {"redis.keys.expired", "{key}"},
		"evicted_keys": {"redis.keys.evicted", "{key}"}, "keyspace_hits": {"redis.keyspace.hits", "{hit}"}, "keyspace_misses": {"redis.keyspace.misses", "{miss}"},
		"total_net_input_bytes": {"redis.net.input", "By"}, "total_net_output_bytes": {"redis.net.output", "By"},
	}
	for k, m := range gauges {
		if v, err := strconv.ParseFloat(kv[k], 64); err == nil {
			b.Gauge(m[0], m[1], v, nil)
		}
	}
	for k, m := range counters {
		if v, err := strconv.ParseFloat(kv[k], 64); err == nil {
			b.Counter(m[0], m[1], v, nil)
		}
	}
	for k, v := range kv {
		if strings.HasPrefix(k, "db") { // db0:keys=1,expires=0,avg_ttl=0
			for _, part := range strings.Split(v, ",") {
				if strings.HasPrefix(part, "keys=") {
					if n, err := strconv.ParseFloat(strings.TrimPrefix(part, "keys="), 64); err == nil {
						b.Gauge("redis.db.keys", "{key}", n, telemetry.Attrs("db", k))
					}
				}
			}
		}
	}
	b.Gauge("observepilot.integration.up", "1", 1, nil)
	r.sink.EmitMetrics(ctx, b.Metrics()...)
	return nil
}

// ParseRedisInfo parses the INFO response into a flat map.
func ParseRedisInfo(info string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(info))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, ':'); i > 0 {
			out[line[:i]] = line[i+1:]
		}
	}
	return out
}
