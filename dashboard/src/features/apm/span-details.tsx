"use client";

// Span detail panel: overview, attributes, resource, events (with exception
// stack traces), links and the logs emitted while the span was active.

import { useMemo, useState } from "react";
import Link from "next/link";
import { Check, Copy, ExternalLink, Search, TriangleAlert, X } from "lucide-react";
import { Badge, DefinitionList, Input, Tabs } from "@/components/ui";
import { cn } from "@/lib/utils";
import type { LogEntry } from "@/types/api";
import type { SpanNode } from "./trace-model";
import { attrString, formatNs, serviceColor } from "./utils";

type Tab = "overview" | "attributes" | "resource" | "events" | "links" | "logs";

export function SpanDetails({ span, traceStart, logs, onClose }: { span: SpanNode; traceStart: string; logs?: LogEntry[]; onClose: () => void }) {
  const [tab, setTab] = useState<Tab>("overview");
  const spanLogs = useMemo(() => (logs ?? []).filter((l) => l.labels?.span_id === span.span_id), [logs, span.span_id]);
  const exceptions = (span.events ?? []).filter((e) => e.name === "exception");
  const start = new Date(new Date(traceStart).getTime() + span.start_offset_ns / 1e6);

  return (
    <aside className="panel flex min-h-0 flex-col">
      <div className="flex items-start gap-2 border-b px-3.5 py-3">
        <span className="mt-1 h-3 w-3 shrink-0 rounded-sm" style={{ background: serviceColor(span.service) }} />
        <div className="min-w-0 flex-1">
          <div className="text-xs text-muted-foreground">{span.service}</div>
          <div className="break-all font-mono text-[13px] font-medium">{span.name}</div>
          <div className="mt-1.5 flex flex-wrap gap-1">
            <Badge>{span.kind}</Badge>
            <Badge tone={span.status_code === "error" ? "danger" : span.status_code === "ok" ? "success" : "neutral"}>{span.status_code}</Badge>
            <Badge tone="info">{formatNs(span.duration_ns)}</Badge>
          </div>
        </div>
        <button onClick={onClose} className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Close span details">
          <X className="h-4 w-4" />
        </button>
      </div>
      <Tabs<Tab>
        className="px-2"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "overview", label: "Overview" },
          { id: "attributes", label: "Attributes", count: Object.keys(span.attributes ?? {}).length },
          { id: "resource", label: "Resource", count: Object.keys(span.resource ?? {}).length },
          { id: "events", label: "Events", count: span.events?.length ?? 0 },
          { id: "links", label: "Links", count: span.links?.length ?? 0 },
          { id: "logs", label: "Logs", count: spanLogs.length },
        ]}
      />
      <div className="min-h-0 flex-1 overflow-y-auto p-3.5">
        {tab === "overview" && (
          <div className="space-y-4">
            {span.status_message && (
              <div className="flex items-start gap-2 rounded-md border border-danger/30 bg-danger/10 p-2.5 text-xs text-danger">
                <TriangleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span className="break-words">{span.status_message}</span>
              </div>
            )}
            <DefinitionList
              items={[
                ["Duration", formatNs(span.duration_ns)],
                ["Self time", formatNs(span.selfNs)],
                ["Start", <span key="s" title={start.toISOString()}>{start.toLocaleTimeString(undefined, { hour12: false })}.{String(start.getMilliseconds()).padStart(3, "0")}</span>],
                ["Offset", `+${formatNs(span.start_offset_ns)}`],
                ["Span ID", <CopyText key="id" text={span.span_id} />],
                ["Parent ID", span.parent_span_id ? <CopyText key="p" text={span.parent_span_id} /> : "— (root)"],
                ["Children", span.children.length],
                ["Library", span.scope_name ? `${span.scope_name}${span.scope_version ? ` ${span.scope_version}` : ""}` : "—"],
              ]}
            />
            {exceptions.map((ex, i) => (
              <ExceptionBlock key={i} attrs={ex.attributes ?? {}} />
            ))}
            <KeyHighlights attrs={span.attributes ?? {}} />
          </div>
        )}
        {tab === "attributes" && <AttrTable attrs={span.attributes ?? {}} />}
        {tab === "resource" && <AttrTable attrs={span.resource ?? {}} />}
        {tab === "events" && (
          <div className="space-y-2">
            {(span.events ?? []).length === 0 && <p className="text-xs text-muted-foreground">No events.</p>}
            {(span.events ?? []).map((ev, i) => (
              <div key={i} className="rounded-md border p-2.5">
                <div className="flex items-center gap-2 text-xs">
                  <span className={cn("h-2 w-2 rounded-full", ev.name === "exception" ? "bg-danger" : "bg-primary")} />
                  <span className="font-medium">{ev.name}</span>
                  <span className="ml-auto tabular-nums text-muted-foreground">+{formatNs(ev.time_offset_ns - span.start_offset_ns)} in span</span>
                </div>
                {ev.name === "exception" ? <ExceptionBlock attrs={ev.attributes ?? {}} /> : <AttrTable attrs={ev.attributes ?? {}} compact />}
              </div>
            ))}
          </div>
        )}
        {tab === "links" && (
          <div className="space-y-2">
            {(span.links ?? []).length === 0 && <p className="text-xs text-muted-foreground">No links.</p>}
            {(span.links ?? []).map((l, i) => (
              <div key={i} className="rounded-md border p-2.5 text-xs">
                <Link href={`/apm/traces/${l.trace_id}?span=${l.span_id}`} className="flex items-center gap-1 font-mono text-primary hover:underline">
                  {l.trace_id} / {l.span_id} <ExternalLink className="h-3 w-3" />
                </Link>
                <AttrTable attrs={l.attributes ?? {}} compact />
              </div>
            ))}
          </div>
        )}
        {tab === "logs" && <LogList logs={spanLogs} empty="No logs carry this span's span_id. Logs of the whole trace are listed below the trace." />}
      </div>
    </aside>
  );
}

