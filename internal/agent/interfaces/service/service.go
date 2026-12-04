// Package service integrates the agent with the OS service manager: systemd
// on Linux, launchd on macOS and the Windows Service Control Manager
// (AGENTS.md §17) via kardianos/service.
package service

import (
	"context"
	"runtime"

	"github.com/kardianos/service"
)

// RunFunc runs the agent until ctx is cancelled.
type RunFunc func(ctx context.Context) error

type program struct {
	run    RunFunc
	cancel context.CancelFunc
	done   chan error
}

func (p *program) Start(service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan error, 1)
	go func() { p.done <- p.run(ctx) }()
	return nil
}

func (p *program) Stop(service.Service) error {
	if p.cancel != nil {
		p.cancel()
		return <-p.done
	}
	return nil
}

// Config returns the service definition.
func Config(configFile string) *service.Config {
	cfg := &service.Config{
		Name:        "observepilot-agent",
		DisplayName: "ObservePilot Agent",
		Description: "ObservePilot infrastructure observability agent",
		Arguments:   []string{"run", "--config", configFile},
		Option: service.KeyValue{
			"Restart":           "always",
			"RestartSec":        5,
			"LogOutput":         true,
			"SuccessExitStatus": "0",
		},
	}
	if runtime.GOOS == "linux" {
		cfg.UserName = "observepilot"
		cfg.Dependencies = []string{"After=network-online.target", "Wants=network-online.target"}
		cfg.Option["SystemdScript"] = systemdScript
	}
	if runtime.GOOS == "darwin" {
		cfg.Option["KeepAlive"] = true
		cfg.Option["RunAtLoad"] = true
	}
	return cfg
}

// New wraps run in a service.Service.
func New(configFile string, run RunFunc) (service.Service, error) {
	return service.New(&program{run: run}, Config(configFile))
}

// Control performs install / uninstall / start / stop / restart.
func Control(configFile, action string) error {
	s, err := New(configFile, func(context.Context) error { return nil })
	if err != nil {
		return err
	}
	return service.Control(s, action)
}

// Interactive reports whether the process runs in a terminal rather than under a service manager.
func Interactive() bool { return service.Interactive() }

// systemdScript mirrors deployments/systemd/observepilot-agent.service with
// the hardening options required by AGENTS.md §17.1.
const systemdScript = `[Unit]
Description={{.Description}}
ConditionFileIsExecutable={{.Path|cmdEscape}}
{{range $i, $dep := .Dependencies}}{{$dep}}
{{end}}
[Service]
Type=simple
StartLimitInterval=0
ExecStart={{.Path|cmdEscape}}{{range .Arguments}} {{.|cmd}}{{end}}
{{if .UserName}}User={{.UserName}}{{end}}
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
StateDirectory=observepilot
ConfigurationDirectory=observepilot
ReadWritePaths=/var/lib/observepilot
SupplementaryGroups=-docker -systemd-journal -adm

[Install]
WantedBy=multi-user.target
`
