package command

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/metrics"
)

func metricsCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "metrics", Short: "Query metrics"}

	var since, step string
	query := &cobra.Command{
		Use:   "query <promql>",
		Short: "Run a MetricsQL / PromQL range query (scoped to your organization)",
		Example: `  observe metrics query 'avg by (host_name) (system_cpu_busy)' --since 1h
  observe metrics query 'sum by (container_name) (container_memory_usage)'`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := parseSince(since)
			if err != nil {
				return err
			}
			res, err := metrics.Query(ctx(cmd), a.Client, args[0], d, step)
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, s := range res.Series {
				sum := metrics.Summarize(s)
				rows = append(rows, []string{labelsString(s.Labels), fmt.Sprintf("%.4g", sum.Last), fmt.Sprintf("%.4g", sum.Min),
					fmt.Sprintf("%.4g", sum.Avg), fmt.Sprintf("%.4g", sum.Max), sum.Spark})
			}
			return a.Printer.Print(res, []string{"SERIES", "LAST", "MIN", "AVG", "MAX", "TREND"}, rows)
		},
	}
	query.Flags().StringVar(&since, "since", "1h", "time window (15m, 1h, 7d)")
	query.Flags().StringVar(&step, "step", "", "resolution (default: auto)")

	var kind, metric string
	var limit int
	top := &cobra.Command{
		Use:   "top",
		Short: "Show top resource consumers",
		Example: `  observe metrics top --kind host --metric cpu
  observe metrics top --kind container --metric memory --limit 20
  observe metrics top --kind process --metric cpu`,
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := metrics.Top(ctx(cmd), a.Client, kind, metric, limit)
			if err != nil {
				return err
			}
			rows := [][]string{}
			for i, r := range res {
				v := fmt.Sprintf("%.4g", r.Value)
				switch {
				case metric == "memory" && kind != "host":
					v = bytesHuman(r.Value)
				case metric == "cpu" && kind != "pod", metric == "memory", metric == "disk":
					v = pct(r.Value)
				}
				rows = append(rows, []string{fmt.Sprint(i + 1), labelsString(r.Labels), v})
			}
			return a.Printer.Print(res, []string{"#", "RESOURCE", "VALUE"}, rows)
		},
	}
	top.Flags().StringVar(&kind, "kind", "host", "host, container, process, pod")
	top.Flags().StringVar(&metric, "metric", "cpu", "cpu, memory, disk")
	top.Flags().IntVar(&limit, "limit", 10, "number of results")

	cmd.AddCommand(query, top)
	return cmd
}

func parseSince(s string) (time.Duration, error) {
	if n := len(s); n > 1 && s[n-1] == 'd' {
		var days int
		if _, err := fmt.Sscanf(s[:n-1], "%d", &days); err != nil {
			return 0, err
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}
