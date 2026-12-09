// Command observe-agent is the ObservePilot server agent.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	hostagent "github.com/digitalrealmforgestudios/observepilot/deployments/kubernetes/host-agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/configuration"
	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/bootstrap"
	infracontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/control"
	hostdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/host"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/system"
	agentservice "github.com/digitalrealmforgestudios/observepilot/internal/agent/interfaces/service"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/logger"
)

func main() {
	if err := rootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

func defaultConfigPath() string {
	if p := os.Getenv("OBSERVEPILOT_CONFIG"); p != "" {
		return p
	}
	switch {
	case fileExists("/etc/observepilot/agent.yaml"):
		return "/etc/observepilot/agent.yaml"
	case fileExists("configs/agent/agent.yaml"):
		return "configs/agent/agent.yaml"
	}
	return ""
}

func rootCmd() *cobra.Command {
	var configFile string
	root := &cobra.Command{
		Use:           "observe-agent",
		Short:         "ObservePilot agent — discover and monitor everything on this server",
		SilenceUsage:  true,
		SilenceErrors: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAgent(configFile)
		},
	}
	root.PersistentFlags().StringVarP(&configFile, "config", "c", defaultConfigPath(), "path to agent.yaml")

	root.AddCommand(&cobra.Command{
		Use:   "run",
		Short: "Run the agent in the foreground or under the service manager",
		RunE:  func(cmd *cobra.Command, args []string) error { return runAgent(configFile) },
	})
	root.AddCommand(versionCmd(), enrollCmd(&configFile), discoverCmd(&configFile), statusCmd(&configFile), serviceCmd(&configFile), configCmd(&configFile), kubernetesCmd())
	return root
}

func loadConfig(path string) (*configuration.Config, *zap.Logger, error) {
	cfg, err := system.LoadConfig(path)
	if err != nil {
		return nil, nil, err
	}
	log, err := logger.New(cfg.Log, "agent")
	if err != nil {
		return nil, nil, err
	}
	return cfg, log, nil
}

// runAgent runs until SIGINT/SIGTERM. SIGHUP reloads the configuration by
// rebuilding the agent (collectors restart independently, the persistent
// queue and credentials survive).
func runAgent(configFile string) error {
	if !agentservice.Interactive() {
		svc, err := agentservice.New(configFile, func(ctx context.Context) error { return runLoop(ctx, configFile) })
		if err != nil {
			return err
		}
		return svc.Run()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runLoop(ctx, configFile)
}

func runLoop(ctx context.Context, configFile string) error {
	hup := make(chan os.Signal, 1)
	notifyReload(hup)
	for {
		cfg, log, err := loadConfig(configFile)
		if err != nil {
			return err
		}
		agent, err := bootstrap.Build(ctx, cfg, log)
		if err != nil {
			log.Error("agent initialisation failed", zap.Error(err))
			return err
		}
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- agent.Run(runCtx) }()
		select {
		case <-ctx.Done():
			cancel()
			return <-done
		case <-hup:
			log.Info("SIGHUP received; reloading configuration")
			cancel()
			if err := <-done; err != nil {
				log.Warn("shutdown during reload", zap.Error(err))
			}
			_ = log.Sync()
		case err := <-done:
			cancel()
			return err
		}
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("observe-agent", buildinfo.Get().String())
		},
	}
}

