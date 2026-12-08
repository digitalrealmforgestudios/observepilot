// Package openai implements the AI assistant's tool-use loop on any
// OpenAI-compatible Chat Completions API (`POST {host}/v1/chat/completions`
// with function calling): OpenAI, Azure OpenAI, OpenRouter, LiteLLM and
// other AI routers / gateways, vLLM, Ollama, LM Studio, … The provider is
// chosen by configuration only (host, model, API key). The loop runs inside
// the Platform API so every tool call goes through the caller's tenant
// scope and RBAC; the browser never talks to the model or to storage.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
)

// Options configure the runner.
type Options struct {
	Host          string // base URL, with or without /v1 (e.g. https://api.openai.com/v1, https://openrouter.ai/api/v1)
	APIKey        string // sent as "Authorization: Bearer"; optional for local servers
	Model         string // model name as the provider / router expects it
	MaxIterations int    // tool-use round trips per question (default 12)
	Timeout       time.Duration
	ToolTimeout   time.Duration
	MaxToolOutput int // bytes of one tool result sent to the model
	// Headers are extra request headers (e.g. OpenRouter's HTTP-Referer, X-Title).
	Headers map[string]string
}

// Runner implements port.AssistantModel.
type Runner struct {
	opts     Options
	endpoint string
	client   *http.Client
}

var _ port.AssistantModel = (*Runner)(nil)

// Endpoint returns the chat completions URL of a host.
func Endpoint(host string) string {
	h := strings.TrimRight(strings.TrimSpace(host), "/")
	h = strings.TrimSuffix(h, "/chat/completions")
	if !strings.HasSuffix(h, "/v1") && !strings.Contains(h, "/v1/") && !strings.HasSuffix(h, "/openai") {
		h += "/v1"
	}
	return h + "/chat/completions"
}

// New creates the runner.
func New(o Options) *Runner {
	if o.MaxIterations <= 0 {
		o.MaxIterations = 12
	}
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Minute
	}
	if o.ToolTimeout <= 0 {
		o.ToolTimeout = 45 * time.Second
	}
	if o.MaxToolOutput <= 0 {
		o.MaxToolOutput = 24 << 10
	}
	return &Runner{opts: o, endpoint: Endpoint(o.Host), client: &http.Client{Timeout: o.Timeout}}
}

// Model implements port.AssistantModel.
func (r *Runner) Model() string { return r.opts.Model }

// --- wire types (OpenAI Chat Completions) -----------------------------------------

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type message struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type toolDef struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type request struct {
	Model      string    `json:"model"`
	Messages   []message `json:"messages"`
	Tools      []toolDef `json:"tools,omitempty"`
	ToolChoice string    `json:"tool_choice,omitempty"`
}

type response struct {
	Choices []struct {
		Message      message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func text(s string) *string { return &s }

func (r *Runner) tools(tools []port.AssistantTool) []toolDef {
	out := make([]toolDef, 0, len(tools))
	for _, t := range tools {
		var d toolDef
		d.Type = "function"
		d.Function.Name = t.Name
		d.Function.Description = t.Description
		props := t.Properties
		if props == nil {
			props = map[string]any{}
		}
		params := map[string]any{"type": "object", "properties": props}
		if len(t.Required) > 0 {
			params["required"] = t.Required
		}
		d.Function.Parameters = params
		out = append(out, d)
	}
	return out
}

func (r *Runner) complete(ctx context.Context, req request) (message, string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return message{}, "", err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return message{}, "", err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if r.opts.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+r.opts.APIKey)
	}
	for k, v := range r.opts.Headers {
		hreq.Header.Set(k, v)
	}
	resp, err := r.client.Do(hreq)
	if err != nil {
		return message{}, "", fmt.Errorf("%w: AI provider unreachable: %v", domain.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	var out response
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return message{}, "", fmt.Errorf("%w: the AI provider rejected the credentials (check OPENAPI_APIKEY): %s", domain.ErrUnavailable, msg)
		case http.StatusTooManyRequests:
			return message{}, "", fmt.Errorf("%w: the AI provider is rate limiting requests, retry shortly", domain.ErrUnavailable)
		}
		return message{}, "", fmt.Errorf("%w: AI provider returned %d: %s", domain.ErrUnavailable, resp.StatusCode, msg)
	}
	if len(out.Choices) == 0 {
		return message{}, "", fmt.Errorf("%w: AI provider returned no choices", domain.ErrUnavailable)
	}
	return out.Choices[0].Message, out.Choices[0].FinishReason, nil
}

