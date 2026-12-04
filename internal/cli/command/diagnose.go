package command

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func diagnoseCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "diagnose", Short: "Troubleshoot servers, agents and connectivity"}

	printDiag := func(d contract.Diagnosis) error {
		rows := [][]string{}
		for _, f := range d.Findings {
			rows = append(rows, []string{f.Status, f.Check, f.Message})
		}
		a.Printer.Message("%s: %s", d.Target, d.Status)
		return a.Printer.Print(d, []string{"STATUS", "CHECK", "MESSAGE"}, rows)
	}

	srv := &cobra.Command{
		Use:   "server <server>",
		Short: "Diagnose a server: heartbeat, collectors, capability coverage, buffer",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var d contract.Diagnosis
			if err := a.Client.Get(ctx(cmd), "/api/v1/diagnose/server/"+url.PathEscape(args[0]), nil, &d); err != nil {
				return err
			}
			return printDiag(d)
		},
	}

	agent := &cobra.Command{
		Use:   "agent <agent-id>",
		Short: "Diagnose an agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var ag contract.Agent
			if err := a.Client.Get(ctx(cmd), "/api/v1/agents/"+url.PathEscape(args[0]), nil, &ag); err != nil {
				return err
			}
			var d contract.Diagnosis
			if err := a.Client.Get(ctx(cmd), "/api/v1/diagnose/server/"+url.PathEscape(ag.ServerID), nil, &d); err != nil {
				return err
			}
			d.Target = ag.ID + " (" + ag.Hostname + ")"
			return printDiag(d)
		},
	}

	var ingest, grpcAddr string
	conn := &cobra.Command{
		Use:   "connectivity",
		Short: "Check DNS, TLS and HTTP reachability of the platform endpoints",
		RunE: func(cmd *cobra.Command, args []string) error {
			d := contract.Diagnosis{Target: a.cfg.APIURL, Status: "ok"}
			add := func(check, status, msg string) {
				d.Findings = append(d.Findings, contract.DiagnosisCheck{Check: check, Status: status, Message: msg})
				if status == "critical" || (status == "warning" && d.Status == "ok") {
					d.Status = status
				}
			}
			checkEndpoint(cmd.Context(), "api", a.cfg.APIURL, add)
			code, lat, err := a.Client.Raw(cmd.Context(), a.cfg.APIURL+"/healthz")
			switch {
			case err != nil:
				add("api:http", "critical", err.Error())
			case code != 200:
				add("api:http", "critical", fmt.Sprintf("/healthz returned %d", code))
			default:
				add("api:http", "ok", fmt.Sprintf("/healthz 200 in %s", lat.Round(time.Millisecond)))
			}
			var ready contract.Health
			if err := a.Client.Get(cmd.Context(), "/readyz", nil, &ready); err == nil {
				for k, v := range ready.Checks {
					st := "ok"
					if v != "ok" {
						st = "warning"
					}
					add("platform:"+k, st, v)
				}
			} else if _, ok := err.(interface{ Error() string }); ok {
				add("platform:ready", "warning", err.Error())
			}
			if err := a.Client.Get(cmd.Context(), "/api/v1/me", nil, nil); err != nil {
				add("auth", "warning", err.Error())
			} else {
				add("auth", "ok", "credentials accepted")
			}
			if ingest != "" {
				checkEndpoint(cmd.Context(), "ingest", ingest, add)
			}
			if grpcAddr != "" {
				c, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(cmd.Context(), "tcp", grpcAddr)
				if err != nil {
					add("control:tcp", "critical", err.Error())
				} else {
					_ = c.Close()
					add("control:tcp", "ok", "reachable")
				}
			}
			return printDiag(d)
		},
	}
	conn.Flags().StringVar(&ingest, "ingest-url", "", "OTLP ingest URL to check")
	conn.Flags().StringVar(&grpcAddr, "control-addr", "", "gRPC control stream host:port to check")
	cmd.AddCommand(srv, agent, conn)
	return cmd
}

func checkEndpoint(ctx context.Context, name, raw string, add func(check, status, msg string)) {
	u, err := url.Parse(raw)
	if err != nil {
		add(name+":url", "critical", err.Error())
		return
	}
	host := u.Hostname()
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		add(name+":dns", "critical", err.Error())
		return
	}
	add(name+":dns", "ok", fmt.Sprintf("%s → %v", host, addrs))
	if u.Scheme != "https" {
		add(name+":tls", "warning", "plaintext HTTP (use TLS in production)")
		return
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", net.JoinHostPort(host, port), &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		add(name+":tls", "critical", err.Error())
		return
	}
	defer conn.Close()
	cert := conn.ConnectionState().PeerCertificates[0]
	left := time.Until(cert.NotAfter)
	st := "ok"
	if left < 14*24*time.Hour {
		st = "warning"
	}
	add(name+":tls", st, fmt.Sprintf("certificate %s valid until %s (%s left)", cert.Subject.CommonName, cert.NotAfter.Format("2006-01-02"), humanDuration(left)))
}
