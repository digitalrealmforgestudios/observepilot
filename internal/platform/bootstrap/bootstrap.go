// Package bootstrap is the Platform API composition root.
package bootstrap

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	alertapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/alert"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/apm"
	assistantapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/assistant"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/audit"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	dashboardapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/dashboard"
	finopsapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/finops"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/ingest"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/inventory"
	orgapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	securityapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/security"
	serverapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/telemetry"
	terminalapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/terminal"
	controlgrpc "github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/grpc"
	httpdelivery "github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/delivery/http/handler"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/assistant/openai"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/auth/keycloak"
	redisinfra "github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/cache/redis"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/configuration"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/messaging"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/notify"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/memory"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/postgres"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/loki"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/otlpforward"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/tempo"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/telemetry/victoriametrics"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/recording"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/secretbox"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/terminal/sshclient"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// App is the wired platform.
type App struct {
	cfg     *configuration.Config
	log     *zap.Logger
	store   port.Store
	handler *handler.Handler
	control *controlgrpc.ControlServer
	agents  *agentapp.Service
	alerts  *alertapp.Service
	inv     *inventory.Service
	locker  port.Locker
	term    *terminalapp.Service
	ingest  *ingest.Service
	closers []func() error
}

// Handler exposes the HTTP handler (tests).
func (a *App) Handler() *handler.Handler { return a.handler }

