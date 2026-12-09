"use client";

// On-demand container logs straight from the Kubernetes API through the
// agent (k8s.logs): container picker, previous instance (crash loops), tail
// size, follow (polling), search highlight and download.

import { useEffect, useMemo, useRef, useState } from "react";
import { Download, History, Pause, Play, RefreshCw } from "lucide-react";
import { download } from "@/components/code/code-view";
import { Button, ErrorBox, Input, Segmented, Select, Skeleton } from "@/components/ui";
import { useClusterTask } from "@/lib/api/tasks";
import { cn } from "@/lib/utils";
import type { K8sLogs } from "@/types/api";
import { useK8s } from "./context";

const TAILS = ["100", "500", "1000", "5000"] as const;

export function PodLogs({ namespace, pod, height = 460 }: { namespace: string; pod: string; height?: number }) {
  const { access } = useK8s();
  const [container, setContainer] = useState("");
  const [previous, setPrevious] = useState(false);
  const [tail, setTail] = useState<(typeof TAILS)[number]>("500");
  const [follow, setFollow] = useState(false);
  const [search, setSearch] = useState("");
  const box = useRef<HTMLPreElement>(null);
  const params = { namespace, name: pod, container: container.replace(/^init:/, "") || undefined, previous, tail_lines: Number(tail) };
  const q = useClusterTask<K8sLogs>("k8s.logs", params, { agentId: access.agentId, cluster: access.cluster, refetchInterval: follow ? 3000 : false, staleTime: 0 });

  useEffect(() => {
    if (!container && q.data?.container) setContainer(q.data.container);
  }, [q.data, container]);
  useEffect(() => {
    if (follow && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [q.data, follow]);

  const lines = useMemo(() => (q.data?.text ?? "").split("\n"), [q.data]);
  const needle = search.toLowerCase();
  const shown = needle ? lines.filter((l) => l.toLowerCase().includes(needle)) : lines;

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Select value={container} onChange={(e) => setContainer(e.target.value)} className="h-8 min-w-40 text-xs">
          {(q.data?.containers ?? (container ? [container] : [])).map((c) => (
            <option key={c} value={c}>
              {c}
            </option>
          ))}
        </Select>
        <Segmented options={TAILS.map((t) => ({ id: t, label: `${t} lines` }))} value={tail} onChange={setTail} size="xs" />
        <Button size="xs" variant={previous ? "subtle" : "outline"} onClick={() => setPrevious((p) => !p)} title="Logs of the previous (crashed / restarted) container instance">
          <History className="h-3.5 w-3.5" /> {previous ? "Previous instance" : "Current instance"}
        </Button>
        <Input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Filter lines…" className="h-8 w-48 text-xs" />
        <div className="ml-auto flex items-center gap-1.5">
          <Button size="xs" variant={follow ? "default" : "outline"} onClick={() => setFollow((f) => !f)}>
            {follow ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />} {follow ? "Following" : "Follow"}
          </Button>
          <Button size="xs" variant="outline" onClick={() => q.refetch()} aria-label="Refresh">
            <RefreshCw className={cn("h-3.5 w-3.5", q.isFetching && "animate-spin")} />
          </Button>
          <Button size="xs" variant="outline" disabled={!q.data?.text} onClick={() => download(q.data?.text ?? "", `${namespace}_${pod}_${q.data?.container ?? "logs"}.log`)} aria-label="Download">
            <Download className="h-3.5 w-3.5" />
          </Button>
        </div>
      </div>
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : q.isLoading ? (
        <Skeleton className="h-64 w-full" />
      ) : (
        <pre ref={box} style={{ height }} className="overflow-auto whitespace-pre-wrap break-all rounded-lg border border-border bg-[#0b0d12] px-3 py-2 font-mono text-[12px] leading-relaxed text-[#c9d1d9]">
          {shown.length === 1 && !shown[0] ? <span className="text-muted-foreground">No log lines{previous ? " for the previous instance" : ""}.</span> : shown.map((l, i) => <LogLine key={i} line={l} needle={needle} />)}
        </pre>
      )}
      {q.data?.truncated && <p className="text-[11px] text-muted-foreground">Output truncated by the agent — lower the tail size or use the Logs explorer for the full history.</p>}
    </div>
  );
}

function LogLine({ line, needle }: { line: string; needle: string }) {
  const tone = /\b(error|fatal|panic|exception)\b/i.test(line) ? "text-[#F2495C]" : /\bwarn(ing)?\b/i.test(line) ? "text-[#FF9830]" : undefined;
  // Timestamps from the API (RFC3339 prefix) are dimmed.
  const m = /^(\d{4}-\d{2}-\d{2}T\S+)\s(.*)$/.exec(line);
  const body = m ? m[2] : line;
  let content: React.ReactNode = body;
  if (needle) {
    const i = body.toLowerCase().indexOf(needle);
    if (i >= 0)
      content = (
        <>
          {body.slice(0, i)}
          <mark className="rounded-sm bg-warning/40 text-inherit">{body.slice(i, i + needle.length)}</mark>
          {body.slice(i + needle.length)}
        </>
      );
  }
  return (
    <div className={tone}>
      {m && <span className="mr-2 select-none text-[#6b7280]">{m[1].replace("T", " ").slice(0, 23)}</span>}
      {content}
    </div>
  );
}
