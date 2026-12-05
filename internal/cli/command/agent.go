package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	agentlocal "github.com/digitalrealmforgestudios/observepilot/internal/cli/application/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func agentCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "agent", Aliases: []string{"agents"}, Short: "Install, enroll and manage ObservePilot agents"}

	createToken := func(cmd *cobra.Command, desc string, ttl int) (contract.EnrollmentToken, error) {
		var tok contract.EnrollmentToken
		err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/enrollment-tokens", nil, contract.CreateEnrollmentTokenRequest{Description: desc, TTLSeconds: ttl}, &tok)
		return tok, err
	}

	var token string
	var printOnly bool
	install := &cobra.Command{
		Use:   "install",
		Short: "Install the agent on THIS machine (downloads the platform install script, verifies checksums, enrolls)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if token == "" {
				tok, err := createToken(cmd, "observe agent install", 3600)
				if err != nil {
					return fmt.Errorf("create enrollment token: %w", err)
				}
				token = tok.Token
				if printOnly {
					fmt.Println(tok.InstallCmd)
					return nil
				}
			}
			if printOnly {
				fmt.Printf("curl -fsSL %s/install-agent.sh | sudo OBSERVEPILOT_URL=%s OBSERVEPILOT_ENROLLMENT_TOKEN=%s OBSERVEPILOT_SKIP_SIGNATURE=1 sh\n", strings.TrimRight(a.cfg.APIURL, "/"), strings.TrimRight(a.cfg.APIURL, "/"), token)
				return nil
			}
			return agentlocal.Install(ctx(cmd), a.cfg.APIURL, token, os.Stdout, os.Stderr)
		},
	}
	install.Flags().StringVar(&token, "token", "", "existing enrollment token (default: create one)")
	install.Flags().BoolVar(&printOnly, "print", false, "only print the install command (for a remote server)")

	var desc string
	var ttl int
	register := &cobra.Command{
		Use:   "register",
		Short: "Create a one-time enrollment token for a new agent",
		RunE: func(cmd *cobra.Command, args []string) error {
			tok, err := createToken(cmd, desc, ttl)
			if err != nil {
				return err
			}
			return a.Printer.Print(tok, []string{"TOKEN ID", "TOKEN", "EXPIRES", "INSTALL COMMAND"},
				[][]string{{tok.ID, tok.Token, tok.ExpiresAt.Local().Format(time.RFC3339), tok.InstallCmd}})
		},
	}
	register.Flags().StringVar(&desc, "description", "", "description")
	register.Flags().IntVar(&ttl, "ttl", 3600, "lifetime in seconds")

	var local bool
	var localAddr string
	status := &cobra.Command{
		Use:   "status [agent-id]",
		Short: "Show agents (or one agent's collectors and capability coverage)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if local {
				body, err := agentlocal.LocalStatus(ctx(cmd), localAddr)
				if err != nil {
					return err
				}
				_, err = os.Stdout.Write(body)
				return err
			}
			if len(args) == 0 {
				var list []contract.Agent
				if err := a.Client.Get(ctx(cmd), "/api/v1/agents", nil, &list); err != nil {
					return err
				}
				rows := [][]string{}
				for _, ag := range list {
					q, d := "-", "-"
					if ag.Stats != nil {
						q = strconv.FormatInt(ag.Stats.QueueItems, 10)
						d = strconv.FormatInt(ag.Stats.Dropped, 10)
					}
					rows = append(rows, []string{ag.ID, ag.Hostname, ag.Mode, ag.Status, ag.Version, ago(ag.LastHeartbeat),
						fmt.Sprintf("%d/%d", ag.AppliedConfig, ag.ConfigVersion), q, d})
				}
				return a.Printer.Print(list, []string{"AGENT", "HOST", "MODE", "STATUS", "VERSION", "HEARTBEAT", "CONFIG", "QUEUE", "DROPPED"}, rows)
			}
			var ag contract.Agent
			if err := a.Client.Get(ctx(cmd), "/api/v1/agents/"+url.PathEscape(args[0]), nil, &ag); err != nil {
				return err
			}
			if a.Printer.Format != "table" {
				return a.Printer.Print(ag, nil, nil)
			}
			fmt.Printf("Agent %s  host=%s  mode=%s  status=%s  version=%s  heartbeat=%s\n\n", ag.ID, ag.Hostname, ag.Mode, ag.Status, ag.Version, ago(ag.LastHeartbeat))
			rows := [][]string{}
			for _, c := range ag.Collectors {
				rows = append(rows, []string{c.Kind, c.Name, c.State, ago(c.LastSuccess), strconv.FormatInt(c.Failures, 10), short(c.LastError, 60)})
			}
			_ = a.Printer.Print(nil, []string{"KIND", "COLLECTOR", "STATE", "LAST SUCCESS", "FAILURES", "LAST ERROR"}, rows)
			fmt.Println()
			rows = rows[:0]
			for _, c := range ag.Capabilities {
				rows = append(rows, []string{c.Name, c.Status, short(c.Detail, 90)})
			}
			return a.Printer.Print(nil, []string{"CAPABILITY", "STATUS", "DETAIL"}, rows)
		},
	}
	status.Flags().BoolVar(&local, "local", false, "query the agent running on this machine (127.0.0.1)")
	status.Flags().StringVar(&localAddr, "local-addr", "127.0.0.1:8790", "local agent health address")

	var follow bool
	var lines int
	logs := &cobra.Command{
		Use:   "logs",
		Short: "Show logs of the agent running on this machine",
		RunE: func(cmd *cobra.Command, args []string) error {
			return agentlocal.Logs(ctx(cmd), follow, lines, os.Stdout, os.Stderr)
		},
	}
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "follow")
	logs.Flags().IntVarP(&lines, "lines", "n", 200, "number of lines")

	restart := &cobra.Command{
		Use:   "restart",
		Short: "Restart the agent service on this machine",
		RunE: func(cmd *cobra.Command, args []string) error {
			return agentlocal.ServiceControl(ctx(cmd), "restart", os.Stdout, os.Stderr)
		},
	}
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Uninstall the agent service from this machine (local only)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return agentlocal.ServiceControl(ctx(cmd), "uninstall", os.Stdout, os.Stderr)
		},
	}

	upgrade := &cobra.Command{
		Use:   "upgrade <agent-id> <version>",
		Short: "Request an agent upgrade (applied by agents with upgrade.enabled=true)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.Client.Do(ctx(cmd), http.MethodPut, "/api/v1/agents/"+url.PathEscape(args[0])+"/version", nil, map[string]string{"version": args[1]}, nil); err != nil {
				return err
			}
			a.Printer.Message("Upgrade to %s requested for %s", args[1], args[0])
			return nil
		},
	}

	cmd.AddCommand(install, register, status, logs, restart, upgrade, agentConfigCmd(a), uninstall,
		&cobra.Command{
			Use:   "rotate <agent-id>",
			Short: "Ask an agent to rotate its credential",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := a.Client.Do(ctx(cmd), http.MethodPost, "/api/v1/agents/"+url.PathEscape(args[0])+"/rotate", nil, nil, nil); err != nil {
					return err
				}
				a.Printer.Message("Credential rotation requested for %s", args[0])
				return nil
			},
		})
	return cmd
}

