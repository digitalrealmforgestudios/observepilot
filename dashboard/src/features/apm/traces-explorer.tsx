"use client";

// Traces explorer: structured filters (or raw TraceQL), a duration scatter
// plot and span / trace list views.

import { useEffect, useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { Code2, Filter, Plus, Route, Search, SlidersHorizontal, Trash2, X } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel } from "@/components/panels/panel";
import { DataTable } from "@/components/tables/data-table";
import { baseTooltip, useEChart } from "@/components/charts/echarts";
import { Badge, Button, EmptyState, ErrorBox, Input, Segmented, Select, Skeleton, Textarea } from "@/components/ui";
import { useAPMServices, useAttributeValues, useTraceAttributes, useTraceSearch } from "@/lib/api/apm";
import type { SpanSummary, TraceFilter, TraceSearchRequest, TraceSummary } from "@/types/apm";
import { APMNav } from "./apm-nav";
import { formatNs, serviceColor, shortId } from "./utils";

type View = "traces" | "spans";
type Mode = "builder" | "traceql";

interface Filters {
  service: string;
  operation: string;
  status: string;
  kind: string;
  minDuration: string;
  maxDuration: string;
  httpMethod: string;
  httpStatus: string;
  httpRoute: string;
  environment: string;
  rootOnly: boolean;
  attrs: TraceFilter[];
}

const EMPTY: Filters = { service: "", operation: "", status: "", kind: "", minDuration: "", maxDuration: "", httpMethod: "", httpStatus: "", httpRoute: "", environment: "", rootOnly: false, attrs: [] };

function toRequest(f: Filters, limit: number): TraceSearchRequest {
  return {
    service: f.service || undefined,
    operation: f.operation || undefined,
    status: f.status || undefined,
    kind: f.kind || undefined,
    min_duration: f.minDuration || undefined,
    max_duration: f.maxDuration || undefined,
    http_method: f.httpMethod || undefined,
    http_status: f.httpStatus || undefined,
    http_route: f.httpRoute || undefined,
    environment: f.environment || undefined,
    root_only: f.rootOnly || undefined,
    filters: f.attrs.filter((a) => a.key && a.value !== ""),
    limit,
    spans_per_trace: 10,
  };
}

