"use client";

// APM setup: where to send telemetry, ingestion keys and copy-paste
// instrumentation snippets per language.

import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Check, Copy, KeyRound, Plus, Rocket, Server, Trash2 } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel } from "@/components/panels/panel";
import { Badge, Button, ErrorBox, Input, Modal, Segmented, Tabs } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useAPMEndpoints } from "@/lib/api/apm";
import { useScope } from "@/lib/api/scope";
import { timeAgo } from "@/lib/utils";
import type { IngestKey } from "@/types/apm";
import { APMNav } from "./apm-nav";

type Lang = "go" | "node" | "python" | "java" | "dotnet" | "php" | "ruby" | "k8s" | "collector";
type Target = "agent" | "direct";

export function SetupView() {
  const ep = useAPMEndpoints();
  const [target, setTarget] = useState<Target>("agent");
  const [lang, setLang] = useState<Lang>("node");
  const [service, setService] = useState("checkout");
  const httpEndpoint = target === "agent" ? "http://localhost:4318" : ep.data?.ingest_http ?? "https://ingest.example.com";
  const grpcEndpoint = target === "agent" ? "http://localhost:4317" : ep.data?.ingest_grpc ? `https://${ep.data.ingest_grpc.replace(/:443$/, "")}` : "https://otlp.example.com";
  const header = target === "direct" ? "Authorization=Bearer <INGESTION_KEY>" : "";
  const env = useMemo(() => envBlock(service, httpEndpoint, header), [service, httpEndpoint, header]);

  return (
    <>
      <PageHeader title="Instrument your applications" icon={Rocket} description="Send OpenTelemetry traces, metrics and logs from your code. Any OpenTelemetry SDK or auto-instrumentation works." />
      <APMNav />
      {ep.data && !ep.data.enabled && (
        <ErrorBox className="mb-3" error="Trace storage (Tempo) is not configured on the platform: set telemetry.tempo_url (OBSERVEPILOT_API_TELEMETRY_TEMPO_URL). RED metrics still work, trace search does not." />
      )}
      <div className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_420px]">
        <div className="space-y-3">
          <Panel title="1. Choose where applications send telemetry">
            <Segmented<Target>
              value={target}
              onChange={setTarget}
              options={[
                { id: "agent", label: "Through the ObservePilot agent (recommended)" },
                { id: "direct", label: "Directly with an ingestion key" },
              ]}
            />
            <div className="mt-3 grid gap-2 text-xs sm:grid-cols-2">
              {target === "agent" ? (
                <>
                  <Endpoint label="OTLP/HTTP" value="http://localhost:4318" />
                  <Endpoint label="OTLP/gRPC" value="localhost:4317" />
                  <p className="text-muted-foreground sm:col-span-2">
                    The agent on the same server receives OTLP, adds host metadata, buffers on disk during outages and forwards with its own identity — no key in your apps. In containers use the
                    host gateway (e.g. <span className="font-mono">http://172.17.0.1:4318</span>) and set <span className="font-mono">receivers.otlp.http_listen: 0.0.0.0:4318</span> in the agent
                    config; on Kubernetes use the node IP (see the Kubernetes tab).
                  </p>
                </>
              ) : (
                <>
                  <Endpoint label="OTLP/HTTP" value={ep.data?.ingest_http ?? "—"} />
                  <Endpoint label="OTLP/gRPC" value={ep.data?.ingest_grpc ?? "—"} />
                  <p className="text-muted-foreground sm:col-span-2">
                    For serverless, PaaS or servers without an agent. Authenticate with <span className="font-mono">Authorization: Bearer &lt;ingestion key&gt;</span> (create one on the right).
                    Keys are write-only and scoped to one project.
                  </p>
                </>
              )}
            </div>
          </Panel>
          <Panel title="2. Instrument the application">
            <div className="mb-3 flex items-center gap-2">
              <label className="text-xs text-muted-foreground" htmlFor="svc">
                service.name
              </label>
              <Input id="svc" value={service} onChange={(e) => setService(e.target.value.replace(/\s+/g, "-"))} className="h-8 w-56 text-xs" />
            </div>
            <Tabs<Lang>
              value={lang}
              onChange={setLang}
              tabs={[
                { id: "node", label: "Node.js" },
                { id: "python", label: "Python" },
                { id: "java", label: "Java" },
                { id: "go", label: "Go" },
                { id: "dotnet", label: ".NET" },
                { id: "php", label: "PHP" },
                { id: "ruby", label: "Ruby" },
                { id: "k8s", label: "Kubernetes" },
                { id: "collector", label: "OTel Collector" },
              ]}
            />
            <div className="mt-3 space-y-3">{snippet(lang, { env, service, httpEndpoint, grpcEndpoint, direct: target === "direct" })}</div>
          </Panel>
          <Panel title="3. Verify">
            <p className="text-sm text-muted-foreground">
              Generate some traffic, then open <a className="text-primary" href="/apm/services">Services</a>. Span metrics appear within ~30 seconds and traces are searchable a few seconds after
              they are received. Exceptions recorded on spans appear under Exceptions; logs sent through OpenTelemetry are linked to their traces automatically.
            </p>
          </Panel>
        </div>
        <IngestKeys />
      </div>
    </>
  );
}

