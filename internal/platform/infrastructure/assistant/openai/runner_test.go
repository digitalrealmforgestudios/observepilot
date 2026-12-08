package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
)

func TestEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.openai.com/v1":               "https://api.openai.com/v1/chat/completions",
		"https://api.openai.com":                  "https://api.openai.com/v1/chat/completions",
		"https://openrouter.ai/api/v1/":           "https://openrouter.ai/api/v1/chat/completions",
		"http://litellm:4000":                     "http://litellm:4000/v1/chat/completions",
		"http://ollama:11434/v1/chat/completions": "http://ollama:11434/v1/chat/completions",
	} {
		if got := Endpoint(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}

func TestRunToolLoop(t *testing.T) {
	var bodies []map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/json")
		if len(bodies) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"Checking servers.",
"tool_calls":[{"id":"call_1","type":"function","function":{"name":"inventory","arguments":"{\"type\":\"servers\"}"}}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"You have 1 server: web-1."}}]}`)
	}))
	defer srv.Close()

	r := New(Options{Host: srv.URL, APIKey: "k", Model: "router/model-x"})
	called := ""
	var kinds []string
	tools := []port.AssistantTool{{Name: "inventory", Description: "list", Properties: map[string]any{"type": map[string]any{"type": "string"}},
		Run: func(_ context.Context, in []byte) (string, error) {
			called = string(in)
			return `{"servers":["web-1"]}`, nil
		}}}
	out, err := r.Run(context.Background(), "sys", []port.AssistantTurn{{Role: "user", Text: "servers?"}}, tools, func(e port.AssistantEvent) { kinds = append(kinds, e.Type) })
	if err != nil {
		t.Fatal(err)
	}
	if out != "You have 1 server: web-1." || !strings.Contains(called, "servers") || auth != "Bearer k" {
		t.Fatalf("out=%q called=%q auth=%q", out, called, auth)
	}
	if bodies[0]["model"] != "router/model-x" || bodies[0]["tool_choice"] != "auto" {
		t.Fatalf("request: %v", bodies[0])
	}
	msgs := bodies[1]["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	prev := msgs[len(msgs)-2].(map[string]any)
	if last["role"] != "tool" || last["tool_call_id"] != "call_1" || prev["role"] != "assistant" || prev["tool_calls"] == nil {
		t.Fatalf("tool turn: %v / %v", prev, last)
	}
	if strings.Join(kinds, ",") != "progress,tool_call,tool_result,text" {
		t.Fatalf("events: %v", kinds)
	}
}

func TestProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key"}}`)
	}))
	defer srv.Close()
	_, err := New(Options{Host: srv.URL, Model: "m"}).Run(context.Background(), "s", []port.AssistantTurn{{Role: "user", Text: "q"}}, nil, func(port.AssistantEvent) {})
	if err == nil || !strings.Contains(err.Error(), "OPENAPI_APIKEY") {
		t.Fatalf("err = %v", err)
	}
}
