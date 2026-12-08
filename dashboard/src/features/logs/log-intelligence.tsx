"use client";

// Log intelligence: pattern clustering of log lines and metrics derived
// from logs (LogQL metric queries), with a shortcut to log-based alerts.

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { BellPlus, Play, Sparkles } from "lucide-react";
import { Panel } from "@/components/panels/panel";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { Sparkline } from "@/components/charts/viz";
import { Badge, Button, EmptyState, ErrorBox, Skeleton, Textarea } from "@/components/ui";
import type { LogFilter } from "@/components/infrastructure/log-viewer";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { cn, timeAgo } from "@/lib/utils";
import type { MetricQueryResult } from "@/types/api";

export interface LogPattern {
  pattern: string;
  count: number;
  share: number;
  first_seen: string;
  last_seen: string;
  sample: string;
  levels?: Record<string, number>;
  services?: string[];
  buckets: number[];
}

interface PatternResult {
  query: string;
  sampled: number;
  patterns: LogPattern[];
}

const LEVEL_TONE: Record<string, "danger" | "warning" | "info" | "neutral"> = { fatal: "danger", error: "danger", warn: "warning", info: "info", debug: "neutral" };

/** Renders a pattern with highlighted placeholders. */
function PatternText({ text }: { text: string }) {
  const parts = text.split(/(<[A-Z*]+>)/g);
  return (
    <span className="break-all font-mono text-[12px]">
      {parts.map((p, i) =>
        /^<[A-Z*]+>$/.test(p) ? (
          <span key={i} className="rounded bg-primary/15 px-1 text-primary">
            {p === "<*>" ? "…" : p.slice(1, -1).toLowerCase()}
          </span>
        ) : (
          <span key={i}>{p}</span>
        ),
      )}
    </span>
  );
}

/** Longest literal run of a pattern: a good search string for the pattern. */
export function patternSearch(p: string): string {
  return (
    p
      .split(/<[A-Z*]+>/)
      .map((s) => s.trim())
      .sort((a, b) => b.length - a.length)[0] ?? ""
  );
}

export function LogPatterns({ filter, onSearch }: { filter: LogFilter; onSearch: (s: string) => void }) {
  const { params } = useScope();
  const { rangeSeconds, refreshMs } = useTimeRange();
  const [level, setLevel] = useState("");
  const res = useQuery({
    queryKey: ["log-patterns", params, filter, rangeSeconds, level],
    queryFn: () => api<PatternResult>("/logs/patterns", { query: { ...params, ...filter, since: `${rangeSeconds}s`, severity: level || undefined } }),
    enabled: !!params.org,
    refetchInterval: refreshMs || false,
    placeholderData: (p) => p,
    retry: false,
  });
  const patterns = res.data?.patterns ?? [];
  const max = Math.max(1, ...patterns.flatMap((p) => p.buckets));
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <Sparkles className="h-3.5 w-3.5 text-primary" />
        {res.data ? (
          <span>
            <b className="text-foreground">{patterns.length}</b> patterns in the {res.data.sampled.toLocaleString()} most recent lines
          </span>
        ) : (
          <span>Clustering log lines…</span>
        )}
        <div className="ml-auto flex gap-1">
          {["", "error", "warn", "info"].map((l) => (
            <button key={l} onClick={() => setLevel(l)} className={cn("rounded px-2 py-1", level === l ? "bg-muted text-foreground" : "hover:text-foreground")}>
              {l || "all levels"}
            </button>
          ))}
        </div>
      </div>
      {res.error && <ErrorBox error={res.error} />}
      {res.isLoading ? (
        <Skeleton className="h-72" />
      ) : patterns.length === 0 ? (
        <EmptyState title="No log lines in this range" icon={Sparkles} />
      ) : (
        <div className="panel divide-y divide-border/60">
          {patterns.map((p) => (
            <button key={p.pattern} onClick={() => onSearch(patternSearch(p.pattern))} className="grid w-full grid-cols-[72px_minmax(0,1fr)_140px] items-center gap-3 px-3 py-2 text-left hover:bg-muted/50">
              <div className="text-right">
                <div className="text-sm font-semibold tabular-nums">{p.count.toLocaleString()}</div>
                <div className="text-[10px] tabular-nums text-muted-foreground">{(p.share * 100).toFixed(1)}%</div>
              </div>
              <div className="min-w-0">
                <PatternText text={p.pattern} />
                <div className="mt-1 flex flex-wrap items-center gap-1 text-[10px] text-muted-foreground">
                  {Object.entries(p.levels ?? {}).map(([l, n]) => (
                    <Badge key={l} tone={LEVEL_TONE[l] ?? "neutral"} className="py-0 text-[10px]">
                      {l} {n}
                    </Badge>
                  ))}
                  {(p.services ?? []).slice(0, 3).map((s) => (
                    <Badge key={s} className="py-0 text-[10px]">
                      {s}
                    </Badge>
                  ))}
                  <span>last {timeAgo(p.last_seen)}</span>
                </div>
              </div>
              <div title="Occurrences over the time range">
                <Sparkline points={p.buckets.map((v, i) => [i, v])} height={28} width="100%" max={max} color={(p.levels?.error ?? 0) + (p.levels?.fatal ?? 0) > 0 ? "#F2495C" : "#5794F2"} />
              </div>
            </button>
          ))}
        </div>
      )}
      <p className="text-[11px] text-muted-foreground">Click a pattern to search its lines. Numbers, IDs, IPs, UUIDs, e-mails and timestamps are masked before clustering.</p>
    </div>
  );
}

