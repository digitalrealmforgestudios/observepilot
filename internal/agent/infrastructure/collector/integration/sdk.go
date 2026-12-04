package integration

import (
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Custom Integration SDK (AGENTS.md Phase 8).
//
// An integration is a collector.MetricCollector produced by a Factory. To add
// a new technology, implement Factory in a new package under
// internal/agent/infrastructure/collector/integration (or an external module
// compiled into a custom agent build) and call Register from init():
//
//	func init() {
//	    integration.Register("memcached", integration.FactoryFunc(func(d integration.Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
//	        if len(app.Ports) == 0 { return nil, false }
//	        return newMemcached(d.Sink, d.Status, app.Name, fmt.Sprintf("127.0.0.1:%d", app.Ports[0])), true
//	    }))
//	}
//
// Registered factories are consulted by auto-detection for every detected
// application of that kind. The core agent does not change.

// Deps are the dependencies handed to integration factories.
type Deps struct {
	Sink   telemetry.Sink
	Status *Status
}

// Factory builds an integration collector for a detected application.
// It returns false when it cannot build one automatically (e.g. credentials
// are required), in which case the app is reported as requires_integration.
type Factory interface {
	New(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool)
}

// FactoryFunc adapts a function to Factory.
type FactoryFunc func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool)

// New implements Factory.
func (f FactoryFunc) New(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
	return f(d, app)
}

var (
	regMu     sync.RWMutex
	factories = map[string]Factory{}
)

// Register adds a factory for an application kind.
func Register(kind string, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	factories[kind] = f
}

// Kinds returns registered kinds.
func Kinds() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(factories))
	for k := range factories {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func lookup(kind string) (Factory, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	f, ok := factories[kind]
	return f, ok
}

// Built-in auto-detection factories. Only endpoints that need no credentials
// are attempted automatically; others require explicit configuration.
func init() {
	Register("nginx", FactoryFunc(func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
		if app.Deployment != "host" {
			return nil, false
		}
		port := firstPort(app.Ports, 80)
		return NewNginx(d.Sink, d.Status, app.Name+"-auto", fmt.Sprintf("http://127.0.0.1:%d/nginx_status", port)), true
	}))
	Register("redis", FactoryFunc(func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
		if app.Deployment != "host" {
			return nil, false
		}
		return NewRedis(d.Sink, d.Status, app.Name+"-auto", "127.0.0.1:"+strconv.Itoa(int(firstPort(app.Ports, 6379))), "OBSERVEPILOT_REDIS_PASSWORD", false), true
	}))
	Register("rabbitmq", FactoryFunc(func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
		if app.Deployment != "host" {
			return nil, false
		}
		return NewPrometheusScraper(d.Sink, d.Status, PrometheusOptions{Name: app.Name + "-auto", Kind: "rabbitmq", URL: "http://127.0.0.1:15692/metrics"}), true
	}))
	Register("minio", FactoryFunc(func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
		if app.Deployment != "host" {
			return nil, false
		}
		return NewPrometheusScraper(d.Sink, d.Status, PrometheusOptions{Name: app.Name + "-auto", Kind: "minio",
			URL: fmt.Sprintf("http://127.0.0.1:%d/minio/v2/metrics/cluster", firstPort(app.Ports, 9000)), BearerEnv: "OBSERVEPILOT_MINIO_TOKEN"}), true
	}))
	Register("prometheus", FactoryFunc(func(d Deps, app resource.AppServiceInfo) (collector.MetricCollector, bool) {
		if app.Kind != "prometheus" || app.Deployment != "host" {
			return nil, false
		}
		return NewPrometheusScraper(d.Sink, d.Status, PrometheusOptions{Name: app.Name + "-auto", Kind: "prometheus",
			URL: fmt.Sprintf("http://127.0.0.1:%d/metrics", firstPort(app.Ports, 9090)), Allow: []string{`^prometheus_(target|tsdb_head_series|build_info|notifications|rule_evaluation_failures)`}}), true
	}))
	// postgresql / mysql: require an exporter + credentials → explicit config.
}

// AutoDetector registers integration collectors for newly detected applications.
type AutoDetector struct {
	deps     Deps
	register func(c collector.MetricCollector, interval time.Duration) error
	interval time.Duration

	mu   sync.Mutex
	done map[string]bool
}

// NewAutoDetector creates the detector. register adds a collector to the scheduler.
func NewAutoDetector(deps Deps, interval time.Duration, register func(collector.MetricCollector, time.Duration) error) *AutoDetector {
	return &AutoDetector{deps: deps, register: register, interval: interval, done: map[string]bool{}}
}

// Reconcile examines detected applications and starts integrations for new ones.
func (a *AutoDetector) Reconcile(apps []resource.AppServiceInfo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, app := range apps {
		if app.Integration == "" {
			continue
		}
		key := app.Kind + "/" + app.Deployment + "/" + app.Name
		if a.done[key] {
			continue
		}
		a.done[key] = true
		if a.deps.Status.Configured(app.Kind) {
			continue // explicitly configured integration exists
		}
		f, ok := lookup(app.Kind)
		if !ok {
			continue
		}
		c, ok := f.New(a.deps, app)
		if !ok {
			continue
		}
		a.deps.Status.Declare(app.Kind, app.Name+"-auto", true)
		_ = a.register(c, a.interval)
	}
}

func firstPort(ports []uint32, def uint32) uint32 {
	for _, p := range ports {
		if p == def {
			return p
		}
	}
	if len(ports) > 0 {
		return ports[0]
	}
	return def
}
