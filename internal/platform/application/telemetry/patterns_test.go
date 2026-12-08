package telemetry

import (
	"strings"
	"testing"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestPatternsClusterSimilarLines(t *testing.T) {
	now := time.Now()
	var entries []contract.LogEntry
	for i := 0; i < 50; i++ {
		entries = append(entries,
			contract.LogEntry{Timestamp: now, Line: "ERROR connection to 10.0.0." + itoa(i) + ":5432 refused after " + itoa(i*10) + "ms"},
			contract.LogEntry{Timestamp: now, Line: "INFO GET /api/orders/" + itoa(1000+i) + " 200 " + itoa(i) + "ms"},
		)
	}
	entries = append(entries, contract.LogEntry{Timestamp: now, Line: "WARN cache miss for user 0f8fad5b-d9cb-469f-a165-70867728950e"})
	ps := Patterns(entries, now.Add(-time.Hour), now.Add(time.Minute))
	if len(ps) != 3 {
		for _, p := range ps {
			t.Log(p.Count, p.Pattern)
		}
		t.Fatalf("expected 3 patterns, got %d", len(ps))
	}
	if ps[0].Count != 50 || ps[1].Count != 50 {
		t.Fatalf("unexpected counts: %d %d", ps[0].Count, ps[1].Count)
	}
	if !strings.Contains(ps[0].Pattern+ps[1].Pattern, "<IP>") {
		t.Errorf("IP not masked: %q / %q", ps[0].Pattern, ps[1].Pattern)
	}
	if ps[0].Levels["error"]+ps[1].Levels["error"] != 50 {
		t.Errorf("levels not detected: %v %v", ps[0].Levels, ps[1].Levels)
	}
}

func TestScopeLogQL(t *testing.T) {
	got, err := ScopeLogQL("sum by (service_name) (count_over_time({log_source=\"docker\"} |= `{json}` [5m])) / sum(count_over_time({ } [5m]))", port.Scope{OrganizationID: "o", ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	want := "sum by (service_name) (count_over_time({observepilot_project_id=\"p1\", log_source=\"docker\"} |= `{json}` [5m])) / sum(count_over_time({observepilot_project_id=\"p1\" } [5m]))"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if _, err := ScopeLogQL("sum(rate(x[5m]))", port.Scope{}); err == nil {
		t.Fatal("query without stream selector must be rejected")
	}
}
