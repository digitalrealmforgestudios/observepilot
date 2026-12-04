"use client";

import { useEffect, useRef, useState } from "react";
import { Pause, Play } from "lucide-react";
import { openStream } from "@/lib/api/client";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import { Button, ErrorBox, Input, Select } from "@/components/ui";
import type { LogEntry, LogQueryResult } from "@/types/api";

export interface LogFilter {
  server?: string;
  source?: string;
  container?: string;
  namespace?: string;
  pod?: string;
  service?: string;
}

const severityColor = (line: string) =>
  /\b(error|fatal|panic|exception)\b/i.test(line) ? "text-danger" : /\bwarn(ing)?\b/i.test(line) ? "text-warning" : "";

/** Log list with search, severity, time range and live tail (SSE). */
export function LogViewer({ filter, height = 480 }: { filter: LogFilter; height?: number }) {
  const { params } = useScope();
  const [search, setSearch] = useState("");
  const [severity, setSeverity] = useState("");
  const [since, setSince] = useState("1h");
  const [live, setLive] = useState(false);
  const [tail, setTail] = useState<LogEntry[]>([]);
  const [streamErr, setStreamErr] = useState<string>();
  const bottom = useRef<HTMLDivElement>(null);

  const q = { ...filter, search, severity, since, limit: 500 };
  const hist = useApi<LogQueryResult>(live ? null : "/logs", q);

  useEffect(() => {
    if (!live) return;
    setTail([]);
    setStreamErr(undefined);
    let close: (() => void) | undefined;
    openStream(
      "/logs/stream",
      { ...params, ...filter, search, severity },
      (data) => {
        try {
          const e = JSON.parse(data) as LogEntry;
          setTail((t) => [...t.slice(-999), e]);
        } catch {
          /* ignore */
        }
      },
      setStreamErr,
    ).then((c) => (close = c));
    return () => close?.();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [live, JSON.stringify(filter), search, severity, params.org, params.project]);

  useEffect(() => {
    if (live) bottom.current?.scrollIntoView({ block: "end" });
  }, [tail, live]);

  const entries = live ? tail : [...(hist.data?.entries ?? [])].reverse();

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <Input placeholder="Search text…" value={search} onChange={(e) => setSearch(e.target.value)} className="max-w-xs" />
        <Select value={severity} onChange={(e) => setSeverity(e.target.value)} aria-label="Severity">
          <option value="">All severities</option>
          {["error", "warn", "info", "debug"].map((s) => (
            <option key={s}>{s}</option>
          ))}
        </Select>
        <Select value={since} onChange={(e) => setSince(e.target.value)} disabled={live} aria-label="Range">
          {["15m", "1h", "6h", "24h", "7d"].map((r) => (
            <option key={r} value={r}>
              Last {r}
            </option>
          ))}
        </Select>
        <Button variant={live ? "danger" : "outline"} onClick={() => setLive((l) => !l)}>
          {live ? <Pause className="h-4 w-4" /> : <Play className="h-4 w-4" />} {live ? "Stop live tail" : "Live tail"}
        </Button>
      </div>
      {hist.error && <ErrorBox error={hist.error} />}
      {streamErr && <ErrorBox error={streamErr} />}
      {hist.data?.query && !live && <div className="font-mono text-xs text-muted-foreground">LogQL: {hist.data.query}</div>}
      <div className="overflow-auto rounded-lg border bg-card font-mono text-xs" style={{ height }}>
        {entries.length === 0 && <div className="p-4 text-muted-foreground">{hist.isLoading ? "Loading…" : live ? "Waiting for new log lines…" : "No log lines"}</div>}
        {entries.map((e, i) => (
          <div key={i} className="flex gap-3 border-b px-3 py-1 hover:bg-muted/40">
            <span className="shrink-0 text-muted-foreground">{new Date(e.timestamp).toLocaleTimeString()}</span>
            <span className="w-36 shrink-0 truncate text-primary">{e.labels.container_name || e.labels.k8s_pod_name || e.labels.service_name || e.labels.host_name}</span>
            <span className={`whitespace-pre-wrap break-all ${severityColor(e.line)}`}>{e.line}</span>
          </div>
        ))}
        <div ref={bottom} />
      </div>
    </div>
  );
}
