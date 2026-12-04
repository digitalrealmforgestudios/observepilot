package configuration

import (
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// CollectorSetting is the effective setting of one schedulable module after
// local configuration and remote overrides have been merged.
type CollectorSetting struct {
	Enabled  bool
	Interval time.Duration
}

// ApplyOverride returns the effective setting for a module given the remote
// configuration. Invalid remote values are ignored (fail-safe).
func ApplyOverride(base CollectorSetting, name string, rc *contract.RemoteConfig) CollectorSetting {
	if rc == nil {
		return base
	}
	ov, ok := rc.Collectors[name]
	if !ok {
		return base
	}
	out := base
	if ov.Enabled != nil {
		out.Enabled = *ov.Enabled
	}
	if ov.Interval != "" {
		if d, err := time.ParseDuration(ov.Interval); err == nil && d >= time.Second {
			out.Interval = d
		}
	}
	return out
}