// Run implements port.AssistantModel: it calls the model, executes the tool
// calls it asks for, and stops when the model answers without tools or the
// iteration budget is used.
func (r *Runner) Run(ctx context.Context, system string, turns []port.AssistantTurn, tools []port.AssistantTool, emit func(port.AssistantEvent)) (string, error) {
	byName := make(map[string]port.AssistantTool, len(tools))
	for _, t := range tools {
		byName[t.Name] = t
	}
	msgs := []message{{Role: "system", Content: text(system)}}
	for _, t := range turns {
		s := strings.TrimSpace(t.Text)
		if s == "" {
			continue
		}
		role := "user"
		if t.Role == "assistant" {
			role = "assistant"
		}
		msgs = append(msgs, message{Role: role, Content: text(s)})
	}
	if len(msgs) == 1 {
		return "", fmt.Errorf("%w: empty question", domain.ErrInvalid)
	}
	defs := r.tools(tools)
	for i := 0; ; i++ {
		final := i >= r.opts.MaxIterations
		req := request{Model: r.opts.Model, Messages: msgs, Tools: defs, ToolChoice: "auto"}
		if final {
			msgs = append(msgs, message{Role: "user", Content: text("The tool budget for this question is used up. Answer now with what you found; say what remains unverified.")})
			req.Messages, req.ToolChoice = msgs, "none"
		}
		if len(defs) == 0 {
			req.Tools, req.ToolChoice = nil, ""
		}
		msg, finish, err := r.complete(ctx, req)
		if err != nil {
			return "", err
		}
		content := ""
		if msg.Content != nil {
			content = strings.TrimSpace(*msg.Content)
		}
		if finish == "content_filter" {
			out := "The model declined to answer this request (content filter)."
			emit(port.AssistantEvent{Type: "error", Text: out})
			return out, nil
		}
		if len(msg.ToolCalls) == 0 || final {
			if finish == "length" {
				content += "\n\n_(answer truncated)_"
			}
			emit(port.AssistantEvent{Type: "text", Text: content})
			return content, nil
		}
		if content != "" {
			emit(port.AssistantEvent{Type: "progress", Text: content})
		}
		// Echo the assistant turn with its tool calls, then one tool message per call.
		msgs = append(msgs, message{Role: "assistant", Content: msg.Content, ToolCalls: msg.ToolCalls})
		for _, tc := range msg.ToolCalls {
			emit(port.AssistantEvent{Type: "tool_call", Tool: tc.Function.Name, Input: tc.Function.Arguments})
			out, isErr := r.call(ctx, byName, tc.Function.Name, tc.Function.Arguments)
			emit(port.AssistantEvent{Type: "tool_result", Tool: tc.Function.Name, Text: preview(out), IsError: isErr})
			msgs = append(msgs, message{Role: "tool", ToolCallID: tc.ID, Content: text(out)})
		}
	}
}

func (r *Runner) call(ctx context.Context, tools map[string]port.AssistantTool, name, input string) (string, bool) {
	t, ok := tools[name]
	if !ok {
		return "unknown tool " + name, true
	}
	if strings.TrimSpace(input) == "" {
		input = "{}"
	}
	if !json.Valid([]byte(input)) {
		return "invalid JSON arguments; call the tool again with a valid JSON object", true
	}
	cctx, cancel := context.WithTimeout(ctx, r.opts.ToolTimeout)
	defer cancel()
	out, err := t.Run(cctx, []byte(input))
	if err != nil {
		return "error: " + err.Error(), true
	}
	if len(out) > r.opts.MaxToolOutput {
		out = out[:r.opts.MaxToolOutput] + "\n…(truncated: narrow the query for more detail)"
	}
	if strings.TrimSpace(out) == "" {
		out = "(no data)"
	}
	return out, false
}

func preview(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		return s[:400] + "…"
	}
	return s
}
