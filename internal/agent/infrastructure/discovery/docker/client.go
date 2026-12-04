// Package docker implements Docker Engine discovery (containers, images,
// networks, volumes, Compose projects) with event-driven updates and
// periodic reconciliation (AGENTS.md §5).
package docker

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/docker/docker/client"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
)

// DefaultEndpoint is the local Docker socket. The socket is never exposed
// over the network by the agent (AGENTS.md §23.7).
const DefaultEndpoint = "unix:///var/run/docker.sock"

// Connect creates a Docker client for endpoint (empty → DOCKER_HOST or default socket).
func Connect(endpoint string) (*client.Client, error) {
	opts := []client.Opt{client.WithAPIVersionNegotiation()}
	switch {
	case endpoint != "":
		opts = append(opts, client.WithHost(endpoint))
	case os.Getenv("DOCKER_HOST") != "":
		opts = append(opts, client.FromEnv)
	default:
		opts = append(opts, client.WithHost(DefaultEndpoint))
	}
	return client.NewClientWithOpts(opts...)
}

// Classify maps a Docker connection error to collector sentinel errors.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "permission denied"):
		return errors.Join(collector.ErrPermissionDenied, err)
	case client.IsErrConnectionFailed(err), strings.Contains(msg, "no such file"), strings.Contains(msg, "connection refused"),
		strings.Contains(msg, "cannot connect to the docker daemon"):
		return errors.Join(collector.ErrUnavailable, err)
	}
	return err
}

// Ping checks Docker availability with a short timeout.
func Ping(ctx context.Context, cli *client.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := cli.Ping(ctx)
	return Classify(err)
}
