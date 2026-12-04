package telemetry

import "time"

// Span is a minimal trace span model. ObservePilot does not instrument
// applications itself; spans are produced by probes (e.g. HTTP checks) and
// forwarded to Tempo when trace storage is enabled.
type Span struct {
	TraceID    [16]byte
	SpanID     [8]byte
	ParentID   [8]byte
	Name       string
	Kind       int
	Start      time.Time
	End        time.Time
	StatusOK   bool
	StatusMsg  string
	Attributes map[string]string
	Resource   map[string]string
}
