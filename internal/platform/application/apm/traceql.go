package apm

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Attribute names (OpenTelemetry semantic conventions, old and new).
const (
	attrProject = "resource.observepilot.project.id"
	attrService = "resource.service.name"
	attrEnv     = "resource.deployment.environment"
)

// selectAttrs are returned with every matched span (span list view).
var selectAttrs = []string{
	"resource.service.name", "span.http.request.method", "span.http.method", "span.http.response.status_code",
	"span.http.status_code", "span.http.route", "span.url.full", "span.http.url", "span.db.system", "span.rpc.method",
}

// selectIntrinsics are intrinsic fields also selected when supported.
var selectIntrinsics = []string{"status", "kind"}

var (
	attrKeyRe  = regexp.MustCompile(`^(span|resource|event|link|instrumentation)?\.[A-Za-z_][A-Za-z0-9_.\-/:]*$`)
	intrinsics = map[string]bool{"name": true, "status": true, "kind": true, "duration": true, "rootName": true, "rootServiceName": true,
		"traceDuration": true, "statusMessage": true, "event:name": true, "trace:duration": true, "trace:rootName": true, "trace:rootService": true,
		"span:duration": true, "span:name": true, "span:kind": true, "span:status": true, "span:statusMessage": true}
	enumValues = map[string]map[string]bool{
		"status":      {"error": true, "ok": true, "unset": true},
		"span:status": {"error": true, "ok": true, "unset": true},
		"kind":        {"server": true, "client": true, "producer": true, "consumer": true, "internal": true, "unspecified": true},
		"span:kind":   {"server": true, "client": true, "producer": true, "consumer": true, "internal": true, "unspecified": true},
	}
	durationKeys = map[string]bool{"duration": true, "traceDuration": true, "trace:duration": true, "span:duration": true}
	validOps     = map[string]bool{"=": true, "!=": true, "=~": true, "!~": true, ">": true, ">=": true, "<": true, "<=": true}
)

// quote returns a TraceQL string literal.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

// durationLiteral converts a Go duration (or a number of milliseconds) into
// a TraceQL duration literal.
func durationLiteral(v string) (string, error) {
	v = strings.TrimSpace(v)
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		return strconv.FormatInt(int64(n*float64(time.Millisecond)), 10) + "ns", nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return "", fmt.Errorf("%w: invalid duration %q", domain.ErrInvalid, v)
	}
	return strconv.FormatInt(d.Nanoseconds(), 10) + "ns", nil
}

// condition builds one TraceQL comparison from a user filter.
func condition(f contract.TraceFilter) (string, error) {
	key := strings.TrimSpace(f.Key)
	op := strings.TrimSpace(f.Op)
	if op == "" {
		op = "="
	}
	if !validOps[op] {
		return "", fmt.Errorf("%w: invalid operator %q", domain.ErrInvalid, op)
	}
	if !intrinsics[key] && !attrKeyRe.MatchString(key) {
		return "", fmt.Errorf("%w: invalid attribute %q (use span.<name>, resource.<name> or an intrinsic)", domain.ErrInvalid, key)
	}
	val := strings.TrimSpace(f.Value)
	switch {
	case enumValues[key] != nil:
		v := strings.ToLower(val)
		if !enumValues[key][v] || (op != "=" && op != "!=") {
			return "", fmt.Errorf("%w: invalid value %q for %s", domain.ErrInvalid, val, key)
		}
		return key + " " + op + " " + v, nil
	case durationKeys[key]:
		lit, err := durationLiteral(val)
		if err != nil {
			return "", err
		}
		if op == "=~" || op == "!~" {
			return "", fmt.Errorf("%w: regex not allowed on %s", domain.ErrInvalid, key)
		}
		return key + " " + op + " " + lit, nil
	case op == "=~" || op == "!~":
		if _, err := regexp.Compile(val); err != nil {
			return "", fmt.Errorf("%w: invalid regular expression: %v", domain.ErrInvalid, err)
		}
		return key + " " + op + " " + quote(val), nil
	}
	if val == "true" || val == "false" {
		return key + " " + op + " " + val, nil
	}
	if n, err := strconv.ParseFloat(val, 64); err == nil && (op == ">" || op == ">=" || op == "<" || op == "<=" || isNumericKey(key)) {
		return key + " " + op + " " + strconv.FormatFloat(n, 'f', -1, 64), nil
	}
	if op != "=" && op != "!=" {
		return "", fmt.Errorf("%w: operator %s requires a number", domain.ErrInvalid, op)
	}
	return key + " " + op + " " + quote(val), nil
}

func isNumericKey(k string) bool {
	return strings.HasSuffix(k, "status_code") || strings.HasSuffix(k, ".port") || strings.HasSuffix(k, "_count") || strings.HasSuffix(k, ".size")
}

