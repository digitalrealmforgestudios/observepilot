package command

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/metrics"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func serverCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "server", Aliases: []string{"servers"}, Short: "Inspect monitored servers"}

	var search string
	list := &cobra.Command{
		Use:   "list",
		Short: "List servers",
		RunE: func(cmd *cobra.Command, args []string) error {
			page, err := server.List(ctx(cmd), a.Client, search)
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, s := range page.Items {
				rows = append(rows, []string{s.Name, s.ID, s.Status, s.Platform, s.Arch, s.AgentVersion, ago(s.LastHeartbeat),
					strconv.Itoa(s.ResourceCounts[contract.ResourceContainer]), strconv.Itoa(s.ResourceCounts[contract.ResourceSystemService])})
			}
			return a.Printer.Print(page, []string{"NAME", "ID", "STATUS", "OS", "ARCH", "AGENT", "HEARTBEAT", "CONTAINERS", "SERVICES"}, rows)
		},
	}
	list.Flags().StringVar(&search, "search", "", "filter by name / hostname")

	get := &cobra.Command{
		Use:   "get <server>",
		Short: "Show server details and resource counts",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := server.Get(ctx(cmd), a.Client, args[0])
			if err != nil {
				return err
			}
			rows := [][]string{
				{"Name", s.Name}, {"ID", s.ID}, {"Hostname", s.Hostname}, {"Host ID", s.HostID}, {"Status", s.Status},
				{"OS", s.OS}, {"Platform", s.Platform}, {"Arch", s.Arch}, {"Agent", s.AgentID + " " + s.AgentVersion},
				{"Last heartbeat", ago(s.LastHeartbeat)}, {"Labels", labelsString(s.Labels)}, {"Resources", countsString(s.ResourceCounts)},
			}
			return a.Printer.Print(s, []string{"FIELD", "VALUE"}, rows)
		},
	}

	var description string
	var ttl int
	register := &cobra.Command{
		Use:   "register",
		Short: "Create a one-time enrollment token and print the install command for a new server",
		RunE: func(cmd *cobra.Command, args []string) error {
			var tok contract.EnrollmentToken
			if err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/enrollment-tokens", nil,
				contract.CreateEnrollmentTokenRequest{Description: description, TTLSeconds: ttl}, &tok); err != nil {
				return err
			}
			if a.Printer.Format != "table" {
				return a.Printer.Print(tok, nil, [][]string{{tok.Token}})
			}
			fmt.Printf("Enrollment token (single use, expires %s):\n\n  %s\n\nInstall on the target Linux server:\n\n  %s\n\n",
				tok.ExpiresAt.Local().Format("2006-01-02 15:04 MST"), tok.Token, tok.InstallCmd)
			return nil
		},
	}
	register.Flags().StringVar(&description, "description", "", "token description")
	register.Flags().IntVar(&ttl, "ttl", 3600, "token lifetime in seconds")

	var period string
	metricsC := &cobra.Command{
		Use:   "metrics <server>",
		Short: "Show host metrics (CPU, memory, disk, network)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := metrics.ServerMetrics(ctx(cmd), a.Client, args[0], period)
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, name := range metrics.SortedKeys(res) {
				for _, s := range res[name] {
					sum := metrics.Summarize(s)
					fmtv := formatter(name)
					label := name
					if mp := s.Labels["mountpoint"]; mp != "" {
						label += " " + mp
					}
					if cn := s.Labels["container_name"]; cn != "" {
						label += " " + cn
					}
					rows = append(rows, []string{label, fmtv(sum.Last), fmtv(sum.Avg), fmtv(sum.Max), sum.Spark})
				}
			}
			if len(rows) == 0 {
				a.Printer.Message("No metrics found for %s in the last %s (is the agent exporting to the ingest gateway?)", args[0], period)
			}
			return a.Printer.Print(res, []string{"METRIC", "LAST", "AVG", "MAX", "TREND"}, rows)
		},
	}
	metricsC.Flags().StringVar(&period, "period", "1h", "time window (e.g. 15m, 1h, 1d)")

	cmd.AddCommand(list, get, register, metricsC,
		resourceTableCmd(a, "processes", "Show long-running processes", []string{contract.ResourceProcess},
			[]string{"PID", "NAME", "USER", "STATUS", "STARTED", "EXECUTABLE"},
			func(r contract.Resource) []string {
				return []string{attr(r, "process.pid"), r.Name, attr(r, "process.owner"), attr(r, "process.status"), attr(r, "process.start_time"), attr(r, "process.executable.path")}
			}),
		resourceTableCmd(a, "services", "Show system services (systemd / launchd / Windows)", []string{contract.ResourceSystemService},
			[]string{"SERVICE", "STATE", "SUB", "ENABLED", "PID", "RESTARTS", "MANAGER"},
			func(r contract.Resource) []string {
				return []string{r.Name, attr(r, "service.active_state"), attr(r, "service.sub_state"), attr(r, "service.enabled"), attr(r, "process.pid"), attr(r, "service.restart_count"), attr(r, "service.manager")}
			}),
		resourceTableCmd(a, "disks", "Show filesystems and disks", []string{contract.ResourceFilesystem, contract.ResourceDisk},
			[]string{"TYPE", "NAME", "DEVICE", "FSTYPE", "SIZE"},
			func(r contract.Resource) []string {
				size := attr(r, "total_bytes")
				if f, err := strconv.ParseFloat(size, 64); err == nil {
					size = bytesHuman(f)
				}
				return []string{r.Type, r.Name, attr(r, "device"), attr(r, "type"), size}
			}),
		resourceTableCmd(a, "network", "Show network interfaces", []string{contract.ResourceNetworkInterface},
			[]string{"INTERFACE", "STATE", "MAC", "MTU", "ADDRESSES"},
			func(r contract.Resource) []string {
				return []string{r.Name, r.State, attr(r, "mac"), attr(r, "mtu"), attr(r, "addresses")}
			}),
		resourceTableCmd(a, "ports", "Show listening TCP/UDP ports", []string{contract.ResourceListeningPort},
			[]string{"PROTO", "ADDRESS", "PORT", "PID", "PROCESS"},
			func(r contract.Resource) []string {
				return []string{attr(r, "network.transport"), attr(r, "network.local.address"), attr(r, "network.local.port"), attr(r, "process.pid"), attr(r, "process.executable.name")}
			}),
		resourceTableCmd(a, "apps", "Show detected applications and integration coverage", []string{contract.ResourceAppService, contract.ResourceContainerRuntime},
			[]string{"TYPE", "NAME", "KIND", "DEPLOYMENT", "PORTS", "COVERAGE"},
			func(r contract.Resource) []string {
				return []string{r.Type, r.Name, attr(r, "app.kind") + attr(r, "runtime.name"), attr(r, "app.deployment"), attr(r, "app.ports"),
					attr(r, "integration.status") + attr(r, "runtime.status")}
			}),
	)
	return cmd
}

// resourceTableCmd builds `observe server <name> <server>` listing resources of given types.
func resourceTableCmd(a *App, use, short string, types, headers []string, row func(contract.Resource) []string) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <server>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := server.Resources(ctx(cmd), a.Client, args[0], types...)
			if err != nil {
				return err
			}
			sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
			rows := make([][]string, 0, len(items))
			for _, r := range items {
				rows = append(rows, row(r))
			}
			return a.Printer.Print(items, headers, rows)
		},
	}
}

func formatter(name string) func(float64) string {
	switch name {
	case "cpu", "memory", "swap", "disk":
		return pct
	case "network_rx", "network_tx", "disk_read", "disk_write":
		return func(v float64) string { return bytesHuman(v) + "/s" }
	case "containers_mem":
		return bytesHuman
	case "containers_cpu":
		return pct
	default:
		return func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	}
}