function CopyText({ text }: { text: string }) {
  const [ok, setOk] = useState(false);
  return (
    <button
      className="inline-flex items-center gap-1 font-mono text-xs hover:text-primary"
      onClick={() => {
        void navigator.clipboard?.writeText(text);
        setOk(true);
        setTimeout(() => setOk(false), 1200);
      }}
      title="Copy"
    >
      {text}
      {ok ? <Check className="h-3 w-3 text-success" /> : <Copy className="h-3 w-3 opacity-60" />}
    </button>
  );
}

const HIGHLIGHT_KEYS = [
  ["http.request.method", "Method"],
  ["http.method", "Method"],
  ["url.full", "URL"],
  ["http.url", "URL"],
  ["http.route", "Route"],
  ["http.response.status_code", "Status code"],
  ["http.status_code", "Status code"],
  ["db.system", "Database"],
  ["db.query.text", "Statement"],
  ["db.statement", "Statement"],
  ["rpc.service", "RPC service"],
  ["rpc.method", "RPC method"],
  ["messaging.destination.name", "Destination"],
  ["server.address", "Server"],
  ["peer.service", "Peer service"],
] as const;

function KeyHighlights({ attrs }: { attrs: Record<string, unknown> }) {
  const items = HIGHLIGHT_KEYS.filter(([k]) => attrs[k] !== undefined);
  const seen = new Set<string>();
  const rows = items.filter(([, label]) => (seen.has(label) ? false : (seen.add(label), true)));
  if (rows.length === 0) return null;
  return (
    <div className="space-y-1.5">
      {rows.map(([k, label]) => (
        <div key={k}>
          <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{label}</div>
          {label === "Statement" ? (
            <pre className="mt-0.5 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded bg-muted p-2 font-mono text-[11px]">{attrString(attrs[k])}</pre>
          ) : (
            <div className="break-all font-mono text-xs">{attrString(attrs[k])}</div>
          )}
        </div>
      ))}
    </div>
  );
}

function ExceptionBlock({ attrs }: { attrs: Record<string, unknown> }) {
  return (
    <div className="mt-2 rounded-md border border-danger/30 bg-danger/5 p-2.5">
      <div className="text-xs font-semibold text-danger">{attrString(attrs["exception.type"]) || "Exception"}</div>
      {attrs["exception.message"] !== undefined && <div className="mt-0.5 break-words text-xs">{attrString(attrs["exception.message"])}</div>}
      {attrs["exception.stacktrace"] !== undefined && (
        <pre className="mt-2 max-h-72 overflow-auto whitespace-pre rounded bg-background/60 p-2 font-mono text-[10.5px] leading-relaxed">{attrString(attrs["exception.stacktrace"])}</pre>
      )}
    </div>
  );
}

function AttrTable({ attrs, compact }: { attrs: Record<string, unknown>; compact?: boolean }) {
  const [q, setQ] = useState("");
  const entries = Object.entries(attrs)
    .filter(([k, v]) => !q || k.toLowerCase().includes(q.toLowerCase()) || attrString(v).toLowerCase().includes(q.toLowerCase()))
    .sort(([a], [b]) => a.localeCompare(b));
  if (Object.keys(attrs).length === 0) return <p className="text-xs text-muted-foreground">None.</p>;
  return (
    <div className={compact ? "mt-2" : ""}>
      {!compact && (
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter attributes…" className="h-8 pl-8 text-xs" />
        </div>
      )}
      <table className="w-full text-xs">
        <tbody>
          {entries.map(([k, v]) => (
            <tr key={k} className="border-b border-border/50 align-top last:border-0">
              <td className="w-[40%] py-1.5 pr-2 font-mono text-[11px] text-muted-foreground">{k}</td>
              <td className="break-all py-1.5 font-mono text-[11px]">{attrString(v)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function LogList({ logs, empty }: { logs: LogEntry[]; empty: string }) {
  if (logs.length === 0) return <p className="text-xs text-muted-foreground">{empty}</p>;
  return (
    <div className="divide-y divide-border/60 font-mono text-[11px]">
      {logs.map((l, i) => {
        const sev = (l.labels?.detected_level || l.labels?.severity_text || l.labels?.level || "").toLowerCase();
        return (
          <div key={i} className="flex gap-2 py-1">
            <span className="shrink-0 tabular-nums text-muted-foreground">{new Date(l.timestamp).toLocaleTimeString(undefined, { hour12: false })}</span>
            {sev && <span className={cn("w-12 shrink-0 uppercase", sev.startsWith("err") || sev === "fatal" ? "text-danger" : sev.startsWith("warn") ? "text-warning" : "text-muted-foreground")}>{sev.slice(0, 5)}</span>}
            <span className="shrink-0 text-primary/80">{l.labels?.service_name}</span>
            <span className="min-w-0 whitespace-pre-wrap break-all">{l.line}</span>
          </div>
        );
      })}
    </div>
  );
}
