package command

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/logs"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/metrics"
	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func dockerCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "docker", Short: "Inspect Docker containers, images, volumes, networks and Compose projects"}

	listCmd := func(use, short, path string, headers []string, row func(contract.Resource) []string, extra func(*cobra.Command) url.Values) *cobra.Command {
		c := &cobra.Command{
			Use:   use + " [server]",
			Short: short,
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				srv := ""
				if len(args) == 1 {
					srv = args[0]
				}
				var q url.Values
				if extra != nil {
					q = extra(cmd)
				}
				items, err := server.ResourcesOfType(ctx(cmd), a.Client, path, srv, q)
				if err != nil {
					return err
				}
				rows := make([][]string, 0, len(items))
				for _, r := range items {
					rows = append(rows, row(r))
				}
				return a.Printer.Print(items, headers, rows)
			},
		}
		return c
	}

	var all bool
	ps := listCmd("ps", "List containers", "/api/v1/docker/containers",
		[]string{"CONTAINER ID", "NAME", "IMAGE", "STATE", "HEALTH", "RESTARTS", "COMPOSE", "PORTS", "HOST"},
		func(r contract.Resource) []string {
			comp := attr(r, "compose.project")
			if s := attr(r, "compose.service"); s != "" {
				comp += "/" + s
			}
			return []string{short(attr(r, "container.id"), 12), r.Name, attr(r, "container.image.name"), attr(r, "container.state"),
				attr(r, "container.health"), attr(r, "container.restart_count"), comp, attr(r, "container.ports"), r.HostID}
		},
		func(cmd *cobra.Command) url.Values {
			if all {
				return nil
			}
			return url.Values{"attr.container.state": {"running"}}
		})
	ps.Flags().BoolVarP(&all, "all", "a", false, "show stopped containers too")

	inspect := &cobra.Command{
		Use:   "inspect <container>",
		Short: "Show container inventory details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := findContainer(cmd, a, args[0])
			if err != nil {
				return err
			}
			if a.Printer.Format == "table" {
				b, _ := json.MarshalIndent(r, "", "  ")
				fmt.Println(string(b))
				return nil
			}
			return a.Printer.Print(r, nil, nil)
		},
	}

	var period string
	stats := &cobra.Command{
		Use:   "stats [server]",
		Short: "Show container resource usage (CPU, memory, network, block I/O)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			srv := ""
			if len(args) == 1 {
				srv = args[0]
			}
			items, err := server.ResourcesOfType(ctx(cmd), a.Client, "/api/v1/docker/containers", srv, url.Values{"attr.container.state": {"running"}})
			if err != nil {
				return err
			}
			type row struct {
				Container contract.Resource                  `json:"container"`
				Series    map[string][]contract.MetricSeries `json:"series"`
			}
			out := []row{}
			rows := [][]string{}
			for _, c := range items {
				var res row
				if err := a.Client.Get(ctx(cmd), "/api/v1/docker/containers/"+url.PathEscape(c.ID)+"/stats", url.Values{"period": {period}}, &res); err != nil {
					return err
				}
				out = append(out, res)
				last := func(name string) float64 {
					if s := res.Series[name]; len(s) > 0 {
						return metrics.Summarize(s[0]).Last
					}
					return 0
				}
				rows = append(rows, []string{short(attr(c, "container.id"), 12), c.Name, pct(last("cpu")), bytesHuman(last("memory")),
					pct(last("memory_pct")), bytesHuman(last("net_rx")) + "/s", bytesHuman(last("net_tx")) + "/s",
					bytesHuman(last("block_read")) + "/s", bytesHuman(last("block_write")) + "/s", fmt.Sprintf("%.0f", last("pids"))})
			}
			return a.Printer.Print(out, []string{"CONTAINER ID", "NAME", "CPU", "MEM", "MEM %", "NET RX", "NET TX", "BLOCK R", "BLOCK W", "PIDS"}, rows)
		},
	}
	stats.Flags().StringVar(&period, "period", "15m", "time window")

	var lf logFlags
	logsC := &cobra.Command{
		Use:   "logs <container>",
		Short: "Show (or follow) container logs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lf.Container = args[0]
			if r, err := findContainer(cmd, a, args[0]); err == nil {
				lf.Container = r.Name
			}
			lf.Source = "docker"
			return runLogs(cmd, a, lf)
		},
	}
	lf.bind(logsC, false)

	images := listCmd("images", "List images", "/api/v1/docker/images", []string{"IMAGE", "ID", "SIZE", "CONTAINERS", "HOST"},
		func(r contract.Resource) []string {
			size := attr(r, "image.size_bytes")
			var f float64
			if _, err := fmt.Sscan(size, &f); err == nil {
				size = bytesHuman(f)
			}
			return []string{r.Name, short(strings.TrimPrefix(attr(r, "image.id"), "sha256:"), 12), size, attr(r, "image.containers"), r.HostID}
		}, nil)
	volumes := listCmd("volumes", "List volumes", "/api/v1/docker/volumes", []string{"VOLUME", "DRIVER", "COMPOSE", "MOUNTPOINT"},
		func(r contract.Resource) []string {
			return []string{r.Name, attr(r, "volume.driver"), attr(r, "compose.project"), attr(r, "volume.mountpoint")}
		}, nil)
	networks := listCmd("networks", "List networks", "/api/v1/docker/networks", []string{"NETWORK", "ID", "DRIVER", "SCOPE", "COMPOSE"},
		func(r contract.Resource) []string {
			return []string{r.Name, short(attr(r, "network.id"), 12), attr(r, "network.driver"), attr(r, "network.scope"), attr(r, "compose.project")}
		}, nil)
	compose := listCmd("compose", "List Compose projects", "/api/v1/docker/compose", []string{"PROJECT", "STATE", "SERVICES", "CONTAINERS", "RUNNING", "WORKING DIR"},
		func(r contract.Resource) []string {
			return []string{r.Name, r.State, attr(r, "compose.services"), attr(r, "compose.containers"), attr(r, "compose.running"), attr(r, "compose.working_dir")}
		}, nil)

	cmd.AddCommand(ps, inspect, stats, logsC, images, volumes, networks, compose)
	return cmd
}

