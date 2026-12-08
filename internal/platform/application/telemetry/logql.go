package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/auth"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain/organization"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// ScopeLogQL adds the project matcher to every stream selector of a LogQL
// query (log or metric query). Braces inside string literals ("…", `…`) are
// ignored. The organization boundary is the Loki tenant regardless.
func ScopeLogQL(q string, scope port.Scope) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", fmt.Errorf("%w: query is required", domain.ErrInvalid)
	}
	if len(q) > 16<<10 {
		return "", fmt.Errorf("%w: query too long", domain.ErrInvalid)
	}
	if !strings.Contains(q, "{") {
		return "", fmt.Errorf("%w: LogQL needs a stream selector, e.g. {service_name=\"api\"}", domain.ErrInvalid)
	}
	if scope.ProjectID == "" {
		return q, nil
	}
	if !labelValueRe.MatchString(scope.ProjectID) {
		return "", domain.ErrInvalid
	}
	matcher := `observepilot_project_id="` + scope.ProjectID + `"`
	var b strings.Builder
	var quote byte
	for i := 0; i < len(q); i++ {
		c := q[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && quote == '"' && i+1 < len(q) {
				i++
				b.WriteByte(q[i])
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '`':
			quote = c
			b.WriteByte(c)
		case '{':
			b.WriteString("{" + matcher)
			// Separator unless the selector is empty.
			j := i + 1
			for j < len(q) && q[j] == ' ' {
				j++
			}
			if j < len(q) && q[j] != '}' {
				b.WriteString(", ")
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

// LogMetrics evaluates a LogQL metric query over a range (metrics derived
// from logs: error counts, rates by service, …).
func (s *Service) LogMetrics(ctx context.Context, scope port.Scope, req contract.LogMetricRequest) (contract.MetricQueryResult, error) {
	if _, err := auth.Require(ctx, scope.OrganizationID, organization.PermRead); err != nil {
		return contract.MetricQueryResult{}, err
	}
	q, err := ScopeLogQL(req.Query, scope)
	if err != nil {
		return contract.MetricQueryResult{}, err
	}
	end := req.End
	if end.IsZero() {
		end = s.now()
	}
	start := req.Start
	if start.IsZero() {
		start = end.Add(-time.Hour)
	}
	if !end.After(start) || end.Sub(start) > MaxRange {
		return contract.MetricQueryResult{}, fmt.Errorf("%w: invalid time range", domain.ErrInvalid)
	}
	step := autoStep(start, end)
	if req.Step != "" {
		if d, err := time.ParseDuration(req.Step); err == nil && d > 0 {
			step = d
		}
	}
	series, err := s.logs.QueryMetricRange(ctx, scope, q, start, end, step)
	if err != nil {
		return contract.MetricQueryResult{}, err
	}
	return contract.MetricQueryResult{Query: q, Series: series}, nil
}
