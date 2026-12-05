// Package agent contains CLI use cases that act on the locally installed
// agent (install, restart, uninstall, local status / logs). Remote
// destructive operations are intentionally not offered (AGENTS.md §23.15).
package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ServiceName is the OS service name of the agent.
const ServiceName = "observepilot-agent"

// AgentBinary returns the path of the installed agent binary.
func AgentBinary() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files\ObservePilot\observe-agent.exe`
	}
	return "/usr/local/bin/observe-agent"
}

// Install downloads and runs the platform's install script on this machine.
func Install(ctx context.Context, apiURL, token string, stdout, stderr io.Writer) error {
	switch runtime.GOOS {
	case "linux":
	case "darwin":
		return fmt.Errorf("automatic install is not supported on macOS; run packaging/darwin/install.sh (see README → Installing agents)")
	default:
		return fmt.Errorf("automatic install is not supported on %s; see packaging/windows/install.ps1", runtime.GOOS)
	}
	script := strings.TrimRight(apiURL, "/") + "/install-agent.sh"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, script, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download install script: HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp("", "install-agent-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, io.LimitReader(resp.Body, 1<<20)); err != nil {
		return err
	}
	_ = tmp.Close()
	args := []string{"sh", tmp.Name()}
	if os.Geteuid() != 0 {
		args = append([]string{"sudo", "-E"}, args...)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "OBSERVEPILOT_URL="+apiURL, "OBSERVEPILOT_ENROLLMENT_TOKEN="+token)
	if _, err := exec.LookPath("cosign"); err != nil && os.Getenv("OBSERVEPILOT_SKIP_SIGNATURE") == "" {
		// The checksum is still verified; only the cosign signature check is skipped.
		_, _ = fmt.Fprintln(stderr, "cosign not found: verifying the release checksum only (install cosign to also verify the signature)")
		cmd.Env = append(cmd.Env, "OBSERVEPILOT_SKIP_SIGNATURE=1")
	}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, os.Stdin
	return cmd.Run()
}

// ServiceControl runs a service action (start, stop, restart, uninstall) on the local agent.
func ServiceControl(ctx context.Context, action string, stdout, stderr io.Writer) error {
	var args []string
	switch {
	case runtime.GOOS == "linux" && action != "uninstall":
		args = []string{"systemctl", action, ServiceName}
	default:
		args = []string{AgentBinary(), "service", action, "--config", defaultConfig()}
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		args = append([]string{"sudo"}, args...)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

// Logs shows the local agent service logs.
func Logs(ctx context.Context, follow bool, lines int, stdout, stderr io.Writer) error {
	var args []string
	switch runtime.GOOS {
	case "linux":
		args = []string{"journalctl", "-u", ServiceName, "-n", fmt.Sprint(lines), "--no-pager"}
		if follow {
			args = append(args, "-f")
		}
	case "darwin":
		args = []string{"tail", "-n", fmt.Sprint(lines)}
		if follow {
			args = append(args, "-f")
		}
		args = append(args, "/usr/local/var/log/"+ServiceName+".err.log")
	default:
		return errors.New("view agent logs in the Windows Event Viewer (Application log, source observepilot-agent)")
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

// LocalStatus queries the agent's loopback health endpoint.
func LocalStatus(ctx context.Context, addr string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/status", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("local agent not reachable on %s: %w", addr, err)
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func defaultConfig() string {
	switch runtime.GOOS {
	case "windows":
		return `C:\ProgramData\ObservePilot\agent.yaml`
	case "darwin":
		return "/usr/local/etc/observepilot/agent.yaml"
	default:
		return "/etc/observepilot/agent.yaml"
	}
}
