package command

import (
	"github.com/spf13/cobra"
)

func logsCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "logs", Short: "Query and follow logs"}

	var qf logFlags
	query := &cobra.Command{
		Use:   "query",
		Short: "Search historical logs",
		Example: `  observe logs query --server server-01 --source docker --since 30m
  observe logs query --container nginx --severity error --search timeout`,
		RunE: func(cmd *cobra.Command, args []string) error { return runLogs(cmd, a, qf) },
	}
	qf.bind(query, true)

	var ff logFlags
	follow := &cobra.Command{
		Use:     "follow",
		Short:   "Live tail logs",
		Example: `  observe logs follow --server server-01 --container nginx`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ff.follow = true
			return runLogs(cmd, a, ff)
		},
	}
	ff.bind(follow, true)
	cmd.AddCommand(query, follow)
	return cmd
}