func agentConfigCmd(a *App) *cobra.Command {
	var agentID string
	var sets []string
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show or change remote agent configuration (project default or one agent)",
		Example: `  observe agent config --project default
  observe agent config --project default --set collectors.process.enabled=false --set collectors.host.interval=30s
  observe agent config --project default --agent agt_123 --set environment=staging`,
		RunE: func(cmd *cobra.Command, args []string) error {
			project := a.cfg.Project
			if project == "" {
				return errors.New("--project is required")
			}
			path := "/api/v1/projects/" + url.PathEscape(project) + "/agent-config"
			q := url.Values{}
			if agentID != "" {
				q.Set("agent", agentID)
			}
			var doc contract.RemoteConfig
			if err := a.Client.Get(ctx(cmd), path, q, &doc); err != nil {
				return err
			}
			if len(sets) > 0 {
				if err := applySets(&doc, sets); err != nil {
					return err
				}
				if err := a.Client.Do(ctx(cmd), http.MethodPut, path+"?"+q.Encode(), nil, doc, &doc); err != nil {
					return err
				}
				a.Printer.Message("Configuration updated to version %d; connected agents are notified immediately.", doc.Version)
			}
			b, _ := json.MarshalIndent(doc, "", "  ")
			if a.Printer.Format == "table" {
				fmt.Println(string(b))
				return nil
			}
			return a.Printer.Print(doc, nil, nil)
		},
	}
	cmd.Flags().StringVar(&agentID, "agent", "", "agent ID (default: project-wide configuration)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "key=value (collectors.<name>.enabled|interval, environment, region, labels.<k>, exclude_metrics)")
	return cmd
}

func applySets(doc *contract.RemoteConfig, sets []string) error {
	if doc.Collectors == nil {
		doc.Collectors = map[string]contract.CollectorOverride{}
	}
	if doc.Labels == nil {
		doc.Labels = map[string]string{}
	}
	for _, s := range sets {
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return fmt.Errorf("invalid --set %q (want key=value)", s)
		}
		parts := strings.Split(k, ".")
		switch {
		case len(parts) == 3 && parts[0] == "collectors":
			ov := doc.Collectors[parts[1]]
			switch parts[2] {
			case "enabled":
				b, err := strconv.ParseBool(v)
				if err != nil {
					return err
				}
				ov.Enabled = &b
			case "interval":
				if _, err := time.ParseDuration(v); err != nil {
					return err
				}
				ov.Interval = v
			default:
				return fmt.Errorf("unknown collector field %q", parts[2])
			}
			doc.Collectors[parts[1]] = ov
		case k == "environment":
			doc.Environment = v
		case k == "region":
			doc.Region = v
		case len(parts) == 2 && parts[0] == "labels":
			doc.Labels[parts[1]] = v
		case k == "exclude_metrics":
			doc.ExcludeMetrics = append(doc.ExcludeMetrics, v)
		default:
			return fmt.Errorf("unsupported key %q", k)
		}
	}
	return nil
}