function Endpoint({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md border bg-panel-2 px-3 py-2">
      <div className="text-[11px] uppercase tracking-wider text-muted-foreground">{label}</div>
      <div className="mt-0.5 flex items-center gap-2 font-mono text-[13px]">
        {value} <CopyButton text={value} />
      </div>
    </div>
  );
}

function CopyButton({ text }: { text: string }) {
  const [ok, setOk] = useState(false);
  return (
    <button
      onClick={() => {
        void navigator.clipboard?.writeText(text);
        setOk(true);
        setTimeout(() => setOk(false), 1200);
      }}
      className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
      aria-label="Copy"
    >
      {ok ? <Check className="h-3.5 w-3.5 text-success" /> : <Copy className="h-3.5 w-3.5" />}
    </button>
  );
}

function Code({ children, title }: { children: string; title?: string }) {
  return (
    <div className="overflow-hidden rounded-md border">
      <div className="flex items-center border-b bg-panel-2 px-3 py-1 text-[11px] text-muted-foreground">
        {title}
        <span className="ml-auto">
          <CopyButton text={children} />
        </span>
      </div>
      <pre className="overflow-x-auto bg-[#0b0e14] p-3 font-mono text-[12px] leading-relaxed text-[#d8dee9]">{children}</pre>
    </div>
  );
}

