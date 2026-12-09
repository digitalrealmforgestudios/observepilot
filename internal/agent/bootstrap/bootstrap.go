// Package bootstrap is the agent composition root: it builds infrastructure
// adapters and wires them into the application layer according to the
// configured mode (host, node, cluster).
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/collection"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/configuration"
	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/discovery"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
	agentruntime "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/runtime"
	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/event"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/buffer"
	diskcol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/disk"
	dockercol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/docker"
	hostcol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/host"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/integration"
	k8scol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/kubernetes"
	netcol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/network"
	proccol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/process"
	seccol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/security"
	svccol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/collector/systemd"
	infracontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/control"
	containerddisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/containerd"
	dockerdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/docker"
	fsdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/filesystem"
	hostdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/host"
	k8sdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/kubernetes"
	netdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/network"
	portdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/port"
	procdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/process"
	rtdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/runtime"
	svcdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/service"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/exporter"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/logging"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/otel"
	otlpreceiver "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/receiver/otlp"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/system"
	infratasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/tasks"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/upgrade"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/interfaces/health"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Agent is a fully wired agent.
type Agent struct {
	Runtime  *agentruntime.Runtime
	Health   *health.Server
	Receiver *otlpreceiver.Receiver
	Host     resource.HostInfo
	Identity *appcontrol.Identity
	Manager  *discovery.Manager
	closers  []func() error
	log      *zap.Logger
}

// Run runs the agent until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) error {
	if a.Health != nil {
		a.Health.Start()
	}
	if a.Receiver != nil {
		a.Receiver.Start()
	}
	err := a.Runtime.Run(ctx)
	if a.Receiver != nil {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.Receiver.Stop(sctx)
		cancel()
	}
	if a.Health != nil {
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = a.Health.Stop(sctx)
		cancel()
	}
	for i := len(a.closers) - 1; i >= 0; i-- {
		if cerr := a.closers[i](); cerr != nil {
			a.log.Debug("close error", zap.Error(cerr))
		}
	}
	return err
}

// ApplyHostRoot configures gopsutil to read host metrics from a mounted host
// root (agent running in a container / DaemonSet).
func ApplyHostRoot(root string) {
	if root == "" {
		return
	}
	for env, sub := range map[string]string{"HOST_PROC": "/proc", "HOST_SYS": "/sys", "HOST_ETC": "/etc", "HOST_VAR": "/var", "HOST_RUN": "/run", "HOST_DEV": "/dev"} {
		if os.Getenv(env) == "" {
			_ = os.Setenv(env, filepath.Join(root, sub))
		}
	}
	if os.Getenv("HOST_ROOT") == "" {
		_ = os.Setenv("HOST_ROOT", root)
	}
}

