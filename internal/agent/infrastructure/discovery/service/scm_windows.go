//go:build windows

package service

import (
	"context"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// DefaultManager returns the Windows Service Control Manager.
func DefaultManager() Manager { return &SCM{} }

// SCM queries the Windows Service Control Manager.
type SCM struct{}

// Name implements Manager.
func (s *SCM) Name() string { return "windows" }

// Available implements Manager.
func (s *SCM) Available(context.Context) error {
	m, err := mgr.Connect()
	if err != nil {
		return collector.ErrPermissionDenied
	}
	_ = m.Disconnect()
	return nil
}

// List implements Manager.
func (s *SCM) List(ctx context.Context) ([]resource.SystemServiceInfo, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, err
	}
	defer func() { _ = m.Disconnect() }()
	names, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	out := make([]resource.SystemServiceInfo, 0, len(names))
	for _, n := range names {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		sv, err := m.OpenService(n)
		if err != nil {
			continue
		}
		info := resource.SystemServiceInfo{Name: n, Manager: "windows", LoadState: "loaded"}
		if cfg, err := sv.Config(); err == nil {
			info.Description = cfg.DisplayName
			switch cfg.StartType {
			case mgr.StartAutomatic:
				info.Enabled = "enabled"
			case mgr.StartDisabled:
				info.Enabled = "disabled"
			default:
				info.Enabled = "manual"
			}
		}
		if st, err := sv.Query(); err == nil {
			info.MainPID = int32(st.ProcessId)
			switch st.State {
			case svc.Running:
				info.ActiveState, info.SubState = "active", "running"
			case svc.Stopped:
				info.ActiveState, info.SubState = "inactive", "dead"
			default:
				info.ActiveState, info.SubState = "activating", "pending"
			}
		}
		sv.Close()
		out = append(out, info)
	}
	return out, nil
}