func enrollCmd(configFile *string) *cobra.Command {
	var token string
	cmd := &cobra.Command{
		Use:   "enroll",
		Short: "Enroll this agent with the platform using a one-time token",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, log, err := loadConfig(*configFile)
			if err != nil {
				return err
			}
			if token != "" {
				cfg.Platform.EnrollmentToken = token
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
			defer cancel()
			info, err := hostdisc.Probe(ctx, cfg.Agent.HostID, cfg.Agent.Hostname)
			if err != nil {
				return err
			}
			tlsCfg, err := system.TLSConfig(cfg.Platform.TLS)
			if err != nil {
				return err
			}
			client := infracontrol.NewHTTPClient(cfg.Platform.URL, system.HTTPClient(tlsCfg, cfg.Platform.Timeout), "observe-agent/"+buildinfo.Version)
			store := system.NewFileCredentialStore(cfg.Agent.DataDir)
			id := appcontrol.NewIdentity(log, client, store, system.EnrollmentToken(cfg), appcontrol.EnrollmentInfo{
				Hostname: info.Hostname, HostID: info.HostID, OS: info.OS, Platform: info.Platform + " " + info.PlatformVersion,
				Arch: info.KernelArch, AgentVersion: buildinfo.Version, Mode: cfg.Agent.Mode, Labels: cfg.Agent.Labels,
			}, cfg.Platform.URL)
			if err := id.Enroll(ctx); err != nil {
				return err
			}
			c, _ := id.Current()
			fmt.Printf("Enrolled: agent_id=%s server_id=%s project_id=%s\nCredentials stored in %s\n", c.AgentID, c.ServerID, c.ProjectID, store.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&token, "token", "", "enrollment token (or OBSERVEPILOT_ENROLLMENT_TOKEN)")
	return cmd
}

// discoverCmd runs a one-shot discovery and prints the unified inventory.
func discoverCmd(configFile *string) *cobra.Command {
	var typeFilter string
	cmd := &cobra.Command{
		Use:   "discover",
		Short: "Run discovery once and print the resource inventory as JSON",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := loadConfig(*configFile)
			if err != nil {
				return err
			}
			cfg.Health.Enabled = false
			cfg.Agent.DataDir = mustTempDir()
			defer os.RemoveAll(cfg.Agent.DataDir)
			quiet := zap.NewNop()
			agent, err := bootstrap.Build(cmd.Context(), cfg, quiet)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 90*time.Second)
			defer cancel()
			agent.Manager.RunInitial(ctx)
			list := agent.Manager.Inventory().List()
			out := make([]any, 0, len(list))
			for _, r := range list {
				if typeFilter != "" && string(r.Type) != typeFilter {
					continue
				}
				out = append(out, appcontrol.ToContract(r))
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(out)
		},
	}
	cmd.Flags().StringVar(&typeFilter, "type", "", "only print resources of this type (e.g. container, system_service)")
	return cmd
}

func statusCmd(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the status of the locally running agent",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := system.LoadConfig(*configFile)
			if err != nil {
				return err
			}
			resp, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + cfg.Health.Listen + "/status")
			if err != nil {
				return fmt.Errorf("agent not reachable on %s: %w", cfg.Health.Listen, err)
			}
			defer resp.Body.Close()
			_, err = io.Copy(os.Stdout, resp.Body)
			return err
		},
	}
}

func serviceCmd(configFile *string) *cobra.Command {
	cmd := &cobra.Command{Use: "service", Short: "Manage the agent OS service (systemd / launchd / Windows Service)"}
	for _, action := range []string{"install", "uninstall", "start", "stop", "restart"} {
		action := action
		cmd.AddCommand(&cobra.Command{
			Use:   action,
			Short: strings.ToUpper(action[:1]) + action[1:] + " the agent service",
			RunE: func(cmd *cobra.Command, args []string) error {
				if *configFile == "" {
					return errors.New("--config is required")
				}
				if err := agentservice.Control(*configFile, action); err != nil {
					return err
				}
				fmt.Printf("service %s: ok\n", action)
				return nil
			},
		})
	}
	return cmd
}

func configCmd(configFile *string) *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Print the effective configuration (secrets redacted)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := system.LoadConfig(*configFile)
			if err != nil {
				return err
			}
			if cfg.Platform.EnrollmentToken != "" {
				cfg.Platform.EnrollmentToken = "***"
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(cfg)
		},
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func mustTempDir() string {
	d, err := os.MkdirTemp("", "observepilot-discover-")
	if err != nil {
		panic(err)
	}
	return d
}

// kubernetesCmd prints the Kubernetes RBAC manifests of the single host agent
// (read-only, plus the opt-in write role with --operate).
func kubernetesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "kubernetes", Short: "Kubernetes helpers for the host agent (single-agent mode)"}
	var operate, secrets bool
	rbac := &cobra.Command{
		Use:   "rbac",
		Short: "Print the RBAC manifests for kubectl apply -f - (read-only; --operate adds write actions)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := hostagent.RBAC
			if operate {
				out += "\n---\n" + hostagent.Operate
			}
			if secrets {
				out += "\n---\n" + hostagent.Secrets
				if operate {
					out += "\n---\n" + hostagent.SecretsOperate
				}
			}
			_, err := fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}
	rbac.Flags().BoolVar(&operate, "operate", false, "include the opt-in write role (create / edit / delete / scale / drain …)")
	rbac.Flags().BoolVar(&secrets, "secrets", false, "include the opt-in Secret access (read; with --operate also write)")
	cmd.AddCommand(rbac)
	return cmd
}