// Build wires the agent.
func Build(ctx context.Context, cfg *configuration.Config, log *zap.Logger) (*Agent, error) {
	ApplyHostRoot(cfg.Agent.HostRoot)
	version := buildinfo.Version
	if err := os.MkdirAll(cfg.Agent.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir %s: %w", cfg.Agent.DataDir, err)
	}
	a := &Agent{log: log}

	hostInfo, err := hostdisc.Probe(ctx, cfg.Agent.HostID, cfg.Agent.Hostname)
	if err != nil {
		return nil, err
	}
	a.Host = hostInfo
	hostID := hostInfo.HostID

	// --- Telemetry pipeline -------------------------------------------------
	queue, err := buffer.Open(buffer.Options{Path: filepath.Join(cfg.Agent.DataDir, "queue", "telemetry.db"),
		MaxBytes: cfg.Buffer.MaxBytes, MaxAge: cfg.Buffer.MaxAge, FullBehavior: buffer.FullBehavior(cfg.Buffer.FullBehavior)})
	if err != nil {
		return nil, err
	}
	a.closers = append(a.closers, queue.Close)
	tlsCfg, err := system.TLSConfig(cfg.Platform.TLS)
	if err != nil {
		return nil, err
	}
	httpClient := system.HTTPClient(tlsCfg, cfg.Platform.Timeout)
	userAgent := "observepilot-agent/" + version
	exp := exporter.NewOTLPHTTP(httpClient, cfg.Pipeline.Compression, userAgent)

	globalAttrs := map[string]string{
		pipeline.AttrHostID: hostID, pipeline.AttrHostName: hostInfo.Hostname, pipeline.AttrHostArch: hostInfo.KernelArch,
		pipeline.AttrOSType: hostInfo.OS, pipeline.AttrOSVersion: hostInfo.PlatformVersion,
		pipeline.AttrEnvironment: cfg.Agent.Environment, pipeline.AttrRegion: cfg.Agent.Region,
		"observepilot.agent.mode": cfg.Agent.Mode, "observepilot.agent.version": version,
	}
	if cfg.Agent.Mode == contract.AgentModeCluster {
		// The cluster collector is not a host; avoid attributing cluster data to the pod's node.
		delete(globalAttrs, pipeline.AttrHostID)
		delete(globalAttrs, pipeline.AttrHostName)
	}
	for k, v := range cfg.Agent.Labels {
		globalAttrs["observepilot.label."+k] = v
	}
	enricher := pipeline.NewEnricher(globalAttrs)
	filter, err := pipeline.NewFilterProcessor(cfg.Pipeline.IncludeMetrics, cfg.Pipeline.ExcludeMetrics)
	if err != nil {
		return nil, err
	}
	redact, err := pipeline.NewRedactionProcessor(cfg.Pipeline.RedactPatterns)
	if err != nil {
		return nil, err
	}
	if err := redact.SetPII(cfg.Pipeline.RedactPII); err != nil {
		return nil, fmt.Errorf("pipeline.redact_pii: %w", err)
	}
	guard := &pipeline.CardinalityGuard{MaxPoints: cfg.Pipeline.MaxPointsPerName}
	processors := []pipeline.Processor{&pipeline.NormalizeProcessor{MaxValueLen: cfg.Pipeline.MaxAttrValueLen}, filter, redact, guard}
	pipe := pipeline.New(log.Named("pipeline"), pipeline.Options{
		BatchSize: cfg.Pipeline.BatchSize, FlushInterval: cfg.Pipeline.FlushInterval, MaxMemoryItems: cfg.Pipeline.MaxMemoryItems,
		ExportTimeout: cfg.Pipeline.ExportTimeout, MaxBackoff: cfg.Pipeline.MaxBackoff,
	}, enricher, processors, &otel.Encoder{Version: version}, queue, exp)

	// Local OTLP receiver for instrumented applications (APM).
	if rc := cfg.Receivers.OTLP; rc.Enabled && (rc.GRPCListen != "" || rc.HTTPListen != "") {
		a.Receiver = otlpreceiver.New(log.Named("otlp-receiver"), otlpreceiver.Options{
			GRPCListen: rc.GRPCListen, HTTPListen: rc.HTTPListen, AuthToken: rc.AuthToken, MaxRequestBytes: rc.MaxRequestBytes,
			CORSOrigins: rc.CORSOrigins, Redact: redact.Redact,
			Resource: func() map[string]string {
				out := map[string]string{}
				for k, v := range enricher.Attributes() {
					switch {
					case k == pipeline.AttrHostID, k == pipeline.AttrHostName, k == pipeline.AttrHostArch, k == pipeline.AttrOSType,
						k == pipeline.AttrOSVersion, k == pipeline.AttrEnvironment, k == pipeline.AttrRegion, strings.HasPrefix(k, "observepilot.label."):
						out[k] = v
					}
				}
				return out
			},
		}, pipe)
	}

	// --- Control plane ------------------------------------------------------
	client := infracontrol.NewHTTPClient(cfg.Platform.URL, httpClient, userAgent)
	store := system.NewFileCredentialStore(cfg.Agent.DataDir)
	identity := appcontrol.NewIdentity(log.Named("identity"), client, store, system.EnrollmentToken(cfg), appcontrol.EnrollmentInfo{
		Hostname: hostInfo.Hostname, HostID: hostID, OS: hostInfo.OS, Platform: hostInfo.Platform + " " + hostInfo.PlatformVersion,
		Arch: hostInfo.KernelArch, AgentVersion: version, Mode: cfg.Agent.Mode, Labels: cfg.Agent.Labels,
	}, cfg.Platform.URL)
	a.Identity = identity

	inv := discovery.NewInventory()
	mgr := discovery.NewManager(log.Named("discovery"), inv, appcontrol.NewInventoryPublisher(client, identity), discovery.Options{
		PublishInterval: cfg.Heartbeat.InventoryInterval, FullPublishInterval: cfg.Heartbeat.FullInventoryInterval,
	})
	a.Manager = mgr
	sched := collection.NewScheduler(log.Named("collector"))
	sup := collection.NewSupervisor(log.Named("supervisor"))
	cp := logging.OpenCheckpoints(filepath.Join(cfg.Agent.DataDir, "log-checkpoints.json"))

	w := &wiring{cfg: cfg, log: log, hostID: hostID, sink: pipe, mgr: mgr, sched: sched, base: map[string]configuration.CollectorSetting{}}
	var lifecycle []agentruntime.LifecycleRegistration
	var reporters []collector.CapabilityReporter
	var onStarted []func(context.Context)
	intStatus := integration.NewStatus()
	reporters = append(reporters, intStatus)

	hostLike := cfg.Agent.Mode != contract.AgentModeCluster
	scanner := procdisc.NewScanner(5 * time.Second)

	// --- Host observability (mandatory in host / node modes) ----------------
	var rt *rtdisc.Discovery
	var appDisc *svcdisc.AppDiscovery
	if hostLike {
		w.discovery(hostdisc.NewDiscovery(hostInfo, cfg.Agent.HostID, cfg.Agent.Hostname), cfg.Discovery.Host)
		w.discovery(fsdisc.NewDiscovery(hostID), cfg.Discovery.Filesystem)
		w.discovery(netdisc.NewDiscovery(hostID), cfg.Discovery.Network)
		w.discovery(procdisc.NewDiscovery(hostID, scanner, cfg.Collectors.Process.Exclude), cfg.Discovery.Process)
		lister := svcdisc.NewLister(svcdisc.DefaultManager(), 20*time.Second)
		w.discovery(svcdisc.NewDiscovery(hostID, lister), cfg.Discovery.Service)
		listener := &portdisc.Listener{}
		w.discovery(portdisc.NewDiscovery(hostID, listener), cfg.Discovery.Port)
		endpoints := map[string]string{}
		if cfg.Collectors.Docker.Endpoint != "" {
			endpoints["docker"] = cfg.Collectors.Docker.Endpoint
		}
		rt = rtdisc.NewDiscovery(hostID, cfg.Agent.HostRoot, scanner, endpoints)
		w.discovery(rt, cfg.Discovery.Runtime)
		appDisc = svcdisc.NewAppDiscovery(hostID,
			func(ctx context.Context) ([]resource.ProcessInfo, error) {
				s, err := scanner.Scan(ctx)
				if err != nil {
					return nil, err
				}
				return s.Processes, nil
			},
			listener.List,
			func() []resource.Resource { return inv.List(resource.TypeContainer) },
			intStatus.Configured)
		w.discovery(appDisc, cfg.Discovery.AppService)
		// Re-detect applications when containers appear or disappear so
		// containerised databases / brokers are recognised immediately.
		mgr.Subscribe(event.ListenerFunc(func(ev event.ResourceEvent) {
			if ev.Resource.Type == resource.TypeContainer && ev.Kind != event.Updated {
				mgr.Trigger("app_service", "container-"+string(ev.Kind))
			}
		}))

		w.metric(hostcol.New(pipe), cfg.Collectors.Host)
		w.metric(diskcol.New(pipe), cfg.Collectors.Disk)
		w.metric(netcol.New(pipe), cfg.Collectors.Network)
		w.metric(proccol.New(pipe, scanner, hostID, cfg.Collectors.Process.TopN, cfg.Collectors.Process.Include, cfg.Collectors.Process.Exclude),
			configuration.ModuleConfig{Enabled: cfg.Collectors.Process.Enabled, Interval: cfg.Collectors.Process.Interval})
		w.metric(svccol.New(pipe, lister), cfg.Collectors.Service)

		// Security posture (Linux): checks, updates, SSH logins, exposed
		// ports and image vulnerabilities; the report goes to the platform.
		if sc := cfg.Collectors.Security; seccol.Supported() && sc.Enabled.Enabled() {
			publish := func(ctx context.Context, r contract.SecurityReport) error {
				creds, ok := identity.Current()
				if !ok {
					return nil // not enrolled yet: next run
				}
				return client.PublishSecurity(ctx, creds, r)
			}
			w.metric(seccol.New(log.Named("security"), pipe, publish, seccol.Options{
				FailedLoginWindow: sc.FailedLoginWindow, BruteForceLimit: sc.BruteForceLimit, Trivy: sc.Trivy.Enabled(), TrivyPath: sc.TrivyPath,
				DockerSocket: dockerSocketPath(cfg.Collectors.Docker.Endpoint), MaxImagesPerRun: sc.MaxImagesPerRun, ScanInterval: sc.ScanInterval,
			}), configuration.ModuleConfig{Enabled: sc.Enabled, Interval: sc.Interval})
		}
	}

	// --- Docker ---------------------------------------------------------------
	if hostLike && cfg.Collectors.Docker.Enabled.Enabled() && cfg.Discovery.Docker.Enabled.Enabled() {
		cli, err := dockerdisc.Connect(cfg.Collectors.Docker.Endpoint)
		if err != nil {
			log.Warn("docker client configuration invalid; docker observability disabled", zap.Error(err))
		} else {
			a.closers = append(a.closers, cli.Close)
			dd := dockerdisc.NewDiscovery(hostID, cli)
			w.discovery(dd, cfg.Discovery.Docker)
			w.metric(dockercol.New(pipe, cli, dd, hostID, cfg.Collectors.Docker.MaxConcurrency, cfg.Collectors.Docker.MetricLabels, cfg.Collectors.Docker.ExcludeContainers),
				configuration.ModuleConfig{Enabled: cfg.Collectors.Docker.Enabled, Interval: cfg.Collectors.Docker.Interval})
			if cfg.Collectors.Docker.Logs.Enabled() {
				dl := logging.NewDockerLogs(log.Named("docker-logs"), cli, pipe, hostID, cp, cfg.Collectors.Docker.MaxLogContainers, cfg.Collectors.Docker.LogTailOnStart)
				mgr.Subscribe(dl)
				lifecycle = append(lifecycle, agentruntime.LifecycleRegistration{Collector: dl, Kind: "log"})
				reporters = append(reporters, dl)
				onStarted = append(onStarted, func(context.Context) {
					// Attach to containers discovered before the collector started.
					go func() {
						time.Sleep(2 * time.Second)
						dl.Sync(inv.List(resource.TypeContainer))
					}()
				})
			}
		}
	}

	// --- containerd -----------------------------------------------------------
	if hostLike && cfg.Discovery.Containerd.Enabled.Enabled() {
		sock := cfg.Agent.HostRoot + cfg.Collectors.Containerd.Socket
		if _, err := os.Stat(sock); err == nil || cfg.Discovery.Containerd.Enabled.Forced() {
			w.discovery(containerddisc.NewDiscovery(hostID, sock), cfg.Discovery.Containerd)
		}
	}

	// --- Kubernetes -----------------------------------------------------------
	k8sCfg := cfg.Collectors.Kubernetes
	if k8sCfg.Enabled.Enabled() && cfg.Discovery.Kubernetes.Enabled.Enabled() {
		wantK8s := cfg.Agent.Mode != contract.AgentModeHost || k8sCfg.Enabled.Forced()
		if !wantK8s {
			// Host mode: only when credentials are available (kubeconfig / in-cluster).
			if _, err := k8sdisc.RestConfig(k8sCfg.Kubeconfig); err == nil {
				wantK8s = true
			}
		}
		if wantK8s {
			if err := w.kubernetes(ctx, &lifecycle, &reporters, cp, k8sCfg); err != nil {
				log.Warn("kubernetes observability unavailable", zap.Error(err))
			}
		}
	}

	// --- Additional logs --------------------------------------------------------
	if hostLike && cfg.Collectors.Journald.Enabled.Enabled() {
		lifecycle = append(lifecycle, agentruntime.LifecycleRegistration{Collector: logging.NewJournald(log.Named("journald"), pipe, cp, cfg.Collectors.Journald.Units), Kind: "log"})
	}
	if len(cfg.Collectors.LogFiles) > 0 {
		var srcs []logging.FileSource
		for _, lf := range cfg.Collectors.LogFiles {
			static := map[string]string{"log.source": "file", "service.name": lf.Service}
			for k, v := range lf.Attrs {
				static[k] = v
			}
			srcs = append(srcs, logging.FileSource{Glob: cfg.Agent.HostRoot + lf.Path, Format: logging.FormatPlain, Static: static})
		}
		ft := logging.NewFileTailer("file_logs", log.Named("file-logs"), pipe, cp, srcs, 500)
		lifecycle = append(lifecycle, agentruntime.LifecycleRegistration{Collector: ft, Kind: "log"})
		reporters = append(reporters, ft)
	}

	// --- Integrations (Phase 8) --------------------------------------------------
	w.integrations(intStatus)
	if appDisc != nil && cfg.Integrations.AutoDetect {
		auto := integration.NewAutoDetector(integration.Deps{Sink: pipe, Status: intStatus}, cfg.Integrations.Interval,
			func(c collector.MetricCollector, interval time.Duration) error {
				return sched.Register(collection.Registration{Collector: c, Interval: interval, Enabled: true})
			})
		mgr.Subscribe(event.ListenerFunc(func(ev event.ResourceEvent) {
			if ev.Resource.Type == resource.TypeAppService && ev.Kind != event.Removed {
				auto.Reconcile(appDisc.Detected())
			}
		}))
	}

	// --- Self-monitoring -------------------------------------------------------
	self := system.NewSelfMonitor(pipe, func() map[string]float64 {
		st := pipe.Stats()
		return map[string]float64{
			"queue.items": float64(st.Queue.Items), "queue.bytes": float64(st.Queue.Bytes), "queue.max_bytes": float64(st.Queue.MaxBytes),
			"dropped.queue": float64(st.Queue.Dropped), "dropped.memory": float64(st.DroppedMemory), "dropped.export": float64(st.DroppedExport),
			"dropped.cardinality": float64(guard.Dropped.Load()), "export.batches": float64(st.Exported), "export.retries": float64(st.ExportRetries),
			"inventory.resources": float64(inv.Len()), "pipeline.pending": float64(st.Pending),
		}
	})
	w.metric(self, cfg.Collectors.Self)

	// --- Remote configuration ---------------------------------------------------
	applier := func(rc contract.RemoteConfig) error {
		for name, base := range w.base {
			eff := configuration.ApplyOverride(base, name, &rc)
			if err := sched.Reconfigure(name, eff.Enabled, eff.Interval); err != nil {
				log.Debug("reconfigure collector", zap.String("collector", name), zap.Error(err))
			}
		}
		if err := filter.Update(cfg.Pipeline.IncludeMetrics, append(append([]string{}, cfg.Pipeline.ExcludeMetrics...), rc.ExcludeMetrics...)); err != nil {
			return err
		}
		if err := redact.Update(append(append([]string{}, cfg.Pipeline.RedactPatterns...), rc.RedactPatterns...)); err != nil {
			return err
		}
		if err := redact.SetPII(append(append([]string{}, cfg.Pipeline.RedactPII...), rc.RedactPII...)); err != nil {
			return err
		}
		upd := map[string]string{}
		if rc.Environment != "" {
			upd[pipeline.AttrEnvironment] = rc.Environment
		}
		if rc.Region != "" {
			upd[pipeline.AttrRegion] = rc.Region
		}
		for k, v := range rc.Labels {
			upd["observepilot.label."+k] = v
		}
		enricher.Set(upd)
		return nil
	}
	remote := appcontrol.NewRemoteConfigService(log.Named("config"), client, identity, applier, filepath.Join(cfg.Agent.DataDir, "remote-config.json"))

	var stream appcontrol.ControlStream = infracontrol.NewGRPCStream(log.Named("control"), tlsCfg, cfg.Platform.TLS.GRPCInsecure, version)
	taskRunner, k8sCap := buildTasks(log.Named("tasks"), cfg, w.k8sCluster)
	if k8sCap != nil {
		reporters = append(reporters, k8sCap)
	}

	up := upgrade.New(log.Named("upgrade"), cfg.Upgrade.Enabled, client, identity, httpClient, version)
	selfStats := func() (float64, uint64) {
		s := self.Snapshot()
		return s.CPUPercent, s.RSSBytes
	}

	rtm := agentruntime.New(agentruntime.Components{
		Log: log, Version: version, Mode: cfg.Agent.Mode, Hostname: hostInfo.Hostname,
		Discovery: mgr, Scheduler: sched, Supervisor: sup, Lifecycle: lifecycle, Pipeline: pipe,
		Identity: identity, Client: client, RemoteConfig: remote, Stream: stream, Tasks: taskRunner, Capabilities: reporters,
		SelfStats: selfStats, Upgrader: up, HeartbeatEvery: cfg.Heartbeat.Interval,
		OnCredentials: func(c appcontrol.Credentials) {
			ingest := c.IngestURL
			if cfg.Platform.IngestURL != "" {
				ingest = cfg.Platform.IngestURL
			}
			if ingest == "" {
				ingest = strings.TrimRight(cfg.Platform.URL, "/") + "/otlp"
			}
			exp.SetTarget(exporter.Target{BaseURL: ingest, AgentID: c.AgentID, Credential: c.Credential})
			enricher.Set(map[string]string{pipeline.AttrOrganizationID: c.OrganizationID, pipeline.AttrProjectID: c.ProjectID, pipeline.AttrAgentID: c.AgentID})
		},
		OnStarted: func(ctx context.Context) {
			for _, fn := range onStarted {
				fn(ctx)
			}
		},
	})
	a.Runtime = rtm
	_ = rt

	if cfg.Health.Enabled {
		hs, err := health.New(log.Named("health"), cfg.Health.Listen, health.Source{
			Status: rtm.Status,
			Inventory: func() []contract.Resource {
				list := inv.List()
				out := make([]contract.Resource, 0, len(list))
				for _, r := range list {
					out = append(out, appcontrol.ToContract(r))
				}
				return out
			},
			Identity: identity.Current,
		})
		if err != nil {
			return nil, err
		}
		a.Health = hs
	}
	log.Info("agent wired", zap.String("host_id", hostID), zap.String("hostname", hostInfo.Hostname), zap.String("os", goruntime.GOOS),
		zap.Strings("collectors", sched.Names()))
	return a, nil
}

