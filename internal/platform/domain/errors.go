// Package domain contains platform-wide domain errors. Domain packages must
// not depend on Echo, PostgreSQL, Redis or telemetry databases (AGENTS.md §14.3).
package domain

import "errors"

// Domain errors mapped to transport status codes by the delivery layer.
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalid      = errors.New("invalid input")
	ErrForbidden    = errors.New("forbidden")
	ErrUnauthorized = errors.New("unauthorized")
	ErrExpired      = errors.New("expired")
	ErrQuota        = errors.New("quota exceeded")
	ErrUnavailable  = errors.New("dependency unavailable")
)
