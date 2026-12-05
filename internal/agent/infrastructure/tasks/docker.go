// Package tasks implements the agent's on-demand task handlers.
package tasks

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/client"

	apptasks "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/tasks"
	dockerdisc "github.com/digitalrealmforgestudios/observepilot/internal/agent/infrastructure/discovery/docker"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// DockerInspect returns `docker inspect` for one container with
// environment values, labels and URL credentials redacted.
type DockerInspect struct {
	endpoint string
	once     sync.Once
	cli      *client.Client
	err      error
}

// NewDockerInspect creates the handler for a Docker endpoint (empty = default socket).
func NewDockerInspect(endpoint string) *DockerInspect { return &DockerInspect{endpoint: endpoint} }

// Kind implements tasks.Handler.
func (d *DockerInspect) Kind() string { return contract.TaskDockerInspect }

var containerID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// DockerInspectResult is the task result.
type DockerInspectResult struct {
	Inspect  map[string]any `json:"inspect"`
	Redacted int            `json:"redacted"`
}

// Run implements tasks.Handler.
func (d *DockerInspect) Run(ctx context.Context, params json.RawMessage) (any, error) {
	var p contract.DockerInspectParams
	if err := apptasks.Decode(params, &p); err != nil {
		return nil, err
	}
	id := strings.TrimPrefix(p.ContainerID, "docker://")
	if !containerID.MatchString(id) {
		return nil, apptasks.Errorf(contract.TaskCodeInvalid, "invalid container id")
	}
	d.once.Do(func() { d.cli, d.err = dockerdisc.Connect(d.endpoint) })
	if d.err != nil {
		return nil, apptasks.Errorf(contract.TaskCodeUnavailable, "docker: %v", d.err)
	}
	_, raw, err := d.cli.ContainerInspectWithRaw(ctx, id, true)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil, apptasks.Errorf(contract.TaskCodeInvalid, "container %s not found (removed?)", id)
		}
		return nil, apptasks.Errorf(contract.TaskCodeUnavailable, "docker: %v", dockerdisc.Classify(err))
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return DockerInspectResult{Inspect: m, Redacted: redactInspect(m)}, nil
}

// redactInspect hides secrets in Config.Env, Config.Labels and
// HostConfig / Args values; it returns the number of hidden values.
func redactInspect(m map[string]any) int {
	n := 0
	if cfg, ok := m["Config"].(map[string]any); ok {
		if env, ok := cfg["Env"].([]any); ok {
			strs := make([]string, 0, len(env))
			for _, e := range env {
				if s, ok := e.(string); ok {
					strs = append(strs, s)
				}
			}
			red, c := apptasks.RedactEnv(strs)
			n += c
			out := make([]any, len(red))
			for i, s := range red {
				out[i] = s
			}
			cfg["Env"] = out
		}
		if labels, ok := cfg["Labels"].(map[string]any); ok {
			n += redactAnyMap(labels)
		}
		for _, key := range []string{"Cmd", "Entrypoint"} {
			if args, ok := cfg[key].([]any); ok {
				n += redactArgs(args)
			}
		}
	}
	if args, ok := m["Args"].([]any); ok {
		n += redactArgs(args)
	}
	return n
}

func redactAnyMap(m map[string]any) int {
	n := 0
	for k, v := range m {
		if s, ok := v.(string); ok {
			if nv, changed := apptasks.RedactValue(k, s); changed {
				m[k] = nv
				n++
			}
		}
	}
	return n
}

// redactArgs hides values of "--password=x" / "--token x" style arguments.
func redactArgs(args []any) int {
	n := 0
	for i, a := range args {
		s, ok := a.(string)
		if !ok {
			continue
		}
		if k, v, found := strings.Cut(s, "="); found && strings.HasPrefix(k, "-") {
			if nv, changed := apptasks.RedactValue(strings.TrimLeft(k, "-"), v); changed {
				args[i] = k + "=" + nv
				n++
			}
			continue
		}
		if i > 0 {
			if prev, ok := args[i-1].(string); ok && strings.HasPrefix(prev, "-") && apptasks.SensitiveKey(strings.TrimLeft(prev, "-")) {
				args[i] = apptasks.Redacted
				n++
			}
		}
	}
	return n
}