function envBlock(service: string, endpoint: string, header: string): string {
  return [
    `export OTEL_SERVICE_NAME=${service}`,
    `export OTEL_EXPORTER_OTLP_ENDPOINT=${endpoint}`,
    `export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
    header ? `export OTEL_EXPORTER_OTLP_HEADERS="${header}"` : "",
    `export OTEL_RESOURCE_ATTRIBUTES=deployment.environment=production,service.version=1.0.0`,
    `export OTEL_TRACES_EXPORTER=otlp OTEL_METRICS_EXPORTER=otlp OTEL_LOGS_EXPORTER=otlp`,
  ]
    .filter(Boolean)
    .join("\n");
}

function snippet(lang: Lang, o: { env: string; service: string; httpEndpoint: string; grpcEndpoint: string; direct: boolean }) {
  const env = <Code title="Environment">{o.env}</Code>;
  switch (lang) {
    case "node":
      return (
        <>
          <Code title="Install">{`npm install --save @opentelemetry/api @opentelemetry/auto-instrumentations-node`}</Code>
          {env}
          <Code title="Run (zero-code auto-instrumentation)">{`node --require @opentelemetry/auto-instrumentations-node/register app.js`}</Code>
        </>
      );
    case "python":
      return (
        <>
          <Code title="Install">{`pip install opentelemetry-distro opentelemetry-exporter-otlp\nopentelemetry-bootstrap -a install   # instrumentations for installed libraries`}</Code>
          {env}
          <Code title="Run">{`export OTEL_PYTHON_LOGGING_AUTO_INSTRUMENTATION_ENABLED=true\nopentelemetry-instrument python app.py      # or: opentelemetry-instrument gunicorn app:app`}</Code>
        </>
      );
    case "java":
      return (
        <>
          <Code title="Download the Java agent">{`curl -L -o opentelemetry-javaagent.jar https://github.com/open-telemetry/opentelemetry-java-instrumentation/releases/latest/download/opentelemetry-javaagent.jar`}</Code>
          {env}
          <Code title="Run">{`java -javaagent:./opentelemetry-javaagent.jar -jar app.jar`}</Code>
        </>
      );
    case "go":
      return (
        <>
          <Code title="Install">{`go get go.opentelemetry.io/otel go.opentelemetry.io/otel/sdk \\\n  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp \\\n  go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`}</Code>
          {env}
          <Code title="main.go">{`exp, err := otlptracehttp.New(ctx) // reads OTEL_EXPORTER_OTLP_* variables
if err != nil { log.Fatal(err) }
tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(resource.Default()))
defer tp.Shutdown(ctx)
otel.SetTracerProvider(tp)
otel.SetTextMapPropagator(propagation.TraceContext{})

http.Handle("/", otelhttp.NewHandler(mux, "server")) // HTTP server spans`}</Code>
        </>
      );
    case "dotnet":
      return (
        <>
          <Code title="Install">{`dotnet add package OpenTelemetry.Extensions.Hosting\ndotnet add package OpenTelemetry.Exporter.OpenTelemetryProtocol\ndotnet add package OpenTelemetry.Instrumentation.AspNetCore\ndotnet add package OpenTelemetry.Instrumentation.Http`}</Code>
          {env}
          <Code title="Program.cs">{`builder.Services.AddOpenTelemetry()
    .WithTracing(t => t.AddAspNetCoreInstrumentation().AddHttpClientInstrumentation().AddOtlpExporter())
    .WithMetrics(m => m.AddAspNetCoreInstrumentation().AddOtlpExporter());
builder.Logging.AddOpenTelemetry(l => l.AddOtlpExporter());`}</Code>
        </>
      );
    case "php":
      return (
        <>
          <Code title="Install (PHP 8+, ext-opentelemetry)">{`pecl install opentelemetry\ncomposer require open-telemetry/sdk open-telemetry/exporter-otlp open-telemetry/opentelemetry-auto-laravel  # or -slim, -symfony…`}</Code>
          {env}
          <Code title="php.ini / environment">{`export OTEL_PHP_AUTOLOAD_ENABLED=true`}</Code>
        </>
      );
    case "ruby":
      return (
        <>
          <Code title="Gemfile">{`gem "opentelemetry-sdk"\ngem "opentelemetry-exporter-otlp"\ngem "opentelemetry-instrumentation-all"`}</Code>
          {env}
          <Code title="config/initializers/opentelemetry.rb">{`require "opentelemetry/sdk"\nrequire "opentelemetry/exporter/otlp"\nrequire "opentelemetry/instrumentation/all"\nOpenTelemetry::SDK.configure { |c| c.use_all }`}</Code>
        </>
      );
    case "k8s":
      return (
        <>
          <p className="text-xs text-muted-foreground">The ObservePilot node agent (DaemonSet) listens on host ports 4317/4318. Point pods at the agent on their own node:</p>
          <Code title="Deployment env">{`env:
  - name: NODE_IP
    valueFrom: { fieldRef: { fieldPath: status.hostIP } }
  - name: OTEL_EXPORTER_OTLP_ENDPOINT
    value: http://$(NODE_IP):4318
  - name: OTEL_SERVICE_NAME
    value: ${o.service}
  - name: OTEL_RESOURCE_ATTRIBUTES
    value: deployment.environment=production,k8s.namespace.name=$(POD_NAMESPACE),k8s.pod.name=$(POD_NAME)`}</Code>
          <p className="text-xs text-muted-foreground">
            With the OpenTelemetry Operator you can inject auto-instrumentation with an <span className="font-mono">Instrumentation</span> resource whose exporter endpoint is{" "}
            <span className="font-mono">http://$(NODE_IP):4318</span>.
          </p>
        </>
      );
    case "collector":
      return (
        <>
          <p className="text-xs text-muted-foreground">Already running an OpenTelemetry Collector? Add ObservePilot as an exporter:</p>
          <Code title="otel-collector.yaml">{`exporters:
  otlphttp/observepilot:
    endpoint: ${o.direct ? o.httpEndpoint : "http://localhost:4318"}${o.direct ? "\n    headers:\n      Authorization: Bearer \${env:OBSERVEPILOT_INGEST_KEY}" : ""}
service:
  pipelines:
    traces:  { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }
    metrics: { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }
    logs:    { receivers: [otlp], processors: [batch], exporters: [otlphttp/observepilot] }`}</Code>
        </>
      );
  }
}