// Build wires all components.
func Build(ctx context.Context, cfg *configuration.Config, log *zap.Logger) (*App, error) {
	now := func() time.Time { return time.Now().UTC() }
	app := &App{cfg: cfg, log: log}

	// Metadata store.
	var store port.Store
	switch cfg.Storage.Driver {
	case "memory":
		log.Warn("using in-memory storage: data is lost on restart (development only)")
		store = memory.New()
	default:
		s, err := postgres.Open(ctx, postgres.Options{DSN: cfg.Storage.PostgresDSN, MaxOpenConns: cfg.Storage.MaxConns, MaxIdleConns: cfg.Storage.MaxConns / 2, ConnMaxLifetime: 30 * time.Minute})
		if err != nil {
			return nil, err
		}
		store = s
	}
	app.store = store
	app.closers = append(app.closers, store.Close)

	// Short-lived state (Redis) or single-process fallback.
	var presence port.Presence
	var limiter port.RateLimiter
	var locker port.Locker
	var bus port.Bus
	checks := map[string]func() error{"database": func() error {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return store.Ping(c)
	}}
	if cfg.Redis.URL != "" {
		rc, err := redisinfra.New(ctx, cfg.Redis.URL)
		if err != nil {
			return nil, err
		}
		presence, limiter, locker, bus = rc, rc, rc, rc
		app.closers = append(app.closers, rc.Close)
		checks["redis"] = func() error {
			c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return rc.Ping(c)
		}
	} else {
		local := messaging.NewLocal()
		presence, limiter, locker, bus = local, local, local, local
		log.Info("redis not configured; using single-process presence / bus (no HA)")
	}
	app.locker = locker

	// Human authentication.
	var verifier port.TokenVerifier
	if cfg.Auth.Mode == "dev" {
		log.Warn("auth.mode=dev: a static development token is accepted; never use in production")
		verifier = keycloak.Static{Token: cfg.Auth.DevToken, Claims: port.Claims{Subject: "dev-admin", Email: "admin@localhost", Name: "Development Admin"}}
	} else {
		// Keycloak often starts after the API (same compose project or a
		// restart of the shared instance): retry discovery for a while.
		var (
			v   *keycloak.Verifier
			err error
		)
		deadline := time.Now().Add(2 * time.Minute)
		for {
			v, err = keycloak.New(ctx, cfg.Auth.Issuer, cfg.Auth.Discovery, cfg.Auth.Audiences)
			if err == nil || time.Now().After(deadline) {
				break
			}
			log.Warn("waiting for the identity provider", zap.String("issuer", cfg.Auth.Issuer), zap.Error(err))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
		if err != nil {
			return nil, err
		}
		verifier = v
	}

	// Bootstrap tenant.
	org, proj, err := auth.EnsureBootstrap(ctx, store, cfg.Bootstrap.Organization, cfg.Bootstrap.Project, now())
	if err != nil {
		return nil, fmt.Errorf("bootstrap tenant: %w", err)
	}
	if cfg.Auth.Mode == "dev" {
		_ = store.Orgs.AddMember(ctx, organization.Membership{OrganizationID: org.ID, UserID: "dev-admin", Role: organization.RoleOwner, CreatedAt: now()})
	}

	// Telemetry stores.
	metrics := victoriametrics.New(cfg.Telemetry.VictoriaMetricsURL, 30*time.Second)
	logs := loki.New(cfg.Telemetry.LokiURL, 30*time.Second)
	checks["victoriametrics"] = func() error {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return metrics.Ping(c)
	}
	checks["loki"] = func() error {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return logs.Ping(c)
	}
	var traceStore port.TraceStore
	if tc := tempo.New(cfg.Telemetry.TempoURL, 60*time.Second); tc != nil {
		traceStore = tc
		checks["tempo"] = func() error {
			c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return tc.Ping(c)
		}
	} else {
		log.Info("telemetry.tempo_url not set: APM trace search is disabled (RED metrics still work)")
	}
	var fwd port.TelemetryForwarder = otlpforward.Discard{}
	if cfg.Ingest.CollectorURL != "" {
		fwd = otlpforward.New(cfg.Ingest.CollectorURL, 15*time.Second)
	} else {
		log.Warn("ingest.collector_url not set: OTLP payloads are validated but discarded")
	}

	// Use cases.
	auditSvc := audit.NewService(store.Audit, log.Named("audit"), now)
	authSvc := auth.NewService(store, verifier, now)
	if cfg.Bootstrap.AutoJoin {
		authSvc.BootstrapOrg, authSvc.FirstUserOwner = cfg.Bootstrap.Organization, cfg.Bootstrap.FirstUserOwner
	}
	agentSvc := agentapp.NewService(store, presence, bus, auditSvc, log.Named("agents"), now, agentapp.Options{
		PublicURL: cfg.HTTP.PublicURL, IngestURL: cfg.Ingest.PublicURL, ControlGRPCAddress: cfg.GRPC.PublicAddress, HeartbeatInterval: 30 * time.Second,
	})
	alertSvc := alertapp.NewService(store, metrics, notify.New(cfg.HTTP.PublicURL), locker, auditSvc, log.Named("alerts"), now).WithLogs(logs)
	alertapp.SetLogQLScoper(telemetry.ScopeLogQL)
	invSvc := inventory.NewService(store, now)
	app.agents, app.alerts, app.inv = agentSvc, alertSvc, invSvc

	if cfg.Bootstrap.DefaultRules {
		if rules, _ := store.Alerts.ListRules(ctx, org.ID, proj.ID); len(rules) == 0 {
			sys := auth.WithPrincipal(ctx, auth.Principal{Memberships: map[string]organization.Role{org.ID: organization.RoleOwner}})
			for _, r := range alertapp.DefaultRules(proj.ID) {
				if _, err := alertSvc.CreateRule(sys, r); err != nil {
					log.Warn("default rule", zap.String("rule", r.Name), zap.Error(err))
				}
			}
		}
	}

	taskSvc := agentapp.NewTaskService(store, bus, auditSvc, log.Named("tasks"), now)
	termSvc, termOpts, err := buildTerminal(cfg, store, auditSvc, log.Named("terminal"), now)
	if err != nil {
		return nil, err
	}
	app.term = termSvc
	ingestSvc := ingest.NewService(fwd, limiter, store, cfg.Ingest.MaxBytes)
	app.ingest = ingestSvc
	apmSvc := apm.NewService(metrics, traceStore, logs, store, apm.Options{IngestHTTP: cfg.Ingest.PublicURL, IngestGRPC: cfg.Ingest.GRPCPublicAddress}, now)
	telemetrySvc := telemetry.NewService(metrics, logs, now)
	securitySvc := securityapp.NewService(store, now)
	finopsSvc := finopsapp.NewService(metrics, store, now)
	var assistantModel port.AssistantModel
	if ac := cfg.Assistant; ac.Enabled() {
		assistantModel = openai.New(openai.Options{Host: ac.Host, APIKey: ac.APIKey, Model: ac.Model, MaxIterations: ac.MaxIterations,
			Timeout: ac.Timeout, Headers: ac.Headers})
		log.Info("AI assistant enabled", zap.String("endpoint", openai.Endpoint(ac.Host)), zap.String("model", ac.Model))
	}
	assistantSvc := assistantapp.NewService(assistantModel, assistantapp.Deps{Store: store, Telemetry: telemetrySvc, APM: apmSvc, Alerts: alertSvc,
		Security: securitySvc, FinOps: finopsSvc}, auditSvc, now)
	app.handler = &handler.Handler{
		Assistant: assistantSvc,
		APM:       apmSvc, IngestKeys: ingest.NewKeyService(store, ingestSvc.Keys(), auditSvc, now),
		Dashboards: dashboardapp.NewService(store, auditSvc, now),
		Security:   securitySvc,
		FinOps:     finopsSvc,
		Tasks:      taskSvc,
		Log:        log, Store: store, Auth: authSvc, Orgs: orgapp.NewService(store, auditSvc, now), Agents: agentSvc,
		Servers: serverapp.NewService(store, auditSvc, now), Inventory: invSvc, Telemetry: telemetrySvc,
		Alerts: alertSvc, Audit: auditSvc, Ingest: ingestSvc,
		Terminal: termSvc, TerminalOpts: termOpts,
		AuthInfo: handler.AuthInfo{Mode: cfg.Auth.Mode, Issuer: cfg.Auth.Issuer, CLIClientID: cfg.Auth.CLIClient, WebClientID: cfg.Auth.WebClient},
		Version:  buildinfo.Version, Checks: checks, Now: now,
	}
	app.control = controlgrpc.NewControlServer(log.Named("control"), agentSvc, taskSvc, bus)
	log.Info("platform wired", zap.String("organization", org.Slug), zap.String("project", proj.Slug), zap.String("storage", cfg.Storage.Driver))
	return app, nil
}

// Run serves the control plane, data plane and gRPC stream and runs
// background jobs until ctx is cancelled.
func (a *App) Run(ctx context.Context) error {
	cfg, log := a.cfg, a.log
	cp := httpdelivery.NewControlPlane(a.handler, log.Named("http"), httpdelivery.Options{CORSOrigins: cfg.HTTP.CORSOrigins, StaticDir: cfg.HTTP.StaticDir})
	dp := httpdelivery.NewDataPlane(a.handler, log.Named("ingest"), cfg.Ingest.CORSOrigins)

	servers := []*http.Server{
		{Addr: cfg.HTTP.Listen, Handler: cp, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second},
		{Addr: cfg.Ingest.Listen, Handler: dp, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second},
	}
	errCh := make(chan error, 4)
	for i, s := range servers {
		s := s
		tlsCert, tlsKey := "", ""
		if i == 0 {
			tlsCert, tlsKey = cfg.HTTP.TLSCert, cfg.HTTP.TLSKey
		}
		go func() {
			log.Info("listening", zap.String("addr", s.Addr))
			var err error
			if tlsCert != "" {
				err = s.ListenAndServeTLS(tlsCert, tlsKey)
			} else {
				err = s.ListenAndServe()
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	var gopts []grpc.ServerOption
	if cfg.GRPC.TLSCert != "" {
		cert, err := tls.LoadX509KeyPair(cfg.GRPC.TLSCert, cfg.GRPC.TLSKey)
		if err != nil {
			return err
		}
		gopts = append(gopts, grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})))
	}
	gs := controlgrpc.NewGRPCServer(a.control, gopts...)
	lis, err := net.Listen("tcp", cfg.GRPC.Listen)
	if err != nil {
		return err
	}
	go func() {
		log.Info("grpc control stream listening", zap.String("addr", cfg.GRPC.Listen))
		if err := gs.Serve(lis); err != nil {
			errCh <- err
		}
	}()
	// OTLP/gRPC receiver of the data plane (applications with an ingestion key).
	var otlpGS *grpc.Server
	if cfg.Ingest.GRPCListen != "" {
		otlpGS = grpc.NewServer(append(gopts, grpc.MaxRecvMsgSize(cfg.Ingest.MaxBytes))...)
		controlgrpc.NewOTLPServer(a.agents, a.ingest).Register(otlpGS)
		olis, err := net.Listen("tcp", cfg.Ingest.GRPCListen)
		if err != nil {
			return fmt.Errorf("otlp grpc listen %s: %w", cfg.Ingest.GRPCListen, err)
		}
		go func() {
			log.Info("OTLP gRPC ingest listening", zap.String("addr", cfg.Ingest.GRPCListen))
			if err := otlpGS.Serve(olis); err != nil {
				errCh <- err
			}
		}()
		defer otlpGS.GracefulStop()
	}
	go func() { _ = a.control.Run(ctx) }()
	go a.alerts.RunEvaluator(ctx, cfg.Alerting.EvaluationInterval)
	go a.jobs(ctx)

	select {
	case <-ctx.Done():
	case err := <-errCh:
		log.Error("server failed", zap.Error(err))
		return a.shutdown(servers, gs, err)
	}
	return a.shutdown(servers, gs, nil)
}

func (a *App) shutdown(servers []*http.Server, gs *grpc.Server, cause error) error {
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(sctx)
	}
	done := make(chan struct{})
	go func() { gs.GracefulStop(); close(done) }()
	select {
	case <-done:
	case <-sctx.Done():
		gs.Stop()
	}
	for i := len(a.closers) - 1; i >= 0; i-- {
		_ = a.closers[i]()
	}
	a.log.Info("platform stopped")
	return cause
}

