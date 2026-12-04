"use client";

import { useEffect, useState } from "react";
import { History, Play } from "lucide-react";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { PageHeader } from "@/components/layouts/app-shell";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { TimeRange, rangeSeconds } from "@/components/filters/time-range";
import { Button, Card, CardContent, CardHeader, CardTitle, ErrorBox, Input, Select, Textarea } from "@/components/ui";
import { labelsToString } from "@/lib/utils";

const PRESETS: Record<string, string> = {
  "CPU by host": "avg by (host_name) (system_cpu_busy)",
  "Memory by host": "max by (host_name) (system_memory_utilization)",
  "Disk usage by mountpoint": "max by (host_name, mountpoint) (system_filesystem_utilization)",
  "Network RX by host": 'sum by (host_name) (rate(system_network_io{direction="receive"}[5m]))',
  "Container CPU": "sum by (container_name) (container_cpu_utilization)",
  "Container memory": "sum by (container_name) (container_memory_usage)",
  "Failed services": "sum by (host_name, service_name) (system_service_failed) > 0",
  "Pod restarts (1h)": "sum by (k8s_namespace_name, k8s_pod_name) (increase(k8s_pod_restarts[1h])) > 0",
  "Agent queue size": "max by (host_name) (observepilot_agent_queue_items)",
};

const HISTORY_KEY = "observepilot.metricHistory";

export function MetricsExplorer() {
  const [draft, setDraft] = useState(PRESETS["CPU by host"]);
  const [query, setQuery] = useState(draft);
  const [range, setRange] = useState("1h");
  const [compare, setCompare] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const main = useMetricQuery(query, rangeSeconds(range));
  const cmp = useMetricQuery(compare, rangeSeconds(range), { enabled: !!compare });

  useEffect(() => {
    try {
      setHistory(JSON.parse(localStorage.getItem(HISTORY_KEY) ?? "[]"));
    } catch {
      /* ignore */
    }
  }, []);

  function run() {
    setQuery(draft.trim());
    const h = [draft.trim(), ...history.filter((x) => x !== draft.trim())].slice(0, 20);
    setHistory(h);
    try {
      localStorage.setItem(HISTORY_KEY, JSON.stringify(h));
    } catch {
      /* ignore */
    }
  }

  return (
    <div>
      <PageHeader title="Metrics explorer" description="MetricsQL / PromQL over VictoriaMetrics, automatically scoped to your organization by the Platform API." actions={<TimeRange value={range} onChange={setRange} />} />
      <Card>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap gap-2">
            <Select onChange={(e) => e.target.value && setDraft(PRESETS[e.target.value])} defaultValue="" aria-label="Presets">
              <option value="">Presets…</option>
              {Object.keys(PRESETS).map((k) => (
                <option key={k}>{k}</option>
              ))}
            </Select>
            <Select onChange={(e) => e.target.value && setDraft(e.target.value)} defaultValue="" aria-label="History">
              <option value="">Query history…</option>
              {history.map((h) => (
                <option key={h} value={h}>
                  {h.slice(0, 80)}
                </option>
              ))}
            </Select>
          </div>
          <Textarea
            rows={3}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) run();
            }}
            aria-label="Query"
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button onClick={run}>
              <Play className="h-4 w-4" /> Run query
            </Button>
            <span className="text-xs text-muted-foreground">⌘/Ctrl + Enter</span>
            <Input placeholder="Compare with another query (optional)" value={compare} onChange={(e) => setCompare(e.target.value)} className="ml-auto max-w-md" />
          </div>
        </CardContent>
      </Card>

      <div className="mt-4 space-y-4">
        {main.error && <ErrorBox error={main.error} />}
        <Card>
          <CardHeader>
            <CardTitle className="font-mono text-xs">{query}</CardTitle>
            <span className="text-xs text-muted-foreground">{main.data?.series.length ?? 0} series</span>
          </CardHeader>
          <CardContent className="p-2">{main.isLoading ? <div className="h-80 animate-pulse rounded bg-muted" /> : <TimeSeriesChart series={main.data?.series ?? []} height={320} />}</CardContent>
        </Card>
        {compare && (
          <Card>
            <CardHeader>
              <CardTitle className="font-mono text-xs">{compare}</CardTitle>
            </CardHeader>
            <CardContent className="p-2">{cmp.error ? <ErrorBox error={cmp.error} /> : <TimeSeriesChart series={cmp.data?.series ?? []} height={240} />}</CardContent>
          </Card>
        )}
        {main.data && main.data.series.length > 0 && (
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <History className="h-4 w-4" /> Latest values
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-1 text-sm">
              {main.data.series.map((s, i) => (
                <div key={i} className="flex justify-between gap-4 font-mono text-xs">
                  <span className="truncate">{labelsToString(s.labels) || "{}"}</span>
                  <span className="tabular-nums">{s.points.at(-1)?.[1].toPrecision(5)}</span>
                </div>
              ))}
            </CardContent>
          </Card>
        )}
      </div>
    </div>
  );
}