function IngestKeys() {
  const { params, project, projects } = useScope();
  const keys = useApi<IngestKey[]>("/ingest-keys");
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [proj, setProj] = useState<string>("");
  const [ttl, setTtl] = useState("");
  const [created, setCreated] = useState<IngestKey>();
  const [err, setErr] = useState<string>();

  const create = async () => {
    setErr(undefined);
    try {
      const k = await api<IngestKey>("/ingest-keys", { method: "POST", query: params, body: { name, project_id: proj || project || projects[0]?.id, ttl: ttl || undefined } });
      setCreated(k);
      setName("");
      qc.invalidateQueries({ queryKey: ["/ingest-keys"] });
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  const revoke = async (k: IngestKey) => {
    if (!window.confirm(`Revoke "${k.name}"? Applications using it stop sending telemetry within a minute.`)) return;
    try {
      await api(`/ingest-keys/${k.id}`, { method: "DELETE", query: params });
      qc.invalidateQueries({ queryKey: ["/ingest-keys"] });
    } catch (e) {
      window.alert((e as Error).message);
    }
  };

  return (
    <Panel
      title="Ingestion keys"
      icon={KeyRound}
      className="h-fit"
      actions={
        <Button size="xs" onClick={() => { setCreated(undefined); setOpen(true); }}>
          <Plus className="h-3.5 w-3.5" /> New key
        </Button>
      }
    >
      <p className="mb-3 text-xs text-muted-foreground">Write-only keys for applications that send OTLP directly to the platform. A key only grants ingestion into its project.</p>
      {keys.error && <ErrorBox error={keys.error} />}
      <div className="space-y-2">
        {(keys.data ?? []).map((k) => (
          <div key={k.id} className="rounded-md border p-2.5 text-xs">
            <div className="flex items-center gap-2">
              <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="font-medium">{k.name}</span>
              {k.revoked_at ? <Badge tone="danger">revoked</Badge> : k.expires_at && new Date(k.expires_at) < new Date() ? <Badge tone="warning">expired</Badge> : <Badge tone="success">active</Badge>}
              {!k.revoked_at && (
                <button onClick={() => revoke(k)} className="ml-auto rounded p-1 text-muted-foreground hover:text-danger" aria-label={`Revoke ${k.name}`}>
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
            <div className="mt-1 font-mono text-[11px] text-muted-foreground">{k.hint}…</div>
            <div className="mt-1 text-[11px] text-muted-foreground">
              {projects.find((p) => p.id === k.project_id)?.name ?? k.project_id} · created {timeAgo(k.created_at)}
              {k.created_by ? ` by ${k.created_by}` : ""} · last used {k.last_used_at ? timeAgo(k.last_used_at) : "never"}
            </div>
          </div>
        ))}
        {keys.data?.length === 0 && <p className="text-xs text-muted-foreground">No keys yet.</p>}
      </div>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        size="sm"
        icon={KeyRound}
        title={created ? "Copy your ingestion key" : "New ingestion key"}
        description={created ? "This is the only time the key is shown." : "Requires the admin role."}
        footer={
          created ? (
            <Button size="sm" onClick={() => setOpen(false)}>
              Done
            </Button>
          ) : (
            <>
              <Button variant="outline" size="sm" onClick={() => setOpen(false)}>
                Cancel
              </Button>
              <Button size="sm" onClick={create} disabled={!name.trim()}>
                Create
              </Button>
            </>
          )
        }
      >
        {created ? (
          <div className="flex items-center gap-2 rounded-md border bg-panel-2 p-2 font-mono text-xs break-all">
            {created.secret} <CopyButton text={created.secret ?? ""} />
          </div>
        ) : (
          <div className="space-y-3">
            <label className="block text-xs font-medium">
              Name
              <Input className="mt-1" value={name} onChange={(e) => setName(e.target.value)} placeholder="checkout-service (production)" autoFocus />
            </label>
            <label className="block text-xs font-medium">
              Project
              <select className="mt-1 h-9 w-full rounded-md border border-border bg-panel-2 px-2 text-sm" value={proj || project || ""} onChange={(e) => setProj(e.target.value)}>
                {projects.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="block text-xs font-medium">
              Expires after (optional)
              <Input className="mt-1" value={ttl} onChange={(e) => setTtl(e.target.value)} placeholder="90d" />
            </label>
            {err && <ErrorBox error={err} />}
          </div>
        )}
      </Modal>
      <div className="mt-3 flex items-center gap-1.5 text-[11px] text-muted-foreground">
        <Server className="h-3 w-3" /> Applications next to an agent do not need a key.
      </div>
    </Panel>
  );
}