const PRESETS = [
  { name: "Error lines by service", query: `sum by (service_name) (count_over_time({observepilot_organization_id=~".+"} | detected_level=~"(?i)error|fatal|critical" [5m]))` },
  { name: "Log volume by source", query: `sum by (log_source) (rate({observepilot_organization_id=~".+"} [5m]))` },
  { name: "Errors by container", query: `topk(10, sum by (container_name) (count_over_time({log_source="docker"} |~ "(?i)error|exception" [5m])))` },
  { name: "HTTP 5xx in nginx logs", query: `sum(count_over_time({container_name=~".*nginx.*"} |~ "\\" 5\\\\d\\\\d " [5m]))` },
  { name: "Kubernetes warning events", query: `sum by (k8s_namespace_name) (count_over_time({log_source="kubernetes_events"} |= "Warning" [5m]))` },
];

export function LogMetrics() {
  const router = useRouter();
  const { params } = useScope();
  const { rangeSeconds, refreshMs } = useTimeRange();
  const [text, setText] = useState(PRESETS[0].query);
  const [query, setQuery] = useState(PRESETS[0].query);
  const res = useQuery({
    queryKey: ["log-metrics", params, query, rangeSeconds],
    queryFn: () => {
      const end = new Date();
      return api<MetricQueryResult>("/logs/metrics", { method: "POST", query: params, body: { query, start: new Date(end.getTime() - rangeSeconds * 1000).toISOString(), end: end.toISOString() } });
    },
    enabled: !!params.org && !!query,
    refetchInterval: refreshMs || false,
    placeholderData: (p) => p,
    retry: false,
  });
  const series = useMemo(() => res.data?.series ?? [], [res.data]);
  return (
    <div className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_280px]">
      <div className="min-w-0 space-y-3">
        <div className="panel space-y-2 p-3">
          <Textarea
            rows={3}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) setQuery(text);
            }}
            spellCheck={false}
            aria-label="LogQL metric query"
          />
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={() => setQuery(text)}>
              <Play className="h-3.5 w-3.5" /> Run
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => router.push(`/alerts?tab=rules&source=logs&expr=${encodeURIComponent(query)}`)}
              title="Create a log-based alert rule from this query"
            >
              <BellPlus className="h-3.5 w-3.5" /> Create alert
            </Button>
            <span className="self-center text-[11px] text-muted-foreground">LogQL metric query (count_over_time, rate, bytes_over_time…) — scoped to your project automatically.</span>
          </div>
        </div>
        {res.error && <ErrorBox error={res.error} />}
        <Panel title="Metric from logs" loading={res.isFetching}>
          <TimeSeriesChart series={series} height={360} legend="table" />
        </Panel>
      </div>
      <div className="panel h-fit p-3">
        <div className="mb-2 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">Presets</div>
        {PRESETS.map((p) => (
          <button
            key={p.name}
            onClick={() => {
              setText(p.query);
              setQuery(p.query);
            }}
            className="block w-full truncate rounded px-2 py-1 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
            title={p.query}
          >
            {p.name}
          </button>
        ))}
      </div>
    </div>
  );
}