func findContainer(cmd *cobra.Command, a *App, idOrName string) (contract.Resource, error) {
	for _, key := range []string{"attr.container.name", "attr.container.id"} {
		items, err := server.ResourcesOfType(ctx(cmd), a.Client, "/api/v1/docker/containers", "", url.Values{key: {idOrName}})
		if err == nil && len(items) > 0 {
			return items[0], nil
		}
	}
	items, err := server.ResourcesOfType(ctx(cmd), a.Client, "/api/v1/docker/containers", "", nil)
	if err != nil {
		return contract.Resource{}, err
	}
	for _, r := range items {
		if strings.HasPrefix(attr(r, "container.id"), idOrName) || r.ID == idOrName {
			return r, nil
		}
	}
	return contract.Resource{}, fmt.Errorf("container %q not found", idOrName)
}

// logFlags are shared by log-related commands.
type logFlags struct {
	logs.Filter
	follow bool
}

func (f *logFlags) bind(c *cobra.Command, withTarget bool) {
	fl := c.Flags()
	if withTarget {
		fl.StringVar(&f.Server, "server", "", "host name")
		fl.StringVar(&f.Source, "source", "", "docker, kubernetes, kubernetes_events, journald, file")
		fl.StringVar(&f.Container, "container", "", "container name")
		fl.StringVar(&f.Namespace, "namespace", "", "Kubernetes namespace")
		fl.StringVar(&f.Pod, "pod", "", "Kubernetes pod")
		fl.StringVar(&f.Service, "service", "", "service name")
		fl.StringVar(&f.Query, "query", "", "raw LogQL (must start with a stream selector)")
	}
	fl.StringVar(&f.Severity, "severity", "", "severity (error, warn, info …)")
	fl.StringVar(&f.Search, "search", "", "full-text filter")
	fl.StringVar(&f.Since, "since", "1h", "time window")
	fl.IntVar(&f.Limit, "limit", 200, "max lines")
	fl.BoolVarP(&f.follow, "follow", "f", false, "live tail")
}

func runLogs(cmd *cobra.Command, a *App, f logFlags) error {
	if f.follow {
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		return logs.Follow(ctx, a.Client, f.Filter, func(e contract.LogEntry) { printLog(a, e) })
	}
	res, err := logs.Query(ctx(cmd), a.Client, f.Filter)
	if err != nil {
		return err
	}
	if a.Printer.Format == "json" || a.Printer.Format == "yaml" {
		return a.Printer.Print(res, nil, nil)
	}
	for i := len(res.Entries) - 1; i >= 0; i-- { // oldest first
		printLog(a, res.Entries[i])
	}
	return nil
}

func printLog(a *App, e contract.LogEntry) {
	if a.Printer.Format == "json" {
		b, _ := json.Marshal(e)
		fmt.Println(string(b))
		return
	}
	src := e.Labels["container_name"]
	if src == "" {
		src = e.Labels["k8s_pod_name"]
	}
	if src == "" {
		src = e.Labels["service_name"]
	}
	fmt.Printf("%s %-20s %s\n", e.Timestamp.Local().Format("2006-01-02T15:04:05.000"), short(src, 20), e.Line)
}
