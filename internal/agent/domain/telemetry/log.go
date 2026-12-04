package telemetry

import (
	"strings"
	"time"
)

// Severity follows the OpenTelemetry log severity number ranges.
type Severity int

// Severity values.
const (
	SeverityUnspecified Severity = 0
	SeverityTrace       Severity = 1
	SeverityDebug       Severity = 5
	SeverityInfo        Severity = 9
	SeverityWarn        Severity = 13
	SeverityError       Severity = 17
	SeverityFatal       Severity = 21
)

// String returns the canonical severity text.
func (s Severity) String() string {
	switch {
	case s >= SeverityFatal:
		return "FATAL"
	case s >= SeverityError:
		return "ERROR"
	case s >= SeverityWarn:
		return "WARN"
	case s >= SeverityInfo:
		return "INFO"
	case s >= SeverityDebug:
		return "DEBUG"
	case s >= SeverityTrace:
		return "TRACE"
	default:
		return "UNSPECIFIED"
	}
}

// LogRecord is a single log entry.
type LogRecord struct {
	Time         time.Time
	ObservedTime time.Time
	Severity     Severity
	SeverityText string
	Body         string
	Attributes   map[string]string
	Resource     map[string]string
}

// InferSeverity guesses a severity from the log line content. It is used when
// the source does not carry structured severity information.
func InferSeverity(line string, stream string) Severity {
	head := line
	if len(head) > 200 {
		head = head[:200]
	}
	l := strings.ToLower(head)
	switch {
	case containsAny(l, "fatal", "panic", "critical", "emerg"):
		return SeverityFatal
	case containsAny(l, "error", " err ", "level=err", "\"level\":\"error\"", "exception"):
		return SeverityError
	case containsAny(l, "warn"):
		return SeverityWarn
	case containsAny(l, "debug", "level=debug"):
		return SeverityDebug
	case containsAny(l, "trace"):
		return SeverityTrace
	case containsAny(l, "info", "notice"):
		return SeverityInfo
	}
	if stream == "stderr" {
		return SeverityWarn
	}
	return SeverityInfo
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
