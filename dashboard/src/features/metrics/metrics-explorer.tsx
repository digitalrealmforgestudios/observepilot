"use client";

import { useEffect, useState } from "react";
import { Activity, BarChart3, Bookmark, Eye, EyeOff, History, LineChart, Play, Plus, Trash2 } from "lucide-react";
import { MetricPanel, defaultName } from "@/components/panels/panel";
import { PageHeader } from "@/components/layouts/app-shell";
import { Button, Kbd, Segmented, Select, Textarea } from "@/components/ui";
import { useQueryClient } from "@tanstack/react-query";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import type { SavedQuery } from "@/types/dashboards";
import type { Unit } from "@/lib/units";
import { cn } from "@/lib/utils";

const PRESETS: { group: string; items: { name: string; query: string; unit: Unit }[] }[] = [
  {
    group: "Host",
    items: [
      { name: "CPU busy by server", query: "avg by (host_name) (system_cpu_busy)", unit: "percent" },
      { name: "CPU time by mode", query: 'avg by (state) (system_cpu_utilization{state!="idle"})', unit: "percent" },
      { name: "Load average (1m)", query: "max by (host_name) (system_cpu_load_average_1m)", unit: "number" },
      { name: "Memory used", query: "max by (host_name) (system_memory_utilization)", unit: "percent" },
      { name: "Disk usage by mount", query: "max by (host_name, mountpoint) (system_filesystem_utilization)", unit: "percent" },
      { name: "Network receive", query: 'sum by (host_name) (rate(system_network_io{direction="receive",device!~"lo|lo0"}[5m]))', unit: "bits" },
      { name: "Disk write throughput", query: 'sum by (host_name) (rate(system_disk_io{direction="write"}[5m]))', unit: "bytesRate" },
      { name: "TCP connections by state", query: 'sum by (state) (system_network_connections{protocol="tcp"})', unit: "count" },
    ],
  },
  {
    group: "Containers",
    items: [
      { name: "Container CPU", query: "topk(10, sum by (container_name) (container_cpu_utilization))", unit: "percent" },
      { name: "Container memory", query: "topk(10, sum by (container_name) (container_memory_usage))", unit: "bytes" },
      { name: "Container restarts (1h)", query: "sum by (container_name) (increase(container_restarts[1h])) > 0", unit: "count" },
    ],
  },
  {
    group: "Services & processes",
    items: [
      { name: "Failed services", query: "sum by (host_name, service_name) (system_service_failed) > 0", unit: "count" },
      { name: "Top processes by CPU", query: "topk(10, sum by (host_name, process_executable_name) (process_cpu_utilization))", unit: "percent" },
    ],
  },
  {
    group: "Kubernetes",
    items: [
      { name: "Pod restarts (1h)", query: "sum by (k8s_namespace_name, k8s_pod_name) (increase(k8s_pod_restarts[1h])) > 0", unit: "count" },
      { name: "Pod CPU (cores)", query: "topk(10, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_cpu_usage))", unit: "number" },
    ],
  },
  {
    group: "Agents",
    items: [
      { name: "Agent queue size", query: "max by (host_name) (observepilot_agent_queue_bytes)", unit: "bytes" },
      { name: "Agent CPU", query: "max by (host_name) (observepilot_agent_cpu_utilization) / 100", unit: "percent" },
    ],
  },
];

const UNITS: { id: Unit; label: string }[] = [
  { id: "number", label: "Number" },
  { id: "percent", label: "Percent (0–1)" },
  { id: "bytes", label: "Bytes" },
  { id: "bytesRate", label: "Bytes/s" },
  { id: "bits", label: "Bits/s (from bytes/s)" },
  { id: "ops", label: "Ops/s" },
  { id: "latency", label: "Seconds (latency)" },
  { id: "seconds", label: "Duration" },
  { id: "count", label: "Count" },
];

interface Q {
  id: string;
  text: string;
  enabled: boolean;
}

const HISTORY_KEY = "observepilot.metricHistory";
const LETTERS = ["A", "B", "C", "D"];

