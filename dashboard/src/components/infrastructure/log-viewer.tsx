"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowDownWideNarrow, ArrowUpNarrowWide, ChevronRight, Download, Pause, Play, Search, WrapText } from "lucide-react";
import { openStream } from "@/lib/api/client";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { Button, ErrorBox, Segmented, Select } from "@/components/ui";
import { baseTooltip, useEChart } from "@/components/charts/echarts";
import { cn } from "@/lib/utils";
import type { LogEntry, LogQueryResult } from "@/types/api";

export interface LogFilter {
  server?: string;
  source?: string;
  container?: string;
  namespace?: string;
  pod?: string;
  service?: string;
  /** Raw LogQL (must start with a stream selector); overrides the label filters. */
  query?: string;
}

type SearchMode = "contains" | "icontains" | "regex" | "not_contains";

type Level = "error" | "warn" | "info" | "debug" | "other";

const LEVEL_COLOR: Record<Level, string> = { error: "#F2495C", warn: "#FF9830", info: "#5794F2", debug: "#8E96A4", other: "#5AC8C8" };
const LEVEL_CLASS: Record<Level, string> = {
  error: "bg-danger/15 text-danger",
  warn: "bg-warning/15 text-warning",
  info: "bg-primary/15 text-primary",
  debug: "bg-muted text-muted-foreground",
  other: "bg-muted text-muted-foreground",
};

export function levelOf(e: LogEntry): Level {
  const l = (e.labels.detected_level || e.labels.level || e.labels.severity_text || "").toLowerCase();
  if (/err|fatal|crit|panic|emerg|alert/.test(l)) return "error";
  if (/warn/.test(l)) return "warn";
  if (/info|notice/.test(l)) return "info";
  if (/debug|trace/.test(l)) return "debug";
  if (/\b(error|fatal|panic|exception|failed)\b/i.test(e.line)) return "error";
  if (/\bwarn(ing)?\b/i.test(e.line)) return "warn";
  if (/\binfo\b/i.test(e.line)) return "info";
  if (/\bdebug\b/i.test(e.line)) return "debug";
  return "other";
}

const sourceOf = (e: LogEntry) => e.labels.container_name || e.labels.k8s_pod_name || e.labels.service_name || e.labels.unit || e.labels.host_name || e.labels.filename || "—";

