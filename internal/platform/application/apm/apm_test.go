package apm

import (
	"errors"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func TestBuildTraceQLStructured(t *testing.T) {
	q, err := BuildTraceQL(contract.TraceSearchRequest{
		Service: `check"out`, Operation: "GET /cart", Status: "error", MinDuration: "250ms", HTTPStatus: "5xx",
		Filters: []contract.TraceFilter{{Key: "span.user.id", Op: "=", Value: "42"}, {Key: "resource.k8s.namespace.name", Op: "=~", Value: "prod-.*"}},
	}, port.Scope{OrganizationID: "org", ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`resource.observepilot.project.id = "prj_1"`,
		`resource.service.name = "check\"out"`,
		`name = "GET /cart"`,
		`status = error`,
		`duration >= 250000000ns`,
		`span.http.response.status_code >= 500`,
		`span.user.id = "42"`,
		`resource.k8s.namespace.name =~ "prod-.*"`,
	} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q missing %q", q, want)
		}
	}
}

func TestBuildTraceQLRejectsInjection(t *testing.T) {
	cases := []contract.TraceFilter{
		{Key: `span.a } || { true`, Op: "=", Value: "x"},
		{Key: "span.a", Op: "&&", Value: "x"},
		{Key: "status", Op: "=", Value: "error || true"},
		{Key: "duration", Op: ">", Value: "fast"},
	}
	for _, f := range cases {
		if _, err := BuildTraceQL(contract.TraceSearchRequest{Filters: []contract.TraceFilter{f}}, port.Scope{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("filter %+v: expected ErrInvalid, got %v", f, err)
		}
	}
}

func TestScopeTraceQL(t *testing.T) {
	got, err := ScopeTraceQL(`{ span.http.route = "/a{b}" } | count() > 2`, port.Scope{OrganizationID: "o", ProjectID: "p"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{ resource.observepilot.project.id = "p" && (span.http.route = "/a{b}") } | count() > 2`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	got, _ = ScopeTraceQL(`{}`, port.Scope{OrganizationID: "o", ProjectID: "p"})
	if got != `{ resource.observepilot.project.id = "p" }` {
		t.Fatalf("empty spanset: %s", got)
	}
	if _, err := ScopeTraceQL(`rate()`, port.Scope{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("query without spanset must be rejected")
	}
}

func str(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func TestDecodeTrace(t *testing.T) {
	tid := []byte{0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	td := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{
		{Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{str("service.name", "frontend")}},
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{
				{TraceId: tid, SpanId: []byte{1, 1, 1, 1, 1, 1, 1, 1}, Name: "GET /", Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: 1000, EndTimeUnixNano: 9000},
			}}}},
		{Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{str("service.name", "api")}},
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{
				{TraceId: tid, SpanId: []byte{2, 2, 2, 2, 2, 2, 2, 2}, ParentSpanId: []byte{1, 1, 1, 1, 1, 1, 1, 1}, Name: "SELECT",
					Kind: tracepb.Span_SPAN_KIND_CLIENT, StartTimeUnixNano: 2000, EndTimeUnixNano: 5000,
					Events: []*tracepb.Span_Event{{Name: "exception", TimeUnixNano: 4000, Attributes: []*commonpb.KeyValue{str("exception.type", "SQLError")}}}},
			}}}},
	}}
	body, _ := proto.Marshal(td)
	tr, err := DecodeTrace("0000000000000000102030405060708", body)
	if err != nil {
		t.Fatal(err)
	}
	if tr.SpanCount != 2 || tr.RootService != "frontend" || tr.RootName != "GET /" || tr.DurationNs != 8000 {
		t.Fatalf("unexpected trace header: %+v", tr)
	}
	if tr.ErrorCount != 1 || tr.Spans[1].StatusCode != "error" || tr.Spans[1].Events[0].TimeOffsetNs != 3000 {
		t.Fatalf("exception span not decoded: %+v", tr.Spans[1])
	}
	if tr.Spans[1].ParentSpanID != "0101010101010101" || tr.Spans[1].StartOffsetNs != 1000 {
		t.Fatalf("parent/offset wrong: %+v", tr.Spans[1])
	}
}

func TestApdexQuery(t *testing.T) {
	q := apdexQuery(0.5, func(extra ...string) string {
		return "{" + matchers(append([]string{`service_name="a"`}, extra...)...) + "}"
	}, "3600s", "service_name")
	if !strings.Contains(q, "histogram_share(0.5,") || !strings.Contains(q, "histogram_share(2,") {
		t.Fatalf("apdex query must use T and 4T: %s", q)
	}
}
