package otlp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/pipeline"
)

type memSink struct {
	mu    sync.Mutex
	items []struct {
		sig  pipeline.Signal
		body []byte
	}
}

func (m *memSink) EnqueueOTLP(_ context.Context, sig pipeline.Signal, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = append(m.items, struct {
		sig  pipeline.Signal
		body []byte
	}{sig, body})
	return nil
}

const traceJSON = `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},{"key":"host.name","value":{"stringValue":"app-host"}}]},
"scopeSpans":[{"spans":[{"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","name":"GET /cart","kind":2,
"startTimeUnixNano":"1544712660000000000","endTimeUnixNano":"1544712661000000000","attributes":[{"key":"db.statement","value":{"stringValue":"password=hunter2"}}]}]}]}]}`

func newTestReceiver(token string) (*Receiver, *memSink) {
	sink := &memSink{}
	r := New(zap.NewNop(), Options{AuthToken: token, Resource: func() map[string]string {
		return map[string]string{"host.id": "h-1", "host.name": "agent-host"}
	}, Redact: func(s string) string { return s }}, sink)
	return r, sink
}

func TestHTTPJSONTracesAreEnrichedAndQueued(t *testing.T) {
	r, sink := newTestReceiver("")
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewBufferString(traceJSON))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.handleHTTP(pipeline.SignalTraces)(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if len(sink.items) != 1 || sink.items[0].sig != pipeline.SignalTraces {
		t.Fatalf("expected one queued trace request, got %d", len(sink.items))
	}
	var got coltrace.ExportTraceServiceRequest
	if err := proto.Unmarshal(sink.items[0].body, &got); err != nil {
		t.Fatal(err)
	}
	attrs := map[string]string{}
	for _, kv := range got.ResourceSpans[0].Resource.Attributes {
		attrs[kv.Key] = kv.Value.GetStringValue()
	}
	if attrs["host.id"] != "h-1" {
		t.Errorf("host.id not added: %v", attrs)
	}
	if attrs["host.name"] != "app-host" {
		t.Errorf("application host.name must win, got %q", attrs["host.name"])
	}
	if r.Stats().Spans != 1 {
		t.Errorf("spans counter = %d", r.Stats().Spans)
	}
}

func TestHTTPProtobufAndAuth(t *testing.T) {
	r, sink := newTestReceiver("s3cret")
	body, _ := proto.Marshal(&coltrace.ExportTraceServiceRequest{})
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/x-protobuf")
	w := httptest.NewRecorder()
	r.handleHTTP(pipeline.SignalTraces)(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", w.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer s3cret")
	w = httptest.NewRecorder()
	r.handleHTTP(pipeline.SignalTraces)(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", w.Code)
	}
	if len(sink.items) != 0 {
		t.Fatalf("empty request must not be queued")
	}
}
