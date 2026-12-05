//go:build linux || (!darwin && !windows)

package service

import (
	"context"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/collector"
	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/resource"
)

// noopManager is used when no supported service manager is available
// (non-systemd Linux and platforms without a dedicated implementation).
type noopManager struct{ name string }

func (n noopManager) Name() string { return n.name }
func (n noopManager) Available(context.Context) error {
	return collector.ErrUnavailable
}
func (n noopManager) List(context.Context) ([]resource.SystemServiceInfo, error) {
	return nil, collector.ErrUnavailable
}