// dockerSocketPath extracts the unix socket path of a Docker endpoint.
func dockerSocketPath(endpoint string) string {
	if strings.HasPrefix(endpoint, "unix://") {
		return strings.TrimPrefix(endpoint, "unix://")
	}
	return ""
}

// wiring collects registrations and remembers base settings for remote overrides.
type wiring struct {
	cfg    *configuration.Config
	log    *zap.Logger
	hostID string
	sink   *pipeline.Pipeline
	mgr    *discovery.Manager
	sched  *collection.Scheduler
	base   map[string]configuration.CollectorSetting
	// k8sCluster is the Kubernetes cluster watcher when Kubernetes is wired (identity for task capability).
	k8sCluster *k8sdisc.Cluster
}

func (w *wiring) discovery(d collector.Discovery, mc configuration.ModuleConfig) {
	if !mc.Enabled.Enabled() {
		return
	}
	if err := w.mgr.Register(discovery.Module{Discovery: d, Interval: mc.Interval, Enabled: true}); err != nil {
		w.log.Warn("register discovery", zap.Error(err))
	}
}

func (w *wiring) metric(c collector.MetricCollector, mc configuration.ModuleConfig) {
	enabled := mc.Enabled.Enabled()
	w.base[c.Name()] = configuration.CollectorSetting{Enabled: enabled, Interval: mc.Interval}
	if err := w.sched.Register(collection.Registration{Collector: c, Interval: mc.Interval, Enabled: enabled}); err != nil {
		w.log.Warn("register collector", zap.Error(err))
	}
}