export function MetricsExplorer() {
  const [queries, setQueries] = useState<Q[]>([{ id: "A", text: PRESETS[0].items[0].query, enabled: true }]);
  const [applied, setApplied] = useState<Q[]>(queries);
  const [unit, setUnit] = useState<Unit>("percent");
  const [viz, setViz] = useState<"lines" | "area" | "stacked" | "bars">("lines");
  const [history, setHistory] = useState<string[]>([]);

  useEffect(() => {
    try {
      setHistory(JSON.parse(localStorage.getItem(HISTORY_KEY) ?? "[]"));
    } catch {
      /* ignore */
    }
  }, []);

  function run(next = queries) {
    const clean = next.map((q) => ({ ...q, text: q.text.trim() })).filter((q) => q.text);
    setApplied(clean);
    const h = [...clean.map((q) => q.text), ...history.filter((x) => !clean.some((q) => q.text === x))].slice(0, 25);
    setHistory(h);
    try {
      localStorage.setItem(HISTORY_KEY, JSON.stringify(h));
    } catch {
      /* ignore */
    }
  }

  const update = (id: string, patch: Partial<Q>) => setQueries((qs) => qs.map((q) => (q.id === id ? { ...q, ...patch } : q)));
  const active = applied.filter((q) => q.enabled);
  const multi = active.length > 1;

  return (
    <div>
      <PageHeader icon={Activity} title="Metrics explorer" description="MetricsQL / PromQL over VictoriaMetrics, automatically scoped to your organization by the Platform API." />
      <div className="grid gap-3 xl:grid-cols-[1fr_300px]">
        <div className="min-w-0 space-y-3">
          <div className="panel p-3">
            <div className="space-y-2">
              {queries.map((q) => (
                <div key={q.id} className={cn("flex gap-2", !q.enabled && "opacity-50")}>
                  <div className="flex w-7 shrink-0 flex-col items-center gap-1 pt-1">
                    <span className="flex h-6 w-6 items-center justify-center rounded-md bg-primary/15 text-xs font-semibold text-primary">{q.id}</span>
                    <button onClick={() => update(q.id, { enabled: !q.enabled })} className="rounded p-1 text-muted-foreground hover:text-foreground" aria-label="Toggle query" title="Enable / disable">
                      {q.enabled ? <Eye className="h-3.5 w-3.5" /> : <EyeOff className="h-3.5 w-3.5" />}
                    </button>
                    {queries.length > 1 && (
                      <button
                        onClick={() => setQueries((qs) => qs.filter((x) => x.id !== q.id))}
                        className="rounded p-1 text-muted-foreground hover:text-danger"
                        aria-label="Remove query"
                        title="Remove"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </div>
                  <Textarea
                    rows={2}
                    value={q.text}
                    onChange={(e) => update(q.id, { text: e.target.value })}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                        e.preventDefault();
                        run();
                      }
                    }}
                    aria-label={`Query ${q.id}`}
                    placeholder="e.g. avg by (host_name) (system_cpu_busy)"
                    spellCheck={false}
                  />
                </div>
              ))}
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2 border-t pt-3">
              <Button size="sm" onClick={() => run()}>
                <Play className="h-3.5 w-3.5" /> Run queries
              </Button>
              <span className="text-[11px] text-muted-foreground">
                <Kbd>⌘</Kbd> / <Kbd>Ctrl</Kbd> + <Kbd>Enter</Kbd>
              </span>
              <SaveQueryButton query={queries[0]?.text ?? ""} />
              {queries.length < 4 && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => setQueries((qs) => [...qs, { id: LETTERS.find((l) => !qs.some((q) => q.id === l)) ?? "D", text: "", enabled: true }])}
                >
                  <Plus className="h-3.5 w-3.5" /> Add query
                </Button>
              )}
              <div className="ml-auto flex flex-wrap items-center gap-2">
                <Segmented
                  value={viz}
                  onChange={setViz}
                  options={[
                    { id: "lines", label: <LineChart className="h-3.5 w-3.5" /> },
                    { id: "area", label: "Area" },
                    { id: "stacked", label: "Stacked" },
                    { id: "bars", label: <BarChart3 className="h-3.5 w-3.5" /> },
                  ]}
                />
                <Select value={unit} onChange={(e) => setUnit(e.target.value as Unit)} className="h-8 text-xs" aria-label="Unit">
                  {UNITS.map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.label}
                    </option>
                  ))}
                </Select>
              </div>
            </div>
          </div>

          {active.length > 0 ? (
            <MetricPanel
              key={JSON.stringify(active)}
              title={active.length === 1 ? active[0].text : `${active.length} queries`}
              queries={active.map((q) => ({ query: q.text, name: multi ? (l: Record<string, string>) => `${q.id}: ${defaultName(l)}` : undefined }))}
              unit={unit}
              height={380}
              legend="table"
              stacked={viz === "stacked"}
              area={viz === "area" || viz === "stacked" ? true : viz === "lines" ? false : undefined}
              type={viz === "bars" ? "bar" : "line"}
            />
          ) : (
            <div className="panel flex h-60 items-center justify-center text-sm text-muted-foreground">Enter a query and press Run.</div>
          )}
        </div>

        <aside className="space-y-3">
          <div className="panel p-3">
            <div className="mb-2 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">Presets</div>
            <div className="max-h-[420px] space-y-3 overflow-y-auto pr-1">
              {PRESETS.map((g) => (
                <div key={g.group}>
                  <div className="mb-1 text-xs font-medium">{g.group}</div>
                  <div className="space-y-0.5">
                    {g.items.map((p) => (
                      <button
                        key={p.name}
                        onClick={() => {
                          const next = queries.map((q, i) => (i === 0 ? { ...q, text: p.query, enabled: true } : q));
                          setQueries(next);
                          setUnit(p.unit);
                          run(next);
                        }}
                        className="block w-full truncate rounded px-2 py-1 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
                        title={p.query}
                      >
                        {p.name}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </div>
          <SavedQueries
            onPick={(text) => {
              const next = queries.map((q, i) => (i === 0 ? { ...q, text, enabled: true } : q));
              setQueries(next);
              run(next);
            }}
          />
          <div className="panel p-3">
            <div className="mb-2 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">
              <History className="h-3.5 w-3.5" /> History
            </div>
            {history.length === 0 ? (
              <p className="text-xs text-muted-foreground">Queries you run appear here.</p>
            ) : (
              <div className="max-h-64 space-y-0.5 overflow-y-auto">
                {history.map((h) => (
                  <button
                    key={h}
                    onClick={() => setQueries((qs) => qs.map((q, i) => (i === 0 ? { ...q, text: h } : q)))}
                    className="block w-full truncate rounded px-2 py-1 text-left font-mono text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground"
                    title={h}
                  >
                    {h}
                  </button>
                ))}
              </div>
            )}
          </div>
        </aside>
      </div>
    </div>
  );
}

function SaveQueryButton({ query }: { query: string }) {
  const { params } = useScope();
  const qc = useQueryClient();
  const [busy, setBusy] = useState(false);
  return (
    <Button
      size="sm"
      variant="ghost"
      disabled={!query.trim() || busy}
      onClick={async () => {
        const name = window.prompt("Name of the saved query", query.slice(0, 60));
        if (!name) return;
        setBusy(true);
        try {
          await api("/saved-queries", { method: "POST", query: params, body: { name, kind: "metrics", query } });
          qc.invalidateQueries({ queryKey: ["/saved-queries"] });
        } catch (e) {
          window.alert((e as Error).message);
        } finally {
          setBusy(false);
        }
      }}
    >
      <Bookmark className="h-3.5 w-3.5" /> Save
    </Button>
  );
}

function SavedQueries({ onPick }: { onPick: (q: string) => void }) {
  const { params } = useScope();
  const qc = useQueryClient();
  const saved = useApi<SavedQuery[]>("/saved-queries", { kind: "metrics" }, { retry: false });
  if (!saved.data?.length) return null;
  return (
    <div className="panel p-3">
      <div className="mb-2 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">
        <Bookmark className="h-3.5 w-3.5" /> Saved queries
      </div>
      <div className="max-h-64 space-y-0.5 overflow-y-auto">
        {saved.data.map((q) => (
          <div key={q.id} className="group flex items-center gap-1">
            <button onClick={() => onPick(q.query)} className="min-w-0 flex-1 truncate rounded px-2 py-1 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground" title={q.query}>
              {q.name}
            </button>
            <button
              className="rounded p-1 text-muted-foreground opacity-0 hover:text-danger group-hover:opacity-100"
              aria-label={`Delete ${q.name}`}
              onClick={async () => {
                if (!window.confirm(`Delete saved query "${q.name}"?`)) return;
                await api(`/saved-queries/${q.id}`, { method: "DELETE", query: params }).catch((e: Error) => window.alert(e.message));
                qc.invalidateQueries({ queryKey: ["/saved-queries"] });
              }}
            >
              <Trash2 className="h-3 w-3" />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}
