package apm

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// MaxTraceSpans bounds the spans returned for one trace.
const MaxTraceSpans = 50000

// DecodeTrace converts OTLP TracesData (Tempo's protobuf trace response)
// into the trace detail model.
func DecodeTrace(traceID string, body []byte) (contract.Trace, error) {
	var td tracepb.TracesData
	if err := proto.Unmarshal(body, &td); err != nil {
		return contract.Trace{}, fmt.Errorf("%w: invalid trace payload: %v", domain.ErrUnavailable, err)
	}
	type raw struct {
		span  *tracepb.Span
		svc   string
		res   map[string]any
		scope *commonpb.InstrumentationScope
	}
	var spans []raw
	total := 0
	for _, rs := range td.ResourceSpans {
		res := attrMap(rs.GetResource().GetAttributes())
		svc, _ := res["service.name"].(string)
		if svc == "" {
			svc = "unknown_service"
		}
		for _, ss := range rs.ScopeSpans {
			for _, sp := range ss.Spans {
				total++
				if len(spans) < MaxTraceSpans {
					spans = append(spans, raw{span: sp, svc: svc, res: res, scope: ss.Scope})
				}
			}
		}
	}
	if len(spans) == 0 {
		return contract.Trace{}, fmt.Errorf("%w: trace not found", domain.ErrNotFound)
	}
	var minStart, maxEnd uint64
	for i, r := range spans {
		if i == 0 || r.span.StartTimeUnixNano < minStart {
			minStart = r.span.StartTimeUnixNano
		}
		if r.span.EndTimeUnixNano > maxEnd {
			maxEnd = r.span.EndTimeUnixNano
		}
	}
	ids := make(map[string]bool, len(spans))
	for _, r := range spans {
		ids[hex.EncodeToString(r.span.SpanId)] = true
	}
	t := contract.Trace{TraceID: strings.ToLower(traceID), Start: time.Unix(0, int64(minStart)).UTC(), DurationNs: int64(maxEnd - minStart),
		SpanCount: total, Truncated: total > len(spans)}
	stats := map[string]*contract.TraceServiceStat{}
	var root *contract.Span
	t.Spans = make([]contract.Span, 0, len(spans))
	for _, r := range spans {
		sp := r.span
		end := sp.EndTimeUnixNano
		if end < sp.StartTimeUnixNano {
			end = sp.StartTimeUnixNano
		}
		parent := hex.EncodeToString(sp.ParentSpanId)
		if parent != "" && !ids[parent] {
			// Parent not in the trace (still arriving or dropped): keep the
			// reference but the UI renders the span as a root.
			parent = hex.EncodeToString(sp.ParentSpanId)
		}
		s := contract.Span{
			SpanID: hex.EncodeToString(sp.SpanId), ParentSpanID: parent, Name: sp.Name, Service: r.svc,
			Kind: kindName(sp.Kind), StatusCode: statusName(sp.GetStatus().GetCode()), StatusMessage: sp.GetStatus().GetMessage(),
			StartOffsetNs: int64(sp.StartTimeUnixNano - minStart), DurationNs: int64(end - sp.StartTimeUnixNano),
			StartTime: time.Unix(0, int64(sp.StartTimeUnixNano)).UTC(), Attributes: attrMap(sp.Attributes), Resource: r.res,
			ScopeName: r.scope.GetName(), ScopeVersion: r.scope.GetVersion(), TraceState: sp.TraceState,
		}
		for _, ev := range sp.Events {
			off := int64(0)
			if ev.TimeUnixNano >= minStart {
				off = int64(ev.TimeUnixNano - minStart)
			}
			s.Events = append(s.Events, contract.SpanEvent{Name: ev.Name, TimeOffsetNs: off, Attributes: attrMap(ev.Attributes), DroppedAttrsN: ev.DroppedAttributesCount})
			if ev.Name == "exception" && s.StatusCode != "error" && s.StatusCode != "ok" {
				// Exceptions recorded on unset-status spans are still errors for display.
				s.StatusCode = "error"
			}
		}
		for _, l := range sp.Links {
			s.Links = append(s.Links, contract.SpanLink{TraceID: hex.EncodeToString(l.TraceId), SpanID: hex.EncodeToString(l.SpanId), Attributes: attrMap(l.Attributes)})
		}
		st := stats[r.svc]
		if st == nil {
			st = &contract.TraceServiceStat{Name: r.svc}
			stats[r.svc] = st
		}
		st.SpanCount++
		if s.StatusCode == "error" {
			st.ErrorCount++
			t.ErrorCount++
		}
		t.Spans = append(t.Spans, s)
	}
	sort.SliceStable(t.Spans, func(i, j int) bool { return t.Spans[i].StartOffsetNs < t.Spans[j].StartOffsetNs })
	for i := range t.Spans {
		s := &t.Spans[i]
		if s.ParentSpanID == "" || !ids[s.ParentSpanID] {
			if root == nil || (root.ParentSpanID != "" && s.ParentSpanID == "") {
				root = s
			}
		}
	}
	if root != nil {
		t.RootService, t.RootName = root.Service, root.Name
	}
	for _, st := range stats {
		t.Services = append(t.Services, *st)
	}
	sort.Slice(t.Services, func(i, j int) bool { return t.Services[i].SpanCount > t.Services[j].SpanCount })
	return t, nil
}

func kindName(k tracepb.Span_SpanKind) string {
	switch k {
	case tracepb.Span_SPAN_KIND_SERVER:
		return "server"
	case tracepb.Span_SPAN_KIND_CLIENT:
		return "client"
	case tracepb.Span_SPAN_KIND_PRODUCER:
		return "producer"
	case tracepb.Span_SPAN_KIND_CONSUMER:
		return "consumer"
	case tracepb.Span_SPAN_KIND_INTERNAL:
		return "internal"
	}
	return "unspecified"
}

func statusName(c tracepb.Status_StatusCode) string {
	switch c {
	case tracepb.Status_STATUS_CODE_ERROR:
		return "error"
	case tracepb.Status_STATUS_CODE_OK:
		return "ok"
	}
	return "unset"
}

func attrMap(kvs []*commonpb.KeyValue) map[string]any {
	if len(kvs) == 0 {
		return nil
	}
	out := make(map[string]any, len(kvs))
	for _, kv := range kvs {
		out[kv.Key] = anyValue(kv.Value)
	}
	return out
}

func anyValue(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue
	case *commonpb.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(x.BytesValue)
	case *commonpb.AnyValue_ArrayValue:
		arr := make([]any, 0, len(x.ArrayValue.GetValues()))
		for _, e := range x.ArrayValue.GetValues() {
			arr = append(arr, anyValue(e))
		}
		return arr
	case *commonpb.AnyValue_KvlistValue:
		return attrMap(x.KvlistValue.GetValues())
	}
	return nil
}