func (w *wiring) kubernetes(ctx context.Context, lifecycle *[]agentruntime.LifecycleRegistration, reporters *[]collector.CapabilityReporter, cp *logging.Checkpoints, k configuration.KubernetesConfig) error {
	cs, restCfg, err := k8sdisc.NewClientset(k.Kubeconfig)
	if err != nil {
		return err
	}
	nodeName := k.NodeName
	if nodeName == "" {
		nodeName = os.Getenv("NODE_NAME")
	}
	mode := w.cfg.Agent.Mode
	scope := ""
	if mode == contract.AgentModeNode {
		if nodeName == "" {
			return errors.New("node mode requires collectors.kubernetes.node_name or NODE_NAME")
		}
		scope = nodeName
	}
	if mode == contract.AgentModeHost && nodeName == "" {
		// Single-agent mode: when this host is itself a node of the cluster,
		// also collect node-level data (kubelet stats, pod log files).
		hn, _ := os.Hostname()
		if n, err := k8sdisc.DetectLocalNode(ctx, cs, w.cfg.Agent.Hostname, hn); err != nil {
			w.log.Warn("kubernetes: could not detect whether this host is a node; node-level collection skipped", zap.Error(err))
		} else if n != "" {
			nodeName = n
			w.log.Info("kubernetes: this host is a cluster node; collecting kubelet stats and pod logs", zap.String("node", n))
		}
	}
	cluster := k8sdisc.NewCluster(cs, k.ClusterName, scope, k.ReconcileInterval)
	w.k8sCluster = cluster
	w.discovery(k8sdisc.NewDiscovery(cluster), configuration.ModuleConfig{Enabled: configuration.ToggleTrue, Interval: k.ReconcileInterval})
	if mode != contract.AgentModeNode {
		w.metric(k8scol.NewStateCollector(w.sink, cluster, k.MetricLabels), configuration.ModuleConfig{Enabled: configuration.ToggleTrue, Interval: k.Interval})
		if k.Events {
			cluster.OnEvent(k8scol.EventsToLogs(w.sink, cluster))
		}
	}
	if nodeName == "" {
		return nil
	}
	clusterInfo := func() (string, string) { uid, name, _ := cluster.Info(); return uid, name }
	url := k.KubeletURL
	if url == "" && os.Getenv("NODE_IP") != "" {
		url = "https://" + os.Getenv("NODE_IP") + ":10250"
	}
	if mode == contract.AgentModeHost {
		if url == "" {
			url = "https://127.0.0.1:10250"
		}
		ks, err := k8scol.NewKubeletStatsFromREST(w.sink, url, restCfg, k.KubeletInsecure, clusterInfo)
		if err != nil {
			w.log.Warn("kubernetes: kubelet stats unavailable", zap.Error(err))
		} else {
			w.metric(ks, configuration.ModuleConfig{Enabled: configuration.ToggleTrue, Interval: k.Interval})
		}
	} else {
		w.metric(k8scol.NewKubeletStats(w.sink, url, k.TokenFile, k.KubeletInsecure, clusterInfo), configuration.ModuleConfig{Enabled: configuration.ToggleTrue, Interval: k.Interval})
	}
	if k.Logs.Enabled() {
		root := w.cfg.Agent.HostRoot + k.PodLogPath
		if _, err := os.Stat(root); err != nil && mode == contract.AgentModeHost && !k.Logs.Forced() {
			w.log.Info("kubernetes: pod log directory not found; pod log collection skipped", zap.String("path", root))
			return nil
		}
		ft := logging.NewFileTailer("kubernetes_logs", w.log.Named("pod-logs"), w.sink, cp, []logging.FileSource{k8scol.PodLogSource(root, cluster, nodeName)}, 2000)
		*lifecycle = append(*lifecycle, agentruntime.LifecycleRegistration{Collector: ft, Kind: "log"})
		*reporters = append(*reporters, ft)
	}
	return nil
}