// BuildTraceQL converts a structured search into TraceQL scoped to the
// caller's project. The returned query has no select() clause.
func BuildTraceQL(req contract.TraceSearchRequest, scope port.Scope) (string, error) {
	if strings.TrimSpace(req.Query) != "" {
		return ScopeTraceQL(req.Query, scope)
	}
	var conds []string
	add := func(c string) { conds = append(conds, c) }
	if scope.ProjectID != "" {
		add(attrProject + " = " + quote(scope.ProjectID))
	}
	if req.Service != "" {
		add(attrService + " = " + quote(req.Service))
	}
	if req.Environment != "" {
		add(attrEnv + " = " + quote(req.Environment))
	}
	if req.Operation != "" {
		add("name = " + quote(req.Operation))
	}
	if req.Status != "" {
		c, err := condition(contract.TraceFilter{Key: "status", Op: "=", Value: req.Status})
		if err != nil {
			return "", err
		}
		add(c)
	}
	if req.Kind != "" {
		c, err := condition(contract.TraceFilter{Key: "kind", Op: "=", Value: req.Kind})
		if err != nil {
			return "", err
		}
		add(c)
	}
	if req.MinDuration != "" {
		lit, err := durationLiteral(req.MinDuration)
		if err != nil {
			return "", err
		}
		add("duration >= " + lit)
	}
	if req.MaxDuration != "" {
		lit, err := durationLiteral(req.MaxDuration)
		if err != nil {
			return "", err
		}
		add("duration <= " + lit)
	}
	if req.HTTPMethod != "" {
		m := quote(strings.ToUpper(req.HTTPMethod))
		add("(span.http.request.method = " + m + " || span.http.method = " + m + ")")
	}
	if req.HTTPStatus != "" {
		s := strings.ToLower(strings.TrimSpace(req.HTTPStatus))
		if len(s) == 3 && strings.HasSuffix(s, "xx") && s[0] >= '1' && s[0] <= '5' {
			lo := int(s[0]-'0') * 100
			add(fmt.Sprintf("((span.http.response.status_code >= %d && span.http.response.status_code < %d) || (span.http.status_code >= %d && span.http.status_code < %d))", lo, lo+100, lo, lo+100))
		} else if n, err := strconv.Atoi(s); err == nil && n >= 100 && n < 600 {
			add(fmt.Sprintf("(span.http.response.status_code = %d || span.http.status_code = %d)", n, n))
		} else {
			return "", fmt.Errorf("%w: http_status must be a code (500) or class (5xx)", domain.ErrInvalid)
		}
	}
	if req.HTTPRoute != "" {
		add("span.http.route = " + quote(req.HTTPRoute))
	}
	for _, f := range req.Filters {
		c, err := condition(f)
		if err != nil {
			return "", err
		}
		add(c)
	}
	if req.RootOnly {
		add("nestedSetParent < 0")
	}
	if len(conds) == 0 {
		return "{ }", nil
	}
	return "{ " + strings.Join(conds, " && ") + " }", nil
}

// WithSelect appends the select() clause for the span list view.
func WithSelect(q string, intrinsicsToo bool) string {
	attrs := append([]string(nil), selectAttrs...)
	if intrinsicsToo {
		attrs = append(attrs, selectIntrinsics...)
	}
	return q + " | select(" + strings.Join(attrs, ", ") + ")"
}

// ScopeTraceQL restricts a raw TraceQL query to the caller's project by
// adding a condition inside its first spanset. The organization boundary is
// enforced by Tempo multi-tenancy regardless of the query.
func ScopeTraceQL(q string, scope port.Scope) (string, error) {
	q = strings.TrimSpace(q)
	if len(q) > 8<<10 {
		return "", fmt.Errorf("%w: query too long", domain.ErrInvalid)
	}
	open := strings.IndexByte(q, '{')
	if open < 0 || strings.TrimSpace(q[:open]) != "" && !strings.HasPrefix(strings.TrimSpace(q[:open]), "(") {
		return "", fmt.Errorf("%w: TraceQL must start with a spanset, e.g. { resource.service.name = \"api\" }", domain.ErrInvalid)
	}
	if scope.ProjectID == "" {
		return q, nil
	}
	end, err := matchingBrace(q, open)
	if err != nil {
		return "", err
	}
	inner := strings.TrimSpace(q[open+1 : end])
	cond := attrProject + " = " + quote(scope.ProjectID)
	if inner != "" {
		cond += " && (" + inner + ")"
	}
	return q[:open] + "{ " + cond + " }" + q[end+1:], nil
}

// matchingBrace returns the index of the brace closing the one at open,
// ignoring braces inside string literals.
func matchingBrace(q string, open int) (int, error) {
	depth := 0
	inStr := false
	for i := open; i < len(q); i++ {
		c := q[i]
		if inStr {
			switch c {
			case '\\':
				i++
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, fmt.Errorf("%w: unbalanced braces in TraceQL", domain.ErrInvalid)
}
