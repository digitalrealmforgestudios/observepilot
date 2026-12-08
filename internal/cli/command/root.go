// Package command defines the `observe` CLI command tree (AGENTS.md §12.2).
package command

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	cliauth "github.com/digitalrealmforgestudios/observepilot/internal/cli/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/api"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/config"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/infrastructure/credential"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/presentation/terminal"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// App carries CLI dependencies to every command.
type App struct {
	viper   *viper.Viper
	cfg     config.Config
	Client  *api.Client
	Printer *terminal.Printer
	Session *cliauth.Session

	flagConfig, flagAPI, flagOrg, flagProject, flagOutput string
}

// NewRoot builds the command tree.
func NewRoot() *cobra.Command {
	app := &App{}
	root := &cobra.Command{
		Use:           "observe",
		Short:         "ObservePilot CLI — infrastructure observability from your terminal",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildinfo.Get().String(),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return app.init()
		},
	}
	pf := root.PersistentFlags()
	pf.StringVar(&app.flagConfig, "config", "", "CLI config file (default ~/.config/observepilot/config.yaml)")
	pf.StringVar(&app.flagAPI, "api-url", "", "Platform API URL (env OBSERVE_API_URL)")
	pf.StringVar(&app.flagOrg, "org", "", "organization ID or slug (env OBSERVE_ORG)")
	pf.StringVar(&app.flagProject, "project", "", "project ID or slug (env OBSERVE_PROJECT)")
	pf.StringVarP(&app.flagOutput, "output", "o", "", "output format: table, json, yaml, plain")

	root.AddCommand(
		loginCmd(app), logoutCmd(app), whoamiCmd(app), contextCmd(app),
		serverCmd(app), agentCmd(app), dockerCmd(app), kubernetesCmd(app),
		metricsCmd(app), logsCmd(app), alertsCmd(app), diagnoseCmd(app), dashboardsCmd(app),
		versionCmd(),
	)
	return root
}

// versionCmd prints build information (same as --version), without loading
// the CLI configuration.
func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "version",
		Short:             "Print version information",
		Args:              cobra.NoArgs,
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Println("observe " + buildinfo.Get().String())
		},
	}
}

func (a *App) init() error {
	v, cfg, err := config.Load(a.flagConfig)
	if err != nil {
		return err
	}
	a.viper, a.cfg = v, cfg
	if a.flagAPI != "" {
		a.cfg.APIURL = a.flagAPI
	}
	if a.flagOrg != "" {
		a.cfg.Org = a.flagOrg
	}
	if a.flagProject != "" {
		a.cfg.Project = a.flagProject
	}
	if a.flagOutput != "" {
		a.cfg.Output = a.flagOutput
	}
	a.cfg.APIURL = strings.TrimRight(a.cfg.APIURL, "/")
	a.Printer, err = terminal.New(a.cfg.Output)
	if err != nil {
		return err
	}
	a.Session = &cliauth.Session{APIURL: a.cfg.APIURL, Store: credential.New(config.Dir())}
	a.Client, err = api.New(a.cfg.APIURL, a.cfg.CAFile, a.Session.TokenFunc())
	if err != nil {
		return err
	}
	a.Client.Org, a.Client.Project = a.cfg.Org, a.cfg.Project
	return nil
}

func ctx(cmd *cobra.Command) context.Context { return cmd.Context() }

// contextCmd persists default API URL / org / project.
func contextCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "context", Short: "Show or set the default API URL, organization and project"}
	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Show the active context",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.Printer.Print(a.cfg, []string{"API URL", "ORG", "PROJECT", "OUTPUT"},
				[][]string{{a.cfg.APIURL, a.cfg.Org, a.cfg.Project, a.cfg.Output}})
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "set",
		Short: "Persist the --api-url / --org / --project / --output flags as defaults",
		RunE: func(cmd *cobra.Command, args []string) error {
			for k, v := range map[string]string{"api_url": a.flagAPI, "org": a.flagOrg, "project": a.flagProject, "output": a.flagOutput} {
				if v != "" {
					a.viper.Set(k, v)
				}
			}
			if err := config.Save(a.viper); err != nil {
				return err
			}
			a.Printer.Message("Saved to %s", a.viper.ConfigFileUsed())
			return nil
		},
	})
	return cmd
}

// --- shared rendering helpers -------------------------------------------------

func ago(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "never"
	}
	return humanDuration(time.Since(*t)) + " ago"
}

func humanDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func bytesHuman(v float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.1f%s", v, units[i])
}

func pct(v float64) string { return fmt.Sprintf("%.1f%%", v*100) }

func short(id string, n int) string {
	if len(id) > n {
		return id[:n]
	}
	return id
}

func attr(r contract.Resource, k string) string { return r.Attributes[k] }

func countsString(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, " ")
}

func labelsString(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, ",")
}

// Execute runs the CLI.
func Execute() int {
	if err := NewRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	return 0
}