func (w *wiring) integrations(st *integration.Status) {
	ic := w.cfg.Integrations
	interval := func(d time.Duration) time.Duration {
		if d > 0 {
			return d
		}
		return ic.Interval
	}
	reg := func(c collector.MetricCollector, kind, name string, iv time.Duration) {
		st.Declare(kind, name, false)
		w.metric(c, configuration.ModuleConfig{Enabled: configuration.ToggleTrue, Interval: interval(iv)})
	}
	for kind, targets := range map[string][]configuration.PrometheusTarget{
		"prometheus": ic.Prometheus, "postgres": ic.Postgres, "mysql": ic.MySQL, "rabbitmq": ic.RabbitMQ, "minio": ic.MinIO,
	} {
		for _, t := range targets {
			reg(integration.NewPrometheusScraper(w.sink, st, integration.PrometheusOptions{Name: t.Name, Kind: kind, URL: t.URL, BearerEnv: t.BearerEnv,
				Labels: t.Labels, Allow: t.MetricAllow, MaxSeries: t.MaxSeries}), kind, t.Name, t.Interval)
		}
	}
	for _, t := range ic.Nginx {
		reg(integration.NewNginx(w.sink, st, t.Name, t.URL), "nginx", t.Name, 0)
	}
	for _, t := range ic.Redis {
		reg(integration.NewRedis(w.sink, st, t.Name, t.Address, t.PasswordEnv, t.TLS), "redis", t.Name, 0)
	}
	for _, p := range ic.Probes.HTTP {
		reg(&integration.HTTPProbe{ID: p.Name, URL: p.URL, Method: p.Method, Contains: p.ExpectContains, Expect: p.ExpectStatus, Timeout: p.Timeout, Insecure: p.InsecureTLS, Sink: w.sink, Status: st}, "probe-http", p.Name, p.Interval)
	}
	for _, p := range ic.Probes.TCP {
		reg(&integration.TCPProbe{ID: p.Name, Address: p.Address, Timeout: p.Timeout, Sink: w.sink, Status: st}, "probe-tcp", p.Name, p.Interval)
	}
	for _, p := range ic.Probes.TLS {
		reg(&integration.TLSProbe{ID: p.Name, Address: p.Address, ServerName: p.ServerName, Timeout: p.Timeout, Sink: w.sink, Status: st}, "probe-tls", p.Name, p.Interval)
	}
	for _, p := range ic.Probes.DNS {
		reg(&integration.DNSProbe{ID: p.Name, Host: p.Host, Server: p.Server, Type: p.Type, Timeout: p.Timeout, Sink: w.sink, Status: st}, "probe-dns", p.Name, p.Interval)
	}
}