// jobs runs periodic maintenance: stale-heartbeat detection and retention.
func (a *App) jobs(ctx context.Context) {
	stale := time.NewTicker(30 * time.Second)
	defer stale.Stop()
	retention := time.NewTicker(time.Hour)
	defer retention.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stale.C:
			if ok, _ := a.locker.TryLock(ctx, "stale-detector", time.Minute); ok {
				if n, err := a.agents.DetectStale(ctx); err != nil {
					a.log.Warn("stale detection failed", zap.Error(err))
				} else if n > 0 {
					a.log.Info("agents marked offline", zap.Int("count", n))
				}
			}
		case <-retention.C:
			if ok, _ := a.locker.TryLock(ctx, "retention", 2*time.Hour); ok {
				if n, err := a.inv.Purge(ctx, a.cfg.Retention.RemovedResourcesDays); err == nil && n > 0 {
					a.log.Info("purged removed resources", zap.Int("count", n))
				}
				if n, err := a.store.Audit.PurgeBefore(ctx, time.Now().AddDate(0, 0, -a.cfg.Retention.AuditDays)); err == nil && n > 0 {
					a.log.Info("purged audit logs", zap.Int("count", n))
				}
				if days := a.cfg.Terminal.RetentionDays; days > 0 {
					if n, err := a.term.Purge(ctx, time.Now().AddDate(0, 0, -days)); err == nil && n > 0 {
						a.log.Info("purged terminal sessions", zap.Int("count", n))
					}
				}
			}
		}
	}
}

