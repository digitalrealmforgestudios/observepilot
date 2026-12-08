# AI assistant (root-cause analysis)

The **Ask AI** button (top bar) opens an assistant panel on every page.
**Analyze with AI** buttons start a root-cause analysis of an alert, a
trace, a service or an exception.

- **Questions in natural language**: "which services have the highest error
  rate?", "why is checkout slow since 10:00?", "which servers will run out of
  disk?", "what should I fix first for security?".
- **Root-cause analysis**: the assistant starts from the target's own data
  (alert labels and value, trace digest, …), investigates metrics, error logs
  and log patterns, traces, inventory and alerts around the incident, then
  answers with *Summary, Evidence, Likely cause (with confidence), Next steps,
  Unverified*.
- **Transparent**: every query it runs is shown (expand *Investigated · N
  queries*). It is **read-only** — no tool can change anything.

## How it works

```
Dashboard ──POST /api/v1/assistant/chat (SSE)──▶ Platform API ──▶ OpenAI-compatible API (/v1/chat/completions)
                                                    │  tool calls (read-only, caller's scope)
                                                    ├─ metrics (VictoriaMetrics)   ├─ logs / patterns (Loki)
                                                    ├─ APM services / traces (Tempo) ├─ alerts, inventory
                                                    └─ security posture             └─ Kubernetes rightsizing
```

The tool-use loop (function calling) runs **inside the Platform API** against
any **OpenAI-compatible** Chat Completions endpoint — OpenAI, Azure OpenAI,
OpenRouter, LiteLLM or another AI router / gateway, vLLM, Ollama, LM Studio —
so the model and provider are a configuration choice, not a code dependency. Every tool executes with the requesting user's identity, organization
and project through the same use cases as the dashboard, so the assistant can
never read more than the user. The browser never talks to the model, to
VictoriaMetrics, Loki or Tempo. Each question is recorded in the audit log
(`assistant.ask`). Tool results are summarized and capped (24 KiB each) before
they are sent to the model; a question uses at most 12 tool round trips.

| Tool | Data |
|---|---|
| `query_metrics` | MetricsQL range query, per-series last/min/max/avg + samples |
| `search_logs` | log lines by host, service, container, namespace, pod, severity, text |
| `log_patterns` | clustered log patterns with counts |
| `apm_services`, `apm_service_details` | RED metrics, operations, dependencies, exceptions |
| `search_traces`, `get_trace` | TraceQL search, trace digest (slowest spans by self time, error spans, exceptions) |
| `list_alerts` | alerts and incident history |
| `inventory` | servers and discovered resources |
| `security_posture` | posture summary and failed checks |
| `kubernetes_rightsizing` | FinOps recommendations |

## Enable

Set three variables on the Platform API (Docker Compose: in `.env`, then
`docker compose up -d api`):

| Variable | Config key | Example |
|---|---|---|
| `OPENAPI_HOST` | `assistant.host` | `https://api.openai.com/v1`, `https://openrouter.ai/api/v1`, `http://litellm:4000/v1`, `http://ollama:11434/v1` |
| `OPENAPI_MODEL` | `assistant.model` | any model name the provider or router accepts |
| `OPENAPI_APIKEY` | `assistant.api_key` | sent as `Authorization: Bearer …`; optional for local servers |

The assistant is enabled when host and model are set; `/v1` is appended to the
host when missing. Other settings: `assistant.max_iterations` (tool round
trips per question, default 12), `assistant.timeout` (per model call, default
5m), `assistant.headers` (extra headers, e.g. OpenRouter's `HTTP-Referer` /
`X-Title`). The equivalent `OBSERVEPILOT_API_ASSISTANT_*` variables work too.

The model must support **tool / function calling** (`tools`,
`tool_choice`). Larger models investigate better; small local models may call
tools poorly.

## Privacy

When enabled, the question and the data the assistant reads to answer it —
metric values, log lines, trace spans, inventory names and alert labels of the
user's scope — are sent to the configured provider and are subject to your
agreement with it. To keep everything inside your network, point
`OPENAPI_HOST` at a self-hosted model (vLLM, Ollama, LM Studio) or an internal
AI router. Secrets in logs are masked by the agent before they are stored (and
PII if `pipeline.redact_pii` is set — see
[log intelligence](../logs/log-intelligence.md)).

Token costs are billed by the provider; an investigation typically uses a few
model calls. Lower `assistant.max_iterations` for cheaper, shorter
investigations.