// buildTasks registers the on-demand task handlers for the agent mode.
// Write actions stay disabled unless enabled in the local agent.yaml.
// Kubernetes tasks are served by every agent that can reach the Kubernetes
// API except node agents (one host agent is enough to operate a cluster).
func buildTasks(log *zap.Logger, cfg *configuration.Config, cluster *k8sdisc.Cluster) (*apptasks.Runner, collector.CapabilityReporter) {
	r := apptasks.NewRunner(log, cfg.Agent.Mode, cfg.Actions, cfg.Actions.Enabled, cfg.Actions.Allow)
	if cfg.Agent.Mode != contract.AgentModeCluster {
		fw := infratasks.NewFirewall(cfg.Agent.HostRoot, cfg.Actions.Allows(contract.ActionGroupFirewall))
		r.Register(infratasks.NewDockerInspect(cfg.Collectors.Docker.Endpoint), infratasks.NewNetConnections(), fw.Status(), fw.Rule(), fw.State())
	}
	k8sCfg := cfg.Collectors.Kubernetes
	if cfg.Agent.Mode == contract.AgentModeNode || !k8sCfg.Enabled.Enabled() {
		return r, nil
	}
	restCfg, err := k8sdisc.RestConfig(k8sCfg.Kubeconfig)
	if err != nil {
		if cfg.Agent.Mode == contract.AgentModeCluster {
			log.Warn("kubernetes tasks unavailable", zap.Error(err))
		}
		return r, nil // host without Kubernetes credentials: nothing to report
	}
	secrets := cfg.Actions.Allows(contract.ActionGroupKubernetesSecrets)
	capRep := &k8sAPICapability{cluster: cluster, name: k8sCfg.ClusterName, actions: cfg.Actions.Allows(contract.ActionGroupKubernetes), secrets: secrets}
	k, err := infratasks.NewKubernetes(restCfg)
	if err != nil {
		log.Warn("kubernetes tasks unavailable", zap.Error(err))
		capRep.err = err
		return r, capRep
	}
	r.Register(k.EnableSecrets(secrets).Handlers()...)
	return r, capRep
}

