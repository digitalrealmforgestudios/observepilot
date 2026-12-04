package pipeline

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Processor transforms telemetry in place. Returning a shorter slice drops items.
type Processor interface {
	Name() string
	ProcessMetrics(ms []telemetry.Metric) []telemetry.Metric
	ProcessLogs(ls []telemetry.LogRecord) []telemetry.LogRecord
}

// FilterProcessor includes / excludes metrics by name using regular expressions.
type FilterProcessor struct {
	mu      sync.RWMutex
	include []*regexp.Regexp
	exclude []*regexp.Regexp
}

// NewFilterProcessor compiles include / exclude patterns.
func NewFilterProcessor(include, exclude []string) (*FilterProcessor, error) {
	f := &FilterProcessor{}
	return f, f.Update(include, exclude)
}

// Update replaces the patterns (used on config reload).
func (f *FilterProcessor) Update(include, exclude []string) error {
	inc, err := compileAll(include)
	if err != nil {
		return err
	}
	exc, err := compileAll(exclude)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.include, f.exclude = inc, exc
	f.mu.Unlock()
	return nil
}

// Name implements Processor.
func (f *FilterProcessor) Name() string { return "filter" }

// ProcessMetrics implements Processor.
func (f *FilterProcessor) ProcessMetrics(ms []telemetry.Metric) []telemetry.Metric {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if len(f.include) == 0 && len(f.exclude) == 0 {
		return ms
	}
	out := ms[:0]
	for _, m := range ms {
		if len(f.include) > 0 && !matchAny(f.include, m.Name) {
			continue
		}
		if matchAny(f.exclude, m.Name) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// ProcessLogs implements Processor.
func (f *FilterProcessor) ProcessLogs(ls []telemetry.LogRecord) []telemetry.LogRecord { return ls }

// RedactionProcessor masks secrets in log bodies and attribute values.
type RedactionProcessor struct {
	mu       sync.RWMutex
	rules    []redactRule
	Redacted atomic.Int64
}

type redactRule struct {
	re   *regexp.Regexp
	repl string
}

// defaultRedactRules cover common credential formats. The replacement keeps
// the key so logs stay readable while the secret value is masked.
var defaultRedactRules = []struct{ pattern, repl string }{
	{`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|client[_-]?secret)("?\s*[=:]\s*"?)([^\s",&]+)`, "${1}${2}***"},
	{`(?i)(authorization:\s*(?:bearer|basic)\s+)([A-Za-z0-9\-\._~\+/=]+)`, "${1}***"},
	{`\bAKIA[0-9A-Z]{16}\b`, "***REDACTED***"},
	{`(?i)\b((?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|amqps?)://[^:/\s@]+:)([^@\s]+)(@)`, "${1}***${3}"},
}

// NewRedactionProcessor compiles redaction patterns. Default rules are always
// applied; extra patterns replace the whole match.
func NewRedactionProcessor(extra []string) (*RedactionProcessor, error) {
	r := &RedactionProcessor{}
	return r, r.Update(extra)
}

// Update replaces extra patterns.
func (r *RedactionProcessor) Update(extra []string) error {
	rules := make([]redactRule, 0, len(defaultRedactRules)+len(extra))
	for _, d := range defaultRedactRules {
		rules = append(rules, redactRule{re: regexp.MustCompile(d.pattern), repl: d.repl})
	}
	res, err := compileAll(extra)
	if err != nil {
		return err
	}
	for _, re := range res {
		rules = append(rules, redactRule{re: re, repl: "***REDACTED***"})
	}
	r.mu.Lock()
	r.rules = rules
	r.mu.Unlock()
	return nil
}

// Name implements Processor.
func (r *RedactionProcessor) Name() string { return "redaction" }

// ProcessMetrics implements Processor (metric attributes are not free text).
func (r *RedactionProcessor) ProcessMetrics(ms []telemetry.Metric) []telemetry.Metric { return ms }

// ProcessLogs implements Processor.
func (r *RedactionProcessor) ProcessLogs(ls []telemetry.LogRecord) []telemetry.LogRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for i := range ls {
		ls[i].Body = r.redact(ls[i].Body)
		for k, v := range ls[i].Attributes {
			ls[i].Attributes[k] = r.redact(v)
		}
	}
	return ls
}

// Redact masks secrets in s.
func (r *RedactionProcessor) Redact(s string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.redact(s)
}

func (r *RedactionProcessor) redact(s string) string {
	for _, rule := range r.rules {
		if rule.re.MatchString(s) {
			r.Redacted.Add(1)
			s = rule.re.ReplaceAllString(s, rule.repl)
		}
	}
	return s
}

// NormalizeProcessor trims attribute keys, lower-cases them and truncates
// overly long values to protect storage from accidental cardinality.
type NormalizeProcessor struct {
	MaxValueLen int
}

// Name implements Processor.
func (n *NormalizeProcessor) Name() string { return "normalize" }

// ProcessMetrics implements Processor.
func (n *NormalizeProcessor) ProcessMetrics(ms []telemetry.Metric) []telemetry.Metric {
	for i := range ms {
		ms[i].Resource = n.normalize(ms[i].Resource)
		for j := range ms[i].Points {
			ms[i].Points[j].Attributes = n.normalize(ms[i].Points[j].Attributes)
		}
	}
	return ms
}

// ProcessLogs implements Processor.
func (n *NormalizeProcessor) ProcessLogs(ls []telemetry.LogRecord) []telemetry.LogRecord {
	for i := range ls {
		ls[i].Attributes = n.normalize(ls[i].Attributes)
		if n.MaxValueLen > 0 && len(ls[i].Body) > 64*1024 {
			ls[i].Body = ls[i].Body[:64*1024] + "…[truncated]"
		}
	}
	return ls
}

func (n *NormalizeProcessor) normalize(m map[string]string) map[string]string {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		if n.MaxValueLen > 0 && len(v) > n.MaxValueLen {
			v = v[:n.MaxValueLen]
		}
		out[k] = v
	}
	return out
}

// CardinalityGuard caps the number of points per metric name in a single
// emission to protect against runaway cardinality (e.g. thousands of
// containers or processes). Excess points are dropped and counted.
type CardinalityGuard struct {
	MaxPoints int
	Dropped   atomic.Int64
}

// Name implements Processor.
func (c *CardinalityGuard) Name() string { return "cardinality_guard" }

// ProcessMetrics implements Processor.
func (c *CardinalityGuard) ProcessMetrics(ms []telemetry.Metric) []telemetry.Metric {
	if c.MaxPoints <= 0 {
		return ms
	}
	for i := range ms {
		if len(ms[i].Points) > c.MaxPoints {
			c.Dropped.Add(int64(len(ms[i].Points) - c.MaxPoints))
			ms[i].Points = ms[i].Points[:c.MaxPoints]
		}
	}
	return ms
}

// ProcessLogs implements Processor.
func (c *CardinalityGuard) ProcessLogs(ls []telemetry.LogRecord) []telemetry.LogRecord { return ls }

func compileAll(patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		if strings.TrimSpace(p) == "" {
			continue
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("invalid pattern %q: %w", p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
