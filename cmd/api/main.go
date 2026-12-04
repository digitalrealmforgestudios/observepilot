// Command observepilot-api is the ObservePilot Platform API: control plane
// (REST + gRPC agent control stream) and data plane (OTLP ingest gateway).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/bootstrap"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/configuration"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/infrastructure/persistence/postgres"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/logger"
)

func main() {
	var configFile string
	root := &cobra.Command{
		Use:          "observepilot-api",
		Short:        "ObservePilot Platform API",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configuration.Load(configFile)
			if err != nil {
				return err
			}
			log, err := logger.New(cfg.Log, "api")
			if err != nil {
				return err
			}
			defer log.Sync() //nolint:errcheck
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			log.Info("starting ObservePilot Platform API", zap.String("version", buildinfo.Version))
			app, err := bootstrap.Build(ctx, cfg, log)
			if err != nil {
				log.Error("startup failed", zap.Error(err))
				return err
			}
			return app.Run(ctx)
		},
	}
	root.PersistentFlags().StringVarP(&configFile, "config", "c", os.Getenv("OBSERVEPILOT_API_CONFIG"), "path to platform.yaml")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run:   func(*cobra.Command, []string) { fmt.Println("observepilot-api", buildinfo.Get().String()) },
	})
	root.AddCommand(&cobra.Command{
		Use:   "migrate",
		Short: "Apply database migrations and exit",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configuration.Load(configFile)
			if err != nil {
				return err
			}
			store, err := postgres.Open(cmd.Context(), postgres.Options{DSN: cfg.Storage.PostgresDSN})
			if err != nil {
				return err
			}
			fmt.Println("migrations applied")
			return store.Close()
		},
	})
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