export function TracesExplorer({ embedded, fixedService, fixedOperation, compact }: { embedded?: boolean; fixedService?: string; fixedOperation?: string; compact?: boolean }) {
  const router = useRouter();
  const sp = useSearchParams();
  const initial = useMemo<Filters>(
    () => ({
      ...EMPTY,
      service: fixedService ?? sp.get("service") ?? "",
      operation: fixedOperation ?? sp.get("operation") ?? "",
      status: sp.get("status") ?? "",
      minDuration: sp.get("min_duration") ?? "",
      attrs: sp.get("exception") ? [{ key: "event.exception.type", op: "=", value: sp.get("exception")! }] : [],
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [fixedService, fixedOperation],
  );
  const [draft, setDraft] = useState<Filters>(initial);
  const [applied, setApplied] = useState<Filters>(initial);
  const [mode, setMode] = useState<Mode>(sp.get("query") ? "traceql" : "builder");
  const [traceql, setTraceql] = useState(sp.get("query") ?? "");
  const [appliedQL, setAppliedQL] = useState(sp.get("query") ?? "");
  const [view, setView] = useState<View>("traces");
  const [limit, setLimit] = useState(compact ? 20 : 100);
  const [showFilters, setShowFilters] = useState(!compact);

  useEffect(() => {
    setDraft(initial);
    setApplied(initial);
  }, [initial]);

  const req = useMemo<TraceSearchRequest>(
    () => (mode === "traceql" ? { query: appliedQL || "{ }", limit, spans_per_trace: 10 } : toRequest(applied, limit)),
    [mode, appliedQL, applied, limit],
  );
  const result = useTraceSearch(req);
  const traces = useMemo(() => result.data?.traces ?? [], [result.data]);
  const spans = useMemo(() => traces.flatMap((t) => (t.spans ?? []).map((s) => ({ ...s, service: s.service || t.root_service }))), [traces]);

  const apply = () => (mode === "traceql" ? setAppliedQL(traceql) : setApplied(draft));
  const openTrace = (id: string, span?: string) => router.push(`/apm/traces/${id}${span ? `?span=${span}` : ""}`);

  const body = (
    <div className={showFilters ? "grid gap-3 xl:grid-cols-[280px_minmax(0,1fr)]" : ""}>
      {showFilters && mode === "builder" && (
        <FilterPanel draft={draft} setDraft={setDraft} onApply={apply} onReset={() => setDraft({ ...EMPTY, service: fixedService ?? "", operation: fixedOperation ?? "" })} fixedService={!!fixedService} />
      )}
      {showFilters && mode === "traceql" && (
        <div className="panel space-y-2 p-3">
          <h3 className="text-[13px] font-medium">TraceQL</h3>
          <Textarea rows={8} value={traceql} onChange={(e) => setTraceql(e.target.value)} placeholder={'{ resource.service.name = "checkout" && status = error && duration > 500ms }'} />
          <p className="text-[11px] text-muted-foreground">
            The query runs in your organization&apos;s trace tenant; the selected project is added automatically. Examples:{" "}
            <button className="font-mono text-primary" onClick={() => setTraceql('{ span.http.response.status_code >= 500 }')}>
              5xx
            </button>
            ,{" "}
            <button className="font-mono text-primary" onClick={() => setTraceql('{ span.db.system = "postgresql" && duration > 100ms }')}>
              slow SQL
            </button>
            ,{" "}
            <button className="font-mono text-primary" onClick={() => setTraceql('{ kind = server } >> { status = error }')}>
              downstream errors
            </button>
          </p>
          <Button size="sm" className="w-full" onClick={apply}>
            <Search className="h-4 w-4" /> Run query
          </Button>
        </div>
      )}
      <div className="min-w-0 space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setShowFilters((s) => !s)}>
            <SlidersHorizontal className="h-4 w-4" /> {showFilters ? "Hide" : "Show"} filters
          </Button>
          <Segmented<Mode>
            value={mode}
            onChange={setMode}
            options={[
              { id: "builder", label: "Builder" },
              { id: "traceql", label: <span className="flex items-center gap-1"><Code2 className="h-3 w-3" /> TraceQL</span> },
            ]}
          />
          <Segmented<View>
            value={view}
            onChange={setView}
            options={[
              { id: "traces", label: "Traces" },
              { id: "spans", label: "Spans" },
            ]}
          />
          <Select value={String(limit)} onChange={(e) => setLimit(Number(e.target.value))} className="h-8 w-auto text-xs" aria-label="Limit">
            {[20, 50, 100, 250, 500].map((n) => (
              <option key={n} value={n}>
                {n} traces
              </option>
            ))}
          </Select>
          <ActiveFilters filters={applied} mode={mode} onClear={(k) => { const next = { ...applied, [k]: k === "attrs" ? [] : k === "rootOnly" ? false : "" }; setApplied(next); setDraft(next); }} />
          {result.data?.query && (
            <code className="ml-auto hidden max-w-[50%] truncate rounded bg-muted px-2 py-1 text-[11px] text-muted-foreground lg:block" title={result.data.query}>
              {result.data.query}
            </code>
          )}
        </div>
        {result.error && <ErrorBox error={result.error} />}
        {!compact && (
          <Panel title="Trace duration" description="Each dot is a trace; red dots contain errors. Click to open." loading={result.isFetching}>
            <DurationScatter traces={traces} onOpen={openTrace} />
          </Panel>
        )}
        {result.isLoading ? (
          <Skeleton className="h-64" />
        ) : traces.length === 0 ? (
          <EmptyState title="No traces match" icon={Route}>
            Widen the time range or remove filters. Traces become searchable a few seconds after they are received.
          </EmptyState>
        ) : view === "traces" ? (
          <div className="panel p-3">
            <TraceTable data={traces} onOpen={(t) => openTrace(t.trace_id)} compact={compact} />
          </div>
        ) : (
          <div className="panel p-3">
            <SpanTable data={spans} onOpen={(s) => openTrace(s.trace_id, s.span_id)} compact={compact} />
          </div>
        )}
      </div>
    </div>
  );

  if (embedded) return body;
  return (
    <>
      <PageHeader title="Traces" icon={Route} description="Search distributed traces by service, operation, status, duration and any span or resource attribute." />
      <APMNav />
      {body}
    </>
  );
}

function ActiveFilters({ filters, mode, onClear }: { filters: Filters; mode: Mode; onClear: (k: keyof Filters) => void }) {
  if (mode !== "builder") return null;
  const chips: [keyof Filters, string][] = [];
  const add = (k: keyof Filters, label: string) => chips.push([k, label]);
  if (filters.service) add("service", `service = ${filters.service}`);
  if (filters.operation) add("operation", `operation = ${filters.operation}`);
  if (filters.status) add("status", `status = ${filters.status}`);
  if (filters.kind) add("kind", `kind = ${filters.kind}`);
  if (filters.minDuration) add("minDuration", `duration ≥ ${filters.minDuration}`);
  if (filters.maxDuration) add("maxDuration", `duration ≤ ${filters.maxDuration}`);
  if (filters.httpMethod) add("httpMethod", filters.httpMethod);
  if (filters.httpStatus) add("httpStatus", `HTTP ${filters.httpStatus}`);
  if (filters.httpRoute) add("httpRoute", filters.httpRoute);
  if (filters.environment) add("environment", `env = ${filters.environment}`);
  if (filters.rootOnly) add("rootOnly", "root spans");
  if (filters.attrs.length) add("attrs", `${filters.attrs.length} attribute filter${filters.attrs.length > 1 ? "s" : ""}`);
  return (
    <>
      {chips.map(([k, label]) => (
        <Badge key={k} tone="info" className="gap-1">
          {label}
          <button onClick={() => onClear(k)} aria-label={`Remove ${label}`}>
            <X className="h-3 w-3" />
          </button>
        </Badge>
      ))}
    </>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 block text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

function FilterPanel({ draft, setDraft, onApply, onReset, fixedService }: { draft: Filters; setDraft: (f: Filters) => void; onApply: () => void; onReset: () => void; fixedService: boolean }) {
  const services = useAPMServices();
  const ops = useAttributeValues(draft.service ? "name" : "");
  const routes = useAttributeValues("span.http.route");
  const envs = useAttributeValues("resource.deployment.environment");
  const set = <K extends keyof Filters>(k: K, v: Filters[K]) => setDraft({ ...draft, [k]: v });
  return (
    <form
      className="panel h-fit space-y-3 p-3"
      onSubmit={(e) => {
        e.preventDefault();
        onApply();
      }}
    >
      <div className="flex items-center gap-2">
        <Filter className="h-3.5 w-3.5 text-muted-foreground" />
        <h3 className="text-[13px] font-medium">Filters</h3>
        <button type="button" onClick={onReset} className="ml-auto text-[11px] text-muted-foreground hover:text-foreground">
          Reset
        </button>
      </div>
      {!fixedService && (
        <Field label="Service">
          <Select value={draft.service} onChange={(e) => setDraft({ ...draft, service: e.target.value, operation: "" })} className="h-8 w-full text-xs">
            <option value="">All services</option>
            {(services.data ?? []).map((s) => (
              <option key={s.name} value={s.name}>
                {s.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <Field label="Operation">
        <Input list="apm-ops" value={draft.operation} onChange={(e) => set("operation", e.target.value)} placeholder="GET /api/orders" className="h-8 text-xs" />
        <datalist id="apm-ops">{(ops.data ?? []).slice(0, 500).map((o) => <option key={o} value={o} />)}</datalist>
      </Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Status">
          <Select value={draft.status} onChange={(e) => set("status", e.target.value)} className="h-8 w-full text-xs">
            <option value="">Any</option>
            <option value="error">Error</option>
            <option value="ok">Ok</option>
            <option value="unset">Unset</option>
          </Select>
        </Field>
        <Field label="Span kind">
          <Select value={draft.kind} onChange={(e) => set("kind", e.target.value)} className="h-8 w-full text-xs">
            <option value="">Any</option>
            {["server", "client", "producer", "consumer", "internal"].map((k) => (
              <option key={k} value={k}>
                {k}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Min duration">
          <Input value={draft.minDuration} onChange={(e) => set("minDuration", e.target.value)} placeholder="100ms" className="h-8 text-xs" />
        </Field>
        <Field label="Max duration">
          <Input value={draft.maxDuration} onChange={(e) => set("maxDuration", e.target.value)} placeholder="5s" className="h-8 text-xs" />
        </Field>
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Field label="HTTP method">
          <Select value={draft.httpMethod} onChange={(e) => set("httpMethod", e.target.value)} className="h-8 w-full text-xs">
            <option value="">Any</option>
            {["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"].map((m) => (
              <option key={m}>{m}</option>
            ))}
          </Select>
        </Field>
        <Field label="HTTP status">
          <Input value={draft.httpStatus} onChange={(e) => set("httpStatus", e.target.value)} placeholder="5xx or 404" className="h-8 text-xs" />
        </Field>
      </div>
      <Field label="HTTP route">
        <Input list="apm-routes" value={draft.httpRoute} onChange={(e) => set("httpRoute", e.target.value)} placeholder="/api/orders/{id}" className="h-8 text-xs" />
        <datalist id="apm-routes">{(routes.data ?? []).slice(0, 500).map((o) => <option key={o} value={o} />)}</datalist>
      </Field>
      <Field label="Environment">
        <Select value={draft.environment} onChange={(e) => set("environment", e.target.value)} className="h-8 w-full text-xs">
          <option value="">Any</option>
          {(envs.data ?? []).map((e) => (
            <option key={e}>{e}</option>
          ))}
        </Select>
      </Field>
      <label className="flex items-center gap-2 text-xs">
        <input type="checkbox" checked={draft.rootOnly} onChange={(e) => set("rootOnly", e.target.checked)} /> Root spans only (trace entry points)
      </label>
      <AttributeFilters attrs={draft.attrs} onChange={(a) => set("attrs", a)} />
      <Button type="submit" size="sm" className="w-full">
        <Search className="h-4 w-4" /> Search traces
      </Button>
    </form>
  );
}

function AttributeFilters({ attrs, onChange }: { attrs: TraceFilter[]; onChange: (a: TraceFilter[]) => void }) {
  const keys = useTraceAttributes();
  const update = (i: number, p: Partial<TraceFilter>) => onChange(attrs.map((a, j) => (j === i ? { ...a, ...p } : a)));
  return (
    <div className="space-y-2">
      <div className="flex items-center">
        <span className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Attributes</span>
        <button type="button" className="ml-auto flex items-center gap-1 text-[11px] text-primary" onClick={() => onChange([...attrs, { key: "", op: "=", value: "" }])}>
          <Plus className="h-3 w-3" /> Add
        </button>
      </div>
      <datalist id="apm-attr-keys">{(keys.data ?? []).map((k) => <option key={k} value={k} />)}</datalist>
      {attrs.map((a, i) => (
        <div key={i} className="space-y-1 rounded-md border border-border p-2">
          <div className="flex gap-1">
            <Input list="apm-attr-keys" value={a.key} onChange={(e) => update(i, { key: e.target.value })} placeholder="span.user.id" className="h-7 text-xs" />
            <button type="button" onClick={() => onChange(attrs.filter((_, j) => j !== i))} className="rounded p-1 text-muted-foreground hover:text-danger" aria-label="Remove filter">
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          </div>
          <div className="flex gap-1">
            <Select value={a.op} onChange={(e) => update(i, { op: e.target.value })} className="h-7 w-20 text-xs">
              {["=", "!=", "=~", "!~", ">", ">=", "<", "<="].map((o) => (
                <option key={o}>{o}</option>
              ))}
            </Select>
            <Input value={a.value} onChange={(e) => update(i, { value: e.target.value })} placeholder="value" className="h-7 text-xs" />
          </div>
        </div>
      ))}
    </div>
  );
}

function StatusBadge({ status, errors }: { status?: string; errors?: number }) {
  if (status === "error" || (errors ?? 0) > 0) return <Badge tone="danger">{errors ? `${errors} error${errors > 1 ? "s" : ""}` : "error"}</Badge>;
  return <Badge tone="success">ok</Badge>;
}

function TraceTable({ data, onOpen, compact }: { data: TraceSummary[]; onOpen: (t: TraceSummary) => void; compact?: boolean }) {
  const max = Math.max(1, ...data.map((t) => t.duration_ms));
  const columns = useMemo<ColumnDef<TraceSummary, unknown>[]>(
    () => [
      { accessorKey: "start", header: "Time", cell: ({ getValue }) => <span className="whitespace-nowrap text-xs tabular-nums text-muted-foreground">{new Date(getValue() as string).toLocaleString()}</span> },
      {
        accessorKey: "root_service",
        header: "Root service",
        cell: ({ row }) => (
          <span className="flex items-center gap-2">
            <span className="h-2.5 w-2.5 rounded-sm" style={{ background: serviceColor(row.original.root_service || "") }} />
            {row.original.root_service || <span className="text-muted-foreground">(missing root)</span>}
          </span>
        ),
      },
      { accessorKey: "root_name", header: "Root operation", cell: ({ getValue }) => <span className="font-mono text-xs">{(getValue() as string) || "—"}</span> },
      {
        accessorKey: "duration_ms",
        header: "Duration",
        cell: ({ row }) => (
          <div className="flex min-w-[140px] items-center gap-2">
            <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full bg-primary" style={{ width: `${Math.max(2, (row.original.duration_ms / max) * 100)}%` }} />
            </div>
            <span className="w-16 text-right text-xs tabular-nums">{formatNs(row.original.duration_ms * 1e6)}</span>
          </div>
        ),
      },
      { accessorKey: "span_count", header: "Spans", cell: ({ getValue }) => <span className="tabular-nums">{getValue() as number}</span> },
      {
        id: "services",
        header: "Services",
        cell: ({ row }) => (
          <div className="flex flex-wrap gap-1">
            {(row.original.services ?? []).slice(0, 4).map((s) => (
              <span key={s.name} className="rounded px-1.5 text-[10px]" style={{ background: `${serviceColor(s.name)}26`, color: serviceColor(s.name) }}>
                {s.name} {s.span_count}
              </span>
            ))}
          </div>
        ),
      },
      { accessorKey: "error_count", header: "Status", cell: ({ row }) => <StatusBadge errors={row.original.error_count} /> },
      { accessorKey: "trace_id", header: "Trace ID", cell: ({ getValue }) => <span className="font-mono text-[11px] text-muted-foreground">{shortId(getValue() as string, 12)}</span> },
    ],
    [max],
  );
  return <DataTable data={data} columns={columns} pageSize={compact ? 10 : 25} hideSearch={compact} searchPlaceholder="Filter results…" onRowClick={onOpen} />;
}

function SpanTable({ data, onOpen, compact }: { data: SpanSummary[]; onOpen: (s: SpanSummary) => void; compact?: boolean }) {
  const columns = useMemo<ColumnDef<SpanSummary, unknown>[]>(
    () => [
      { accessorKey: "start", header: "Time", cell: ({ getValue }) => <span className="whitespace-nowrap text-xs tabular-nums text-muted-foreground">{new Date(getValue() as string).toLocaleString()}</span> },
      {
        accessorKey: "service",
        header: "Service",
        cell: ({ getValue }) => (
          <span className="flex items-center gap-2">
            <span className="h-2.5 w-2.5 rounded-sm" style={{ background: serviceColor((getValue() as string) || "") }} />
            {getValue() as string}
          </span>
        ),
      },
      { accessorKey: "name", header: "Operation", cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "duration_ns", header: "Duration", cell: ({ getValue }) => <span className="tabular-nums">{formatNs(getValue() as number)}</span> },
      {
        id: "method",
        header: "Method",
        accessorFn: (s) => s.attributes?.["span.http.request.method"] ?? s.attributes?.["span.http.method"] ?? "",
        cell: ({ getValue }) => (getValue() ? <Badge>{getValue() as string}</Badge> : null),
      },
      {
        id: "code",
        header: "Status code",
        accessorFn: (s) => s.attributes?.["span.http.response.status_code"] ?? s.attributes?.["span.http.status_code"] ?? "",
        cell: ({ getValue }) => {
          const v = Number(getValue());
          return v ? <Badge tone={v >= 500 ? "danger" : v >= 400 ? "warning" : "success"}>{v}</Badge> : null;
        },
      },
      { accessorKey: "status", header: "Status", cell: ({ row }) => <StatusBadge status={row.original.status} /> },
      { accessorKey: "trace_id", header: "Trace ID", cell: ({ getValue }) => <span className="font-mono text-[11px] text-muted-foreground">{shortId(getValue() as string, 12)}</span> },
    ],
    [],
  );
  return <DataTable data={data} columns={columns} pageSize={compact ? 10 : 25} hideSearch={compact} searchPlaceholder="Filter spans…" onRowClick={onOpen} />;
}

function DurationScatter({ traces, onOpen }: { traces: TraceSummary[]; onOpen: (id: string) => void }) {
  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      animation: false,
      grid: { left: 60, right: 16, top: 12, bottom: 28 },
      tooltip: {
        ...baseTooltip(c),
        trigger: "item",
        formatter: (p: { data: [number, number, string, string, number] }) =>
          `<b>${p.data[3] || "trace"}</b><br/>${formatNs(p.data[1] * 1e6)} · ${new Date(p.data[0]).toLocaleTimeString()}<br/><span style="opacity:.6">${p.data[2].slice(0, 16)}</span>`,
      },
      xAxis: { type: "time", axisLabel: { color: c.muted, fontSize: 11 }, axisLine: { lineStyle: { color: c.border } }, splitLine: { show: false } },
      yAxis: {
        type: "value",
        axisLabel: { color: c.muted, fontSize: 11, formatter: (v: number) => formatNs(v * 1e6) },
        splitLine: { lineStyle: { color: c.grid } },
      },
      series: [
        {
          type: "scatter",
          symbolSize: (d: [number, number, string, string, number]) => Math.min(16, 5 + Math.sqrt(d[4] || 1)),
          data: traces.map((t) => ({
            value: [new Date(t.start).getTime(), t.duration_ms, t.trace_id, `${t.root_service} ${t.root_name}`, t.span_count],
            itemStyle: { color: t.error_count > 0 ? "#F2495C" : "#5794F2", opacity: 0.75 },
          })),
        },
      ],
    }),
    [traces],
    {
      height: 180,
      onReady: (chart) => chart.on("click", (p) => onOpen(((p.data as { value: unknown[] }).value[2] as string) ?? "")),
    },
  );
  if (traces.length === 0) return <div className="flex h-[180px] items-center justify-center text-xs text-muted-foreground">No traces</div>;
  return <div ref={ref} style={{ height: 180 }} />;
}