/** Log list with volume histogram, search, severity, live tail (SSE) and export. */
export function LogViewer({
  filter,
  height = 480,
  showHistogram = true,
  onFilter,
  initialSearch,
}: {
  filter: LogFilter;
  height?: number;
  showHistogram?: boolean;
  /** Pre-filled search text (e.g. from a log pattern). */
  initialSearch?: string;
  /** Enables clickable source facets (container / pod / service). */
  onFilter?: (patch: Partial<LogFilter>) => void;
}) {
  const { params } = useScope();
  const { range, rangeSeconds } = useTimeRange();
  const [search, setSearch] = useState(initialSearch ?? "");
  const [debounced, setDebounced] = useState(initialSearch ?? "");
  const [severity, setSeverity] = useState<"" | "error" | "warn" | "info" | "debug">("");
  const [live, setLive] = useState(false);
  const [order, setOrder] = useState<"desc" | "asc">("desc");
  const [mode, setMode] = useState<SearchMode>("icontains");
  const [limit, setLimit] = useState(1000);
  const [wrap, setWrap] = useState(true);
  const [tail, setTail] = useState<LogEntry[]>([]);
  const [streamErr, setStreamErr] = useState<string>();
  const [open, setOpen] = useState<Set<number>>(new Set());
  const bottom = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const t = setTimeout(() => setDebounced(search), 350);
    return () => clearTimeout(t);
  }, [search]);

  const q = { ...filter, search: debounced, search_mode: debounced ? mode : undefined, severity, since: range, limit, direction: order === "asc" ? "forward" : undefined };
  const hist = useApi<LogQueryResult>(live ? null : "/logs", q);

  useEffect(() => {
    if (!live) return;
    setTail([]);
    setStreamErr(undefined);
    let close: (() => void) | undefined;
    let cancelled = false;
    openStream(
      "/logs/stream",
      { ...params, ...filter, search: debounced, search_mode: debounced ? mode : undefined, severity },
      (data) => {
        try {
          const e = JSON.parse(data) as LogEntry;
          setTail((t) => [...t.slice(-4999), e]);
        } catch {
          /* ignore */
        }
      },
      setStreamErr,
    ).then((c) => {
      if (cancelled) c();
      else close = c;
    });
    return () => {
      cancelled = true;
      close?.();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [live, JSON.stringify(filter), debounced, mode, severity, params.org, params.project]);

  useEffect(() => {
    if (live && order === "asc") bottom.current?.scrollIntoView({ block: "end" });
  }, [tail, live, order]);

  // The API returns the newest lines first (backward) or the oldest first (forward).
  const entries = useMemo(() => (live ? (order === "desc" ? [...tail].reverse() : tail) : (hist.data?.entries ?? [])), [live, tail, hist.data, order]);
  const facets = useMemo(() => {
    const m = new Map<string, { label: string; patch: Partial<LogFilter>; n: number }>();
    for (const e of entries) {
      const l = e.labels;
      const [key, label, patch] = l.container_name
        ? [`c:${l.container_name}`, `container ${l.container_name}`, { container: l.container_name }]
        : l.k8s_pod_name
          ? [`p:${l.k8s_namespace_name}/${l.k8s_pod_name}`, `pod ${l.k8s_namespace_name}/${l.k8s_pod_name}`, { namespace: l.k8s_namespace_name, pod: l.k8s_pod_name }]
          : l.service_name
            ? [`s:${l.service_name}`, `service ${l.service_name}`, { service: l.service_name }]
            : [`h:${l.log_source ?? "other"}`, l.log_source ?? "other", { source: l.log_source }];
      const cur = m.get(key);
      if (cur) cur.n++;
      else m.set(key, { label, patch, n: 1 });
    }
    return [...m.values()].sort((a, b) => b.n - a.n).slice(0, 12);
  }, [entries]);
  const counts = useMemo(() => {
    const c: Record<Level, number> = { error: 0, warn: 0, info: 0, debug: 0, other: 0 };
    entries.forEach((e) => c[levelOf(e)]++);
    return c;
  }, [entries]);

  const download = () => {
    const text = entries.map((e) => `${e.timestamp} [${sourceOf(e)}] ${e.line}`).join("\n");
    const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `observepilot-logs-${new Date().toISOString().replace(/[:.]/g, "-")}.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full max-w-sm">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search text (case-insensitive)…"
            className="h-8 w-full rounded-md border border-border bg-panel-2 pl-8 pr-3 text-xs outline-none placeholder:text-muted-foreground hover:border-border-strong focus:border-primary/60 focus:ring-2 focus:ring-primary/20"
          />
        </div>
        <Select value={mode} onChange={(e) => setMode(e.target.value as SearchMode)} className="h-8 text-xs" aria-label="Search mode">
          <option value="icontains">contains (any case)</option>
          <option value="contains">contains (exact case)</option>
          <option value="regex">regex</option>
          <option value="not_contains">does not contain</option>
        </Select>
        <Segmented
          value={severity}
          onChange={setSeverity}
          options={[
            { id: "", label: "All" },
            { id: "error", label: "Error" },
            { id: "warn", label: "Warn" },
            { id: "info", label: "Info" },
            { id: "debug", label: "Debug" },
          ]}
        />
        <div className="ml-auto flex items-center gap-1.5">
          <Button variant="outline" size="sm" onClick={() => setOrder((o) => (o === "desc" ? "asc" : "desc"))} title="Sort order">
            {order === "desc" ? <ArrowDownWideNarrow className="h-3.5 w-3.5" /> : <ArrowUpNarrowWide className="h-3.5 w-3.5" />}
            {order === "desc" ? "Newest first" : "Oldest first"}
          </Button>
          <Select value={String(limit)} onChange={(e) => setLimit(Number(e.target.value))} disabled={live} className="h-8 text-xs" aria-label="Max lines">
            {[200, 500, 1000, 2000, 5000].map((n) => (
              <option key={n} value={n}>
                {n} lines
              </option>
            ))}
          </Select>
          <Button variant="ghost" size="icon-sm" onClick={() => setWrap((w) => !w)} aria-label="Toggle line wrap" title="Wrap lines" className={wrap ? "text-primary" : ""}>
            <WrapText className="h-3.5 w-3.5" />
          </Button>
          <Button variant="ghost" size="icon-sm" onClick={download} disabled={!entries.length} aria-label="Download" title="Download as .log">
            <Download className="h-3.5 w-3.5" />
          </Button>
          <Button variant={live ? "danger" : "outline"} size="sm" onClick={() => setLive((l) => !l)}>
            {live ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />} {live ? "Stop" : "Live tail"}
          </Button>
        </div>
      </div>

      {showHistogram && !live && <LogHistogram entries={entries} rangeSeconds={rangeSeconds} />}

      <div className="flex flex-wrap items-center gap-3 text-[11px] text-muted-foreground">
        {live ? (
          <span className="flex items-center gap-1.5 text-danger">
            <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-danger" /> Streaming · {tail.length} lines
          </span>
        ) : (
          <span>
            {entries.length} lines{entries.length >= limit ? ` (${order === "desc" ? "newest" : "oldest"} ${limit})` : ""} · {range} · {order === "desc" ? "newest first" : "oldest first"}
          </span>
        )}
        {(Object.keys(counts) as Level[]).map((l) =>
          counts[l] ? (
            <span key={l} className="flex items-center gap-1">
              <span className="h-2 w-2 rounded-sm" style={{ background: LEVEL_COLOR[l] }} />
              {l} {counts[l]}
            </span>
          ) : null,
        )}
        {hist.data?.query && !live && (
          <span className="ml-auto max-w-[50%] truncate font-mono" title={hist.data.query}>
            LogQL: {hist.data.query}
          </span>
        )}
      </div>

      {onFilter && facets.length > 1 && (
        <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
          <span className="text-muted-foreground">Sources:</span>
          {facets.map((f) => (
            <button
              key={f.label}
              onClick={() => onFilter(f.patch)}
              className="rounded-md border border-border bg-panel-2 px-1.5 py-0.5 hover:border-primary/60 hover:text-primary"
              title="Filter to this source"
            >
              {f.label} <span className="tabular-nums text-muted-foreground">{f.n}</span>
            </button>
          ))}
        </div>
      )}
      {hist.error && <ErrorBox error={hist.error} />}
      {streamErr && <ErrorBox error={streamErr} />}
      <div className="panel overflow-auto font-mono text-[12px] leading-5" style={{ height }}>
        {entries.length === 0 && (
          <div className="flex h-full items-center justify-center p-4 text-muted-foreground">
            {hist.isLoading ? "Loading…" : live ? "Waiting for new log lines…" : "No log lines match in this time range"}
          </div>
        )}
        {entries.map((e, i) => {
          const lvl = levelOf(e);
          const isOpen = open.has(i);
          return (
            <div key={i} className={cn("group border-b border-border/40", lvl === "error" && "bg-danger/[0.04]")}>
              <button
                onClick={() =>
                  setOpen((s) => {
                    const n = new Set(s);
                    if (n.has(i)) n.delete(i);
                    else n.add(i);
                    return n;
                  })
                }
                className="flex w-full gap-2.5 px-3 py-1 text-left hover:bg-muted/40"
              >
                <ChevronRight className={cn("mt-1 h-3 w-3 shrink-0 text-muted-foreground transition-transform", isOpen && "rotate-90")} />
                <span className="shrink-0 tabular-nums text-muted-foreground">{fmtTime(e.timestamp)}</span>
                <span className={cn("mt-0.5 h-4 shrink-0 rounded px-1 text-[10px] font-semibold uppercase leading-4", LEVEL_CLASS[lvl])}>{lvl === "other" ? "log" : lvl}</span>
                <span className="w-36 shrink-0 truncate text-[#8AB8FF]" title={sourceOf(e)}>
                  {sourceOf(e)}
                </span>
                <span className={cn("min-w-0", wrap ? "whitespace-pre-wrap break-all" : "truncate whitespace-pre")}>{highlight(e.line, debounced)}</span>
              </button>
              {isOpen && (
                <div className="mx-3 mb-2 ml-8 grid gap-x-4 gap-y-0.5 rounded-md border border-border/60 bg-panel-2 p-2 text-[11px] sm:grid-cols-2">
                  <div className="col-span-full text-muted-foreground">{new Date(e.timestamp).toISOString()}</div>
                  {Object.entries(e.labels)
                    .sort(([a], [b]) => a.localeCompare(b))
                    .map(([k, v]) => (
                      <div key={k} className="flex min-w-0 gap-2">
                        <span className="shrink-0 text-muted-foreground">{k}</span>
                        <span className="truncate">{v}</span>
                      </div>
                    ))}
                </div>
              )}
            </div>
          );
        })}
        <div ref={bottom} />
      </div>
    </div>
  );
}

function fmtTime(iso: string): string {
  const d = new Date(iso);
  return `${d.toLocaleDateString([], { month: "2-digit", day: "2-digit" })} ${d.toLocaleTimeString([], { hour12: false })}.${String(d.getMilliseconds()).padStart(3, "0")}`;
}

function highlight(line: string, term: string): React.ReactNode {
  if (!term) return line;
  const i = line.toLowerCase().indexOf(term.toLowerCase());
  if (i < 0) return line;
  return (
    <>
      {line.slice(0, i)}
      <mark className="rounded-sm bg-warning/30 px-0.5 text-foreground">{line.slice(i, i + term.length)}</mark>
      {highlight(line.slice(i + term.length), term)}
    </>
  );
}

/** Log volume over time, stacked by level (computed from the returned lines). */
export function LogHistogram({ entries, rangeSeconds, height = 90 }: { entries: LogEntry[]; rangeSeconds: number; height?: number }) {
  const data = useMemo(() => {
    const buckets = 60;
    const end = Date.now();
    const start = end - rangeSeconds * 1000;
    const size = (end - start) / buckets;
    const levels: Level[] = ["error", "warn", "info", "debug", "other"];
    const grid: Record<Level, number[]> = { error: [], warn: [], info: [], debug: [], other: [] };
    levels.forEach((l) => (grid[l] = new Array(buckets).fill(0)));
    entries.forEach((e) => {
      const t = new Date(e.timestamp).getTime();
      const b = Math.min(buckets - 1, Math.max(0, Math.floor((t - start) / size)));
      grid[levelOf(e)][b]++;
    });
    const xs = Array.from({ length: buckets }, (_, i) => start + i * size + size / 2);
    return { xs, levels, grid };
  }, [entries, rangeSeconds]);

  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      animation: false,
      grid: { left: 4, right: 4, top: 6, bottom: 2, containLabel: true },
      tooltip: { ...baseTooltip(c), trigger: "axis", axisPointer: { type: "shadow" } },
      xAxis: { type: "time", axisLabel: { color: c.muted, fontSize: 10, hideOverlap: true }, axisLine: { lineStyle: { color: c.border } }, axisTick: { show: false } },
      yAxis: { type: "value", splitNumber: 2, axisLabel: { color: c.muted, fontSize: 10 }, splitLine: { lineStyle: { color: c.grid } } },
      series: data.levels.map((l) => ({
        name: l,
        type: "bar",
        stack: "logs",
        barCategoryGap: "15%",
        itemStyle: { color: LEVEL_COLOR[l], borderRadius: 1 },
        data: data.xs.map((x, i) => [x, data.grid[l][i]]),
      })),
    }),
    [data],
    { height },
  );
  return (
    <div className="panel px-2 pb-1 pt-2">
      <div ref={ref} style={{ height, width: "100%" }} />
    </div>
  );
}
