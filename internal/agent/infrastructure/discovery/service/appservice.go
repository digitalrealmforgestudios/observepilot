package service

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Signature identifies a well-known application.
type Signature struct {
	Kind        string
	Processes   []string // exact process names
	Images      []string // container image name fragments
	Ports       []uint32
	Integration string // integration able to collect deep metrics
}

// Signatures of applications listed in AGENTS.md §1.1 / §7.
var Signatures = []Signature{
	{Kind: "nginx", Processes: []string{"nginx"}, Images: []string{"nginx"}, Ports: []uint32{80, 443}, Integration: "nginx"},
	{Kind: "apache", Processes: []string{"httpd", "apache2"}, Images: []string{"httpd"}, Integration: "prometheus"},
	{Kind: "haproxy", Processes: []string{"haproxy"}, Images: []string{"haproxy"}, Integration: "prometheus"},
	{Kind: "postgresql", Processes: []string{"postgres", "postmaster"}, Images: []string{"postgres", "postgis", "timescale"}, Ports: []uint32{5432}, Integration: "postgres"},
	{Kind: "mysql", Processes: []string{"mysqld", "mariadbd"}, Images: []string{"mysql", "mariadb"}, Ports: []uint32{3306}, Integration: "mysql"},
	{Kind: "redis", Processes: []string{"redis-server", "valkey-server"}, Images: []string{"redis", "valkey"}, Ports: []uint32{6379}, Integration: "redis"},
	{Kind: "rabbitmq", Processes: []string{"rabbitmq-server"}, Images: []string{"rabbitmq"}, Ports: []uint32{5672, 15672}, Integration: "rabbitmq"},
	{Kind: "minio", Processes: []string{"minio"}, Images: []string{"minio/minio", "minio"}, Ports: []uint32{9000}, Integration: "minio"},
	{Kind: "elasticsearch", Images: []string{"elasticsearch", "opensearch"}, Ports: []uint32{9200}, Integration: "prometheus"},
	{Kind: "kafka", Images: []string{"kafka", "redpanda"}, Ports: []uint32{9092}, Integration: "prometheus"},
	{Kind: "mongodb", Processes: []string{"mongod"}, Images: []string{"mongo"}, Ports: []uint32{27017}, Integration: "prometheus"},
	{Kind: "memcached", Processes: []string{"memcached"}, Images: []string{"memcached"}, Ports: []uint32{11211}, Integration: "prometheus"},
	{Kind: "prometheus", Processes: []string{"prometheus"}, Images: []string{"prom/prometheus"}, Ports: []uint32{9090}, Integration: "prometheus"},
	{Kind: "sshd", Processes: []string{"sshd"}, Ports: []uint32{22}},
	{Kind: "cron", Processes: []string{"cron", "crond"}},
}

// ProcessSource returns current processes (name + pid).
type ProcessSource func(ctx context.Context) ([]resource.ProcessInfo, error)

// PortSource returns current listening ports.
type PortSource func(ctx context.Context) ([]resource.ListeningPortInfo, error)

// ContainerSource returns currently known containers (from the inventory).
type ContainerSource func() []resource.Resource

// IntegrationStatus reports whether an integration is configured for a kind.
type IntegrationStatus func(kind string) bool

// AppDiscovery detects well-known applications on the host or in containers.
type AppDiscovery struct {
	hostID     string
	procs      ProcessSource
	ports      PortSource
	containers ContainerSource
	configured IntegrationStatus

	mu   sync.Mutex
	last []resource.AppServiceInfo
}

// NewAppDiscovery creates the module.
func NewAppDiscovery(hostID string, procs ProcessSource, ports PortSource, containers ContainerSource, configured IntegrationStatus) *AppDiscovery {
	return &AppDiscovery{hostID: hostID, procs: procs, ports: ports, containers: containers, configured: configured}
}

// Name implements Discovery.
func (a *AppDiscovery) Name() string { return "app_service" }

// Order makes application detection run after process, port and container
// discovery in the initial pass.
func (a *AppDiscovery) Order() int { return 100 }

// Detected returns the last detection result.
func (a *AppDiscovery) Detected() []resource.AppServiceInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]resource.AppServiceInfo(nil), a.last...)
}

