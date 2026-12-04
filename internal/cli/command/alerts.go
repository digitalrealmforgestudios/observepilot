package command

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func alertsCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "alerts", Aliases: []string{"alert"}, Short: "List, inspect and silence alerts"}

	var all bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List active alerts",
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{}
			if all {
				q.Set("state", "all")
			}
			var out []contract.Alert
			if err := a.Client.Get(ctx(cmd), "/api/v1/alerts", q, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, al := range out {
				sil := ""
				if al.Silenced {
					sil = "silenced"
				}
				t := al.StartsAt
				rows = append(rows, []string{al.ID, al.RuleName, al.Severity, al.State, fmt.Sprintf("%.4g", al.Value), labelsString(al.Labels), ago(&t), sil})
			}
			return a.Printer.Print(out, []string{"ID", "RULE", "SEVERITY", "STATE", "VALUE", "LABELS", "SINCE", ""}, rows)
		},
	}
	list.Flags().BoolVar(&all, "all", false, "include resolved alerts")

	get := &cobra.Command{
		Use:   "get <alert-id>",
		Short: "Show an alert",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var al contract.Alert
			if err := a.Client.Get(ctx(cmd), "/api/v1/alerts/"+url.PathEscape(args[0]), nil, &al); err != nil {
				return err
			}
			t := al.StartsAt
			rows := [][]string{{"ID", al.ID}, {"Rule", al.RuleName}, {"Severity", al.Severity}, {"State", al.State},
				{"Value", fmt.Sprintf("%.6g", al.Value)}, {"Labels", labelsString(al.Labels)}, {"Since", ago(&t)}, {"Silenced", fmt.Sprint(al.Silenced)}}
			return a.Printer.Print(al, []string{"FIELD", "VALUE"}, rows)
		},
	}

	var duration, comment string
	silence := &cobra.Command{
		Use:   "silence <alert-id>",
		Short: "Silence notifications for an alert",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var s contract.Silence
			if err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/alerts/"+url.PathEscape(args[0])+"/silence", nil,
				map[string]string{"duration": duration, "comment": comment}, &s); err != nil {
				return err
			}
			return a.Printer.Print(s, []string{"SILENCE", "MATCHERS", "ENDS"}, [][]string{{s.ID, labelsString(s.Matchers), s.EndsAt.Local().Format("2006-01-02 15:04")}})
		},
	}
	silence.Flags().StringVar(&duration, "duration", "1h", "silence duration (max 30d)")
	silence.Flags().StringVar(&comment, "comment", "", "reason")

	rules := &cobra.Command{
		Use:   "rules",
		Short: "List alert rules",
		RunE: func(cmd *cobra.Command, args []string) error {
			var out []contract.AlertRule
			if err := a.Client.Get(ctx(cmd), "/api/v1/alert-rules", nil, &out); err != nil {
				return err
			}
			rows := [][]string{}
			for _, r := range out {
				rows = append(rows, []string{r.Name, r.Severity, r.Expr + " " + r.Operator + " " + fmt.Sprint(r.Threshold), r.For, fmt.Sprint(r.Enabled)})
			}
			return a.Printer.Print(out, []string{"RULE", "SEVERITY", "CONDITION", "FOR", "ENABLED"}, rows)
		},
	}
	cmd.AddCommand(list, get, silence, rules)
	return cmd
}
