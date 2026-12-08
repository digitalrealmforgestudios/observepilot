package telemetry

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Log pattern clustering (a compact variant of the Drain algorithm): lines
// are tokenised, variable tokens (numbers, IDs, IPs, timestamps, …) are
// masked, then lines with the same token count are merged into templates
// when enough tokens match. Thousands of near-identical error lines collapse
// into a handful of patterns.

const (
	wildcard          = "<*>"
	maxPatterns       = 500
	maxTokens         = 80
	similarity        = 0.6
	patternBuckets    = 30
	maxPatternSamples = 5000
)

var maskers = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\b`), "<TS>"},
	{regexp.MustCompile(`\b\d{2}:\d{2}:\d{2}(?:[.,]\d+)?\b`), "<TIME>"},
	{regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), "<UUID>"},
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "<EMAIL>"},
	{regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`), "<IP>"},
	{regexp.MustCompile(`(?i)\b(?:0x)?[0-9a-f]{12,}\b`), "<HEX>"},
	{regexp.MustCompile(`\b\d+(?:\.\d+)?(?:ms|µs|us|ns|s|m|h|kb|mb|gb|b|%)\b`), "<NUM>"},
	{regexp.MustCompile(`\b\d+(?:\.\d+)?\b`), "<NUM>"},
}

// maskLine replaces variable parts of a log line.
func maskLine(line string) string {
	if len(line) > 2000 {
		line = line[:2000]
	}
	for _, m := range maskers {
		line = m.re.ReplaceAllString(line, m.repl)
	}
	return line
}

func tokenize(line string) []string {
	toks := strings.Fields(line)
	if len(toks) > maxTokens {
		toks = append(toks[:maxTokens], wildcard)
	}
	return toks
}

type cluster struct {
	tokens   []string
	count    int
	first    time.Time
	last     time.Time
	sample   string
	levels   map[string]int
	services map[string]int
	buckets  []int
}

func (c *cluster) match(toks []string) float64 {
	if len(c.tokens) != len(toks) {
		return 0
	}
	same, params := 0, 0
	for i, t := range toks {
		switch {
		case c.tokens[i] == t:
			same++
		case strings.HasPrefix(c.tokens[i], "<") && strings.HasSuffix(c.tokens[i], ">"):
			params++
		}
	}
	return float64(same+params/2) / float64(len(toks))
}

func (c *cluster) merge(toks []string) {
	for i, t := range toks {
		if c.tokens[i] != t {
			c.tokens[i] = wildcard
		}
	}
}

// Patterns groups log lines into patterns.
func Patterns(entries []contract.LogEntry, start, end time.Time) []contract.LogPattern {
	groups := map[string][]*cluster{}
	var all []*cluster
	span := end.Sub(start)
	if span <= 0 {
		span = time.Hour
	}
	for _, e := range entries {
		toks := tokenize(maskLine(e.Line))
		if len(toks) == 0 {
			continue
		}
		key := groupKey(toks)
		var best *cluster
		bestScore := 0.0
		for _, c := range groups[key] {
			if s := c.match(toks); s > bestScore {
				best, bestScore = c, s
			}
		}
		if best == nil || bestScore < similarity {
			if len(all) >= maxPatterns {
				continue
			}
			best = &cluster{tokens: append([]string(nil), toks...), first: e.Timestamp, last: e.Timestamp, sample: e.Line,
				levels: map[string]int{}, services: map[string]int{}, buckets: make([]int, patternBuckets)}
			groups[key] = append(groups[key], best)
			all = append(all, best)
		} else {
			best.merge(toks)
		}
		best.count++
		if e.Timestamp.Before(best.first) {
			best.first = e.Timestamp
		}
		if e.Timestamp.After(best.last) {
			best.last = e.Timestamp
			best.sample = e.Line
		}
		if lvl := levelOf(e); lvl != "" {
			best.levels[lvl]++
		}
		if svc := firstLabel(e.Labels, "service_name", "container_name", "k8s_container_name"); svc != "" {
			best.services[svc]++
		}
		if !e.Timestamp.IsZero() {
			b := int(float64(e.Timestamp.Sub(start)) / float64(span) * patternBuckets)
			if b >= 0 && b < patternBuckets {
				best.buckets[b]++
			}
		}
	}
	total := 0
	for _, c := range all {
		total += c.count
	}
	out := make([]contract.LogPattern, 0, len(all))
	for _, c := range all {
		p := contract.LogPattern{Pattern: strings.Join(c.tokens, " "), Count: c.count, FirstSeen: c.first, LastSeen: c.last, Sample: c.sample,
			Levels: c.levels, Buckets: c.buckets}
		if total > 0 {
			p.Share = float64(c.count) / float64(total)
		}
		for s := range c.services {
			p.Services = append(p.Services, s)
		}
		sort.Strings(p.Services)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// groupKey buckets lines by length and first non-variable token (Drain's
// fixed-depth prefix tree).
func groupKey(toks []string) string {
	first := ""
	for _, t := range toks {
		if !strings.HasPrefix(t, "<") {
			first = t
			break
		}
	}
	return strings.Join([]string{itoa(len(toks)), first}, "|")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

var levelRe = regexp.MustCompile(`(?i)\b(trace|debug|info|notice|warn|warning|error|err|fatal|critical|panic)\b`)

func levelOf(e contract.LogEntry) string {
	if l := firstLabel(e.Labels, "detected_level", "severity_text", "level", "severity"); l != "" {
		return normalizeLevel(l)
	}
	if m := levelRe.FindString(e.Line); m != "" {
		return normalizeLevel(m)
	}
	return ""
}

func normalizeLevel(l string) string {
	switch strings.ToLower(l) {
	case "warn", "warning":
		return "warn"
	case "err", "error":
		return "error"
	case "fatal", "critical", "panic", "crit":
		return "fatal"
	case "debug", "trace":
		return "debug"
	}
	return strings.ToLower(l)
}

func firstLabel(l map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := l[k]; v != "" {
			return v
		}
	}
	return ""
}

// LogPatterns samples log lines matching the query and clusters them.
func (s *Service) LogPatterns(ctx context.Context, scope port.Scope, q LogQuery) (contract.LogPatternResult, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return contract.LogPatternResult{}, err
	}
	if q.Limit <= 0 || q.Limit > maxPatternSamples {
		q.Limit = maxPatternSamples
	}
	res, err := s.QueryLogs(ctx, scope, q)
	if err != nil {
		return contract.LogPatternResult{}, err
	}
	end := q.End
	if end.IsZero() {
		end = s.now()
	}
	start := q.Start
	if start.IsZero() {
		start = end.Add(-time.Hour)
	}
	return contract.LogPatternResult{Query: res.Query, Sampled: len(res.Entries), Start: start, End: end, Patterns: Patterns(res.Entries, start, end)}, nil
}
