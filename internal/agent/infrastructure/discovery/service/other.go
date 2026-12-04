//go:build !linux && !darwin && !windows

package service

// DefaultManager returns a no-op manager on unsupported platforms.
func DefaultManager() Manager { return noopManager{name: "none"} }
