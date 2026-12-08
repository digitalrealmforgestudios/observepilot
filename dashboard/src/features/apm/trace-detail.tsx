"use client";

// Trace detail: header, service breakdown, flamegraph, waterfall, span
// details, trace statistics and correlated logs.

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { ArrowLeft, Check, Copy, Download, Flame, GanttChart, Route, ScrollText, Search, Sigma, Waypoints } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel } from "@/components/panels/panel";
import { Badge, Button, EmptyState, ErrorBox, Input, Segmented, Skeleton } from "@/components/ui";
import { useTrace, useTraceLogs } from "@/lib/api/apm";
import { AnalyzeButton } from "@/features/assistant/assistant-panel";
import { APMNav } from "./apm-nav";
import { Flamegraph } from "./flamegraph";
import { LogList, SpanDetails } from "./span-details";
import { buildModel, criticalPath, operationStats, searchSpans, serviceSelfTime } from "./trace-model";
import { formatNs, serviceColor } from "./utils";
import { Waterfall } from "./waterfall";

type Layout = "both" | "flame" | "waterfall";

export function TraceDetail({ id }: { id: string }) {
  const router = useRouter();
  const sp = useSearchParams();
  const trace = useTrace(id);
  const logs = useTraceLogs(trace.data);
  const model = useMemo(() => (trace.data ? buildModel(trace.data) : undefined), [trace.data]);
  const [selected, setSelected] = useState<string | undefined>(sp.get("span") ?? undefined);
  const [layout, setLayout] = useState<Layout>("both");
  const [query, setQuery] = useState("");
  const [showCritical, setShowCritical] = useState(false);
  const [copied, setCopied] = useState(false);

  const highlight = useMemo(() => (model ? searchSpans(model, query) : new Set<string>()), [model, query]);
  const critical = useMemo(() => (model && showCritical ? criticalPath(model) : undefined), [model, showCritical]);
  const stats = useMemo(() => (model ? operationStats(model) : []), [model]);
  const bySvc = useMemo(() => (model ? serviceSelfTime(model) : []), [model]);
  const selectedNode = selected && model ? model.byId.get(selected) : undefined;

  useEffect(() => {
    if (!selected && model?.roots[0]) setSelected(model.roots[0].span_id);
  }, [model, selected]);

  if (trace.isLoading) {
    return (
      <>
        <APMNav />
        <Skeleton className="h-96" />
      </>
    );
  }
  if (trace.error || !trace.data || !model) {
    return (
      <>
        <PageHeader title="Trace" icon={Route} />
        <APMNav />
        {trace.error ? (
          <ErrorBox error={trace.error} />
        ) : (
          <EmptyState title="Trace not found" icon={Route}>
            It may not be searchable yet (a few seconds after ingestion) or is older than the trace retention.
          </EmptyState>
        )}
      </>
    );
  }
  const t = trace.data;
  const totalSelf = bySvc.reduce((a, s) => a + s.selfNs, 0) || 1;

  const download = () => {
    const blob = new Blob([JSON.stringify(t, null, 2)], { type: "application/json" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `trace-${t.trace_id}.json`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  return (
    <>
      <PageHeader
        title={
          <span className="flex min-w-0 items-center gap-2">
            <span className="h-3 w-3 shrink-0 rounded-sm" style={{ background: serviceColor(t.root_service) }} />
            <span className="truncate">{t.root_service}</span>
            <span className="truncate font-mono text-base font-normal text-muted-foreground">{t.root_name}</span>
          </span>
        }
        meta={
          <>
            <button
              className="flex items-center gap-1 rounded bg-muted px-2 py-0.5 font-mono text-[11px] hover:text-primary"
              onClick={() => {
                void navigator.clipboard?.writeText(t.trace_id);
                setCopied(true);
                setTimeout(() => setCopied(false), 1200);
              }}
              title="Copy trace ID"
            >
              {t.trace_id} {copied ? <Check className="h-3 w-3 text-success" /> : <Copy className="h-3 w-3" />}
            </button>
            <Badge tone="info">{formatNs(t.duration_ns)}</Badge>
            <Badge>{t.span_count} spans</Badge>
            <Badge>{t.services.length} services</Badge>
            {t.error_count > 0 ? <Badge tone="danger">{t.error_count} errors</Badge> : <Badge tone="success">no errors</Badge>}
            <span className="text-xs text-muted-foreground">{new Date(t.start).toLocaleString()}</span>
            {t.truncated && <Badge tone="warning">truncated to {t.spans.length} spans</Badge>}
          </>
        }
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => router.back()}>
              <ArrowLeft className="h-4 w-4" /> Back
            </Button>
            <AnalyzeButton target={{ kind: "trace", id: t.trace_id, label: `${t.root_service} ${t.root_name}` }} />
            <Button variant="outline" size="sm" onClick={download}>
              <Download className="h-4 w-4" /> JSON
            </Button>
          </>
        }
      />
      <APMNav />

      {/* Service breakdown by self time */}
      <div className="panel mb-3 p-3">
        <div className="mb-2 flex items-center gap-2 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
          <Sigma className="h-3.5 w-3.5" /> Time spent per service (self time)
        </div>
        <div className="flex h-2.5 overflow-hidden rounded-full bg-muted">
          {bySvc.map((s) => (
            <div key={s.service} style={{ width: `${(s.selfNs / totalSelf) * 100}%`, background: serviceColor(s.service) }} title={`${s.service}: ${formatNs(s.selfNs)}`} />
          ))}
        </div>
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs">
          {bySvc.map((s) => (
            <Link key={s.service} href={`/apm/services/${encodeURIComponent(s.service)}`} className="flex items-center gap-1.5 hover:underline">
              <span className="h-2 w-2 rounded-sm" style={{ background: serviceColor(s.service) }} />
              {s.service}
              <span className="tabular-nums text-muted-foreground">
                {((s.selfNs / totalSelf) * 100).toFixed(1)}% · {s.spans} spans
              </span>
            </Link>
          ))}
        </div>
      </div>

      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Segmented<Layout>
          value={layout}
          onChange={setLayout}
          options={[
            { id: "both", label: "Flamegraph + Waterfall" },
            { id: "flame", label: <span className="flex items-center gap-1"><Flame className="h-3 w-3" /> Flamegraph</span> },
            { id: "waterfall", label: <span className="flex items-center gap-1"><GanttChart className="h-3 w-3" /> Waterfall</span> },
          ]}
        />
        <div className="relative w-72">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Find spans (name, service, attribute)…" className="h-8 pl-8 text-xs" />
        </div>
        {query && <span className="text-xs text-muted-foreground">{highlight.size} match{highlight.size === 1 ? "" : "es"}</span>}
        <Button variant={showCritical ? "default" : "outline"} size="sm" onClick={() => setShowCritical((v) => !v)} title="Highlight the chain of spans that determines the trace duration">
          <Waypoints className="h-4 w-4" /> Critical path
        </Button>
      </div>

      <div className={selectedNode ? "grid gap-3 2xl:grid-cols-[minmax(0,1fr)_440px]" : ""}>
        <div className="min-w-0 space-y-3">
          {layout !== "waterfall" && (
            <Panel title="Flamegraph" icon={Flame}>
              <Flamegraph model={model} selected={selected} highlight={highlight} critical={critical} onSelect={setSelected} />
            </Panel>
          )}
          {layout !== "flame" && (
            <Panel title="Waterfall" icon={GanttChart}>
              <Waterfall model={model} selected={selected} highlight={highlight} critical={critical} onSelect={setSelected} />
            </Panel>
          )}
        </div>
        {selectedNode && (
          <div className="2xl:sticky 2xl:top-16 2xl:h-[calc(100vh-5rem)]">
            <SpanDetails span={selectedNode} traceStart={t.start} logs={logs.data} onClose={() => setSelected(undefined)} />
          </div>
        )}
      </div>

      <div className="mt-3 grid gap-3 xl:grid-cols-2">
        <Panel title="Trace statistics" icon={Sigma} description="Per service and operation: span count, total and self time">
          <div className="max-h-96 overflow-auto">
            <table className="w-full text-xs">
              <thead className="sticky top-0 bg-panel text-left text-[11px] uppercase tracking-wider text-muted-foreground">
                <tr>
                  <th className="py-1.5 pr-2 font-medium">Service / operation</th>
                  <th className="py-1.5 pr-2 text-right font-medium">Count</th>
                  <th className="py-1.5 pr-2 text-right font-medium">Total</th>
                  <th className="py-1.5 pr-2 text-right font-medium">Self</th>
                  <th className="py-1.5 text-right font-medium">Max</th>
                </tr>
              </thead>
              <tbody>
                {stats.map((s) => (
                  <tr key={`${s.service}|${s.name}`} className="border-t border-border/50">
                    <td className="py-1.5 pr-2">
                      <span className="mr-1.5 inline-block h-2 w-2 rounded-sm" style={{ background: serviceColor(s.service) }} />
                      <span className="text-muted-foreground">{s.service}</span> <span className="font-mono">{s.name}</span>
                      {s.errors > 0 && <Badge tone="danger" className="ml-1 py-0 text-[10px]">{s.errors} err</Badge>}
                    </td>
                    <td className="py-1.5 pr-2 text-right tabular-nums">{s.count}</td>
                    <td className="py-1.5 pr-2 text-right tabular-nums">{formatNs(s.totalNs)}</td>
                    <td className="py-1.5 pr-2 text-right font-medium tabular-nums">{formatNs(s.selfNs)}</td>
                    <td className="py-1.5 text-right tabular-nums">{formatNs(s.maxNs)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Panel>
        <Panel title="Logs of this trace" icon={ScrollText} description="Logs with this trace_id (OpenTelemetry log correlation) in the trace time window" loading={logs.isFetching} error={logs.error}>
          <div className="max-h-96 overflow-auto">
            <LogList logs={logs.data ?? []} empty="No correlated logs. Send application logs through OpenTelemetry (or include the trace ID in log lines) to see them here." />
          </div>
        </Panel>
      </div>
    </>
  );
}
