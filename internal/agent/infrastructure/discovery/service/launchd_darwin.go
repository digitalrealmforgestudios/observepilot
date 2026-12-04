//go:build darwin

package service

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// DefaultManager returns launchd on macOS.
func DefaultManager() Manager { return &Launchd{} }

// Launchd lists launchd jobs via `launchctl list`.
type Launchd struct{}

// Name implements Manager.
func (l *Launchd) Name() string { return "launchd" }

// Available implements Manager.
func (l *Launchd) Available(context.Context) error {
	if _, err := exec.LookPath("launchctl"); err != nil {
		return collector.ErrUnavailable
	}
	return nil
}

// List implements Manager. Apple internal jobs (com.apple.*) are skipped to
// keep the inventory focused on user-installed services.
func (l *Launchd) List(ctx context.Context) ([]resource.SystemServiceInfo, error) {
	out, err := exec.CommandContext(ctx, "launchctl", "list").Output()
	if err != nil {
		return nil, err
	}
	return parseLaunchctl(out), nil
}

func parseLaunchctl(out []byte) []resource.SystemServiceInfo {
	var list []resource.SystemServiceInfo
	sc := bufio.NewScanner(bytes.NewReader(out))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue // header: PID Status Label
		}
		f := strings.Fields(sc.Text())
		if len(f) < 3 {
			continue
		}
		label := f[2]
		if strings.HasPrefix(label, "com.apple.") || strings.HasPrefix(label, "application.") {
			continue
		}
		info := resource.SystemServiceInfo{Name: label, Manager: "launchd", LoadState: "loaded", Enabled: "enabled"}
		if pid, err := strconv.Atoi(f[0]); err == nil && pid > 0 {
			info.MainPID = int32(pid)
			info.ActiveState, info.SubState = "active", "running"
		} else {
			info.ActiveState, info.SubState = "inactive", "dead"
			if code, err := strconv.Atoi(f[1]); err == nil && code != 0 {
				info.ActiveState, info.SubState = "failed", "exit-code-"+f[1]
			}
		}
		list = append(list, info)
	}
	return list
}