// Discover implements Discovery.
func (a *AppDiscovery) Discover(ctx context.Context) ([]resource.Resource, error) {
	var procs []resource.ProcessInfo
	if a.procs != nil {
		procs, _ = a.procs(ctx)
	}
	var ports []resource.ListeningPortInfo
	if a.ports != nil {
		ports, _ = a.ports(ctx)
	}
	portsByPID := map[int32][]uint32{}
	for _, p := range ports {
		if p.PID > 0 {
			portsByPID[p.PID] = appendUnique(portsByPID[p.PID], p.Port)
		}
	}

	found := map[string]*resource.AppServiceInfo{}
	for _, sig := range Signatures {
		for _, p := range procs {
			if !containsStr(sig.Processes, p.Name) {
				continue
			}
			key := sig.Kind + ":host"
			app, ok := found[key]
			if !ok {
				app = &resource.AppServiceInfo{Kind: sig.Kind, Name: sig.Kind, Deployment: "host", Integration: sig.Integration}
				found[key] = app
			}
			app.PIDs = append(app.PIDs, p.PID)
			for _, port := range portsByPID[p.PID] {
				app.Ports = appendUnique(app.Ports, port)
			}
		}
		if a.containers != nil {
			for _, c := range a.containers() {
				if c.Type != resource.TypeContainer || c.State != resource.StateRunning {
					continue
				}
				img := strings.ToLower(c.Attributes["container.image.name"])
				if !imageMatches(img, sig.Images) {
					continue
				}
				name := c.Attributes["container.name"]
				key := sig.Kind + ":docker:" + name
				found[key] = &resource.AppServiceInfo{Kind: sig.Kind, Name: name, Deployment: "docker", ContainerID: c.Attributes["container.id"], Integration: sig.Integration, Version: imageTag(img)}
			}
		}
	}

	apps := make([]resource.AppServiceInfo, 0, len(found))
	for _, app := range found {
		// A process-only container match (e.g. nginx inside docker) shows up
		// twice; the host entry is still useful because it carries PIDs.
		switch {
		case app.Integration == "":
			app.IntegrationStatus = contract.CapabilitySupported // covered by process / service monitoring
		case a.configured != nil && a.configured(app.Kind):
			app.IntegrationStatus = contract.CapabilitySupported
		default:
			app.IntegrationStatus = contract.CapabilityRequiresIntegration
		}
		sort.Slice(app.PIDs, func(i, j int) bool { return app.PIDs[i] < app.PIDs[j] })
		if len(app.PIDs) > 16 {
			app.PIDs = app.PIDs[:16]
		}
		apps = append(apps, *app)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Kind+apps[i].Name < apps[j].Kind+apps[j].Name })
	a.mu.Lock()
	a.last = apps
	a.mu.Unlock()

	out := make([]resource.Resource, 0, len(apps))
	for _, app := range apps {
		out = append(out, app.ToResource(a.hostID))
	}
	return out, nil
}

// Capabilities reports detected applications that need an integration
// for deep metrics (AGENTS.md §23 "Definition of Full Monitoring").
func (a *AppDiscovery) Capabilities(context.Context) []collector.Capability {
	var out []collector.Capability
	for _, app := range a.Detected() {
		c := collector.Capability{Name: "app:" + app.Kind + ":" + app.Name, Status: app.IntegrationStatus}
		if app.IntegrationStatus == contract.CapabilityRequiresIntegration {
			c.Detail = "detected (" + app.Deployment + "); configure the " + app.Integration + " integration for application-level metrics"
		} else {
			c.Detail = "detected (" + app.Deployment + ")"
		}
		if len(app.Ports) > 0 {
			ps := make([]string, 0, len(app.Ports))
			for _, p := range app.Ports {
				ps = append(ps, strconv.Itoa(int(p)))
			}
			c.Detail += ", ports " + strings.Join(ps, ",")
		}
		out = append(out, c)
	}
	return out
}

func imageMatches(img string, frags []string) bool {
	base := img
	if i := strings.LastIndex(base, "@"); i >= 0 {
		base = base[:i]
	}
	if i := strings.LastIndex(base, ":"); i > strings.LastIndex(base, "/") {
		base = base[:i]
	}
	for _, f := range frags {
		if base == f || strings.HasSuffix(base, "/"+f) || strings.HasPrefix(base, f+"-") || strings.Contains(base, "/"+f+"-") {
			return true
		}
		if strings.Contains(f, "/") && strings.HasSuffix(base, f) {
			return true
		}
	}
	return false
}

func imageTag(img string) string {
	if i := strings.LastIndex(img, ":"); i > strings.LastIndex(img, "/") {
		return img[i+1:]
	}
	return ""
}

func containsStr(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

func appendUnique(s []uint32, v uint32) []uint32 {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}
