//go:build linux

package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-systemd/v22/dbus"
	godbus "github.com/godbus/dbus/v5"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// DefaultManager returns systemd when running under systemd, otherwise a
// no-op manager (OpenRC / SysV can be added behind the same interface).
func DefaultManager() Manager {
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return &Systemd{}
	}
	if os.Getenv("HOST_RUN") != "" {
		if _, err := os.Stat(os.Getenv("HOST_RUN") + "/systemd/system"); err == nil {
			return &Systemd{}
		}
	}
	return noopManager{name: "none"}
}

// Systemd queries systemd over D-Bus.
type Systemd struct{}

// Name implements Manager.
func (s *Systemd) Name() string { return "systemd" }

// Available implements Manager.
func (s *Systemd) Available(ctx context.Context) error {
	conn, err := dbus.NewSystemConnectionContext(ctx)
	if err != nil {
		if isPermission(err) {
			return collector.ErrPermissionDenied
		}
		return collector.ErrUnavailable
	}
	conn.Close()
	return nil
}

// List implements Manager.
func (s *Systemd) List(ctx context.Context) ([]resource.SystemServiceInfo, error) {
	conn, err := dbus.NewSystemConnectionContext(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	units, err := conn.ListUnitsByPatternsContext(ctx, nil, []string{"*.service"})
	if err != nil {
		return nil, err
	}
	out := make([]resource.SystemServiceInfo, 0, len(units))
	for _, u := range units {
		if u.LoadState == "not-found" {
			continue
		}
		info := resource.SystemServiceInfo{
			Name: strings.TrimSuffix(u.Name, ".service"), Description: u.Description, Manager: "systemd",
			LoadState: u.LoadState, ActiveState: u.ActiveState, SubState: u.SubState,
		}
		if props, err := conn.GetUnitTypePropertiesContext(ctx, u.Name, "Service"); err == nil {
			info.MainPID = int32(asUint(props["MainPID"]))
			info.RestartCount = int64(asUint(props["NRestarts"]))
			if m := asUint(props["MemoryCurrent"]); m != 0 && m != ^uint64(0) {
				info.MemoryBytes = m
			}
			if c := asUint(props["CPUUsageNSec"]); c != ^uint64(0) {
				info.CPUNanos = c
			}
			if ts := asUint(props["ExecMainStartTimestamp"]); ts > 0 {
				info.StartedAt = time.UnixMicro(int64(ts))
			}
		}
		if p, err := conn.GetUnitPropertyContext(ctx, u.Name, "UnitFileState"); err == nil {
			info.Enabled = strings.Trim(p.Value.String(), `"`)
		}
		out = append(out, info)
	}
	return out, nil
}

// Watch implements Watcher using D-Bus PropertiesChanged signals.
func (s *Systemd) Watch(ctx context.Context, trigger func(reason string)) error {
	conn, err := dbus.NewSystemConnectionContext(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.Subscribe(); err != nil {
		return err
	}
	updates := make(chan *dbus.PropertiesUpdate, 256)
	errs := make(chan error, 16)
	conn.SetPropertiesSubscriber(updates, errs)
	for {
		select {
		case <-ctx.Done():
			return nil
		case u := <-updates:
			if u != nil && strings.HasSuffix(u.UnitName, ".service") {
				if _, ok := u.Changed["ActiveState"]; ok {
					trigger("dbus:" + u.UnitName)
				}
			}
		case err := <-errs:
			if err != nil {
				return err
			}
		}
	}
}

func asUint(v any) uint64 {
	switch x := v.(type) {
	case uint64:
		return x
	case uint32:
		return uint64(x)
	case int64:
		return uint64(x)
	case int32:
		return uint64(x)
	case godbus.Variant:
		return asUint(x.Value())
	}
	return 0
}

func isPermission(err error) bool {
	return errors.Is(err, os.ErrPermission) || strings.Contains(strings.ToLower(err.Error()), "permission denied") ||
		strings.Contains(err.Error(), "AccessDenied")
}