// k8sAPICapability tells the platform this agent serves Kubernetes tasks
// and for which cluster (the dashboard routes YAML / actions by cluster).
type k8sAPICapability struct {
	cluster *k8sdisc.Cluster
	name    string
	actions bool
	secrets bool
	err     error
}

func (c *k8sAPICapability) Capabilities(context.Context) []collector.Capability {
	if c.err != nil {
		return []collector.Capability{{Name: contract.CapabilityK8sAPI, Status: contract.CapabilityError, Detail: c.err.Error()}}
	}
	uid, name := "", c.name
	if c.cluster != nil {
		if u, n, _ := c.cluster.Info(); n != "" {
			uid, name = u, n
		}
	}
	if name == "" {
		name = "kubernetes"
	}
	detail := "Kubernetes API tasks for cluster " + name + " (read-only; write actions disabled in agent.yaml)"
	if c.actions {
		detail = "Kubernetes API tasks for cluster " + name + " (write actions enabled)"
	}
	return []collector.Capability{{Name: contract.CapabilityK8sAPI, Status: contract.CapabilitySupported, Detail: detail,
		Attributes: map[string]string{"cluster_name": name, "cluster_uid": uid, "actions": strconv.FormatBool(c.actions), "secrets": strconv.FormatBool(c.secrets)}}}
}