// buildTerminal wires the web SSH terminal. Without terminal.encryption_key
// the service is created disabled and its endpoints answer 503.
func buildTerminal(cfg *configuration.Config, store port.Store, a *audit.Service, log *zap.Logger, now port.Clock) (*terminalapp.Service, handler.TerminalOptions, error) {
	tc := cfg.Terminal
	opts := handler.TerminalOptions{IdleTimeout: tc.IdleTimeout, MaxDuration: tc.MaxDuration, Record: tc.Record}
	for _, o := range cfg.HTTP.CORSOrigins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			opts.OriginPatterns = append(opts.OriginPatterns, u.Host)
		}
	}
	var box port.SecretBox
	if tc.EncryptionKey != "" {
		key, err := secretbox.ParseKey(tc.EncryptionKey)
		if err != nil {
			return nil, opts, err
		}
		b, err := secretbox.New(key)
		if err != nil {
			return nil, opts, err
		}
		box = b
	} else {
		log.Info("web terminal disabled: terminal.encryption_key is not set")
	}
	var rec port.RecordingStore
	if tc.Record && tc.RecordingsDir != "" {
		rec = recording.FS{Dir: tc.RecordingsDir}
	} else {
		opts.Record = false
	}
	svc := terminalapp.NewService(store, box, sshclient.Dialer{}, rec, a, log, now, terminalapp.Options{
		WebSocketBase: firstNonEmptyStr(tc.WebSocketURL, cfg.HTTP.PublicURL), TicketTTL: time.Minute, DialTimeout: tc.DialTimeout,
		Record: opts.Record, MaxRecordingBytes: tc.MaxRecordingBytes,
	})
	return svc, opts, nil
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ensure contract import is used for documentation of response types.
var _ = contract.Health{}
