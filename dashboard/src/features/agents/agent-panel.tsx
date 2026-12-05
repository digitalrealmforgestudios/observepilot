"use client";

import { useMemo } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Activity, CheckCircle2, CircleAlert, CircleSlash, ShieldAlert, Stethoscope } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge, toneOf } from "@/components/infrastructure/status";
import { MetricPanel, Panel, StatPanel } from "@/components/panels/panel";
import { SEMANTIC } from "@/components/charts/echarts";
import { ErrorBox, Skeleton, StatusDot } from "@/components/ui";
import { promEscape, cn, formatBytes, formatDuration, timeAgo } from "@/lib/utils";
import { useTimeRange } from "@/lib/ui-state";
import type { Agent, CollectorStatus, Diagnosis } from "@/types/api";

export function AgentPanel({ agentId, serverId }: { agentId: string; serverId?: string }) {
  const { refreshMs, rateWindow } = useTimeRange();
  const ag = useApi<Agent>(`/agents/${agentId}`, {}, { refetchInterval: refreshMs || 15_000 });
  const diag = useApi<Diagnosis>(serverId ? `/diagnose/server/${serverId}` : null, {}, { retry: false });
  const a = ag.data;
  const sel = `{observepilot_agent_id="${promEscape(agentId)}"}`;
  const q = useMemo(
    () => ({
      // reported in percent (0–100)
      cpu: `max(observepilot_agent_cpu_utilization${sel}) / 100`,
      rss: `max(observepilot_agent_memory_rss${sel})`,
      heap: `max(observepilot_agent_memory_heap${sel})`,
      queue: `max(observepilot_agent_queue_bytes${sel})`,
      queueMax: `max(observepilot_agent_queue_max_bytes${sel})`,
      batches: `sum(rate(observepilot_agent_export_batches${sel}[${rateWindow}]))`,
      retries: `sum(rate(observepilot_agent_export_retries${sel}[${rateWindow}]))`,
      goroutines: `max(observepilot_agent_goroutines${sel})`,
      pending: `max(observepilot_agent_pipeline_pending${sel})`,
    }),
    [sel, rateWindow],
  );

  if (ag.error) return <ErrorBox error={ag.error} />;
  if (!a) return <Skeleton className="h-64" />;
  const st = a.stats;
  const collectors = a.collectors ?? [];
  const failing = collectors.filter((c) => c.failures > 0 || c.state === "failed" || c.state === "error").length;
  const queuePct = st && st.queue_max_bytes ? st.queue_bytes / st.queue_max_bytes : undefined;

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel title="Status" display={<StatusBadge status={a.status} />} sub={`heartbeat ${timeAgo(a.last_heartbeat)}`} />
        <StatPanel title="Version" display={<span className="font-mono text-xl">{a.version}</span>} sub={a.desired_version && a.desired_version !== a.version ? `upgrade to ${a.desired_version} pending` : `mode ${a.mode}`} />
        <StatPanel title="Agent CPU" value={st ? st.cpu_percent / 100 : undefined} unit="percent" thresholds={{ warn: 0.25, crit: 0.5 }} sub={st ? `${st.goroutines} goroutines` : undefined} />
        <StatPanel title="Agent memory" display={st ? formatBytes(st.memory_rss_bytes) : "—"} color={SEMANTIC.info} sub={st ? `up ${formatDuration(st.uptime_seconds)}` : undefined} />
        <StatPanel
          title="Buffer queue"
          value={queuePct}
          unit="percent"
          thresholds={{ warn: 0.5, crit: 0.8 }}
          sub={st ? `${st.queue_items} items · ${formatBytes(st.queue_bytes)} of ${formatBytes(st.queue_max_bytes)}` : undefined}
        />
        <StatPanel title="Dropped" value={st?.dropped ?? 0} unit="count" color={st?.dropped ? SEMANTIC.crit : SEMANTIC.ok} sub={`${st?.export_retries ?? 0} export retries · last export ${timeAgo(st?.last_export)}`} />
      </div>

      <div className="grid gap-3 lg:grid-cols-2 xl:grid-cols-4">
        <MetricPanel title="Agent CPU" queries={[{ query: q.cpu, name: "cpu" }]} unit="percent" min={0} height={150} group={`agent-${agentId}`} />
        <MetricPanel
          title="Agent memory"
          queries={[
            { query: q.rss, name: "rss" },
            { query: q.heap, name: "heap" },
          ]}
          unit="bytes"
          min={0}
          height={150}
          group={`agent-${agentId}`}
        />
        <MetricPanel
          title="Persistent queue"
          description="Telemetry buffered on disk while the platform is slow or unreachable."
          queries={[
            { query: q.queue, name: "queued" },
            { query: q.queueMax, name: "limit" },
          ]}
          unit="bytes"
          min={0}
          area={false}
          colors={{ queued: "#FF9830", limit: "#F2495C" }}
          height={150}
          group={`agent-${agentId}`}
        />
        <MetricPanel
          title="Export rate"
          queries={[
            { query: q.batches, name: "batches/s" },
            { query: q.retries, name: "retries/s" },
          ]}
          unit="ops"
          min={0}
          colors={{ "batches/s": "#73BF69", "retries/s": "#F2495C" }}
          height={150}
          group={`agent-${agentId}`}
        />
      </div>

      <div className="grid gap-3 xl:grid-cols-3">
        <Panel title="Diagnosis" icon={Stethoscope} className="xl:col-span-1" description="Connectivity, freshness and collector checks run by the platform.">
          {!serverId ? (
            <p className="text-sm text-muted-foreground">Not linked to a server.</p>
          ) : diag.isLoading ? (
            <Skeleton className="h-40" />
          ) : diag.error ? (
            <ErrorBox error={diag.error} />
          ) : (
            <div className="space-y-2">
              <div className="mb-2 flex items-center gap-2 text-sm">
                Overall <StatusBadge status={diag.data?.status} />
              </div>
              {diag.data?.findings.map((f, i) => {
                const tone = toneOf(f.status);
                const Icon = tone === "success" ? CheckCircle2 : tone === "danger" ? CircleAlert : tone === "warning" ? ShieldAlert : CircleSlash;
                return (
                  <div key={i} className="flex gap-2.5 rounded-lg border border-border/60 bg-panel-2 px-3 py-2">
                    <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", tone === "success" ? "text-success" : tone === "danger" ? "text-danger" : tone === "warning" ? "text-warning" : "text-muted-foreground")} />
                    <div className="min-w-0">
                      <div className="text-xs font-medium">{f.check}</div>
                      <div className="text-xs text-muted-foreground">{f.message}</div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </Panel>
        <Panel
          title={`Collectors & discovery modules (${collectors.length})`}
          icon={Activity}
          className="xl:col-span-2"
          actions={failing ? <span className="text-xs text-danger">{failing} with failures</span> : <span className="text-xs text-success">all healthy</span>}
        >
          <CollectorTable collectors={collectors} />
        </Panel>
      </div>

      <Panel title={`Capability coverage (${a.capabilities?.length ?? 0})`} description="What this agent can observe on the host, and why not when it can't.">
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {(a.capabilities ?? [])
            .slice()
            .sort((x, y) => x.name.localeCompare(y.name))
            .map((c) => (
              <div key={c.name} className="flex items-start gap-2.5 rounded-lg border border-border/60 bg-panel-2 px-3 py-2">
                <StatusDot tone={toneOf(c.status)} className="mt-1.5" />
                <div className="min-w-0">
                  <div className="truncate font-mono text-xs">{c.name}</div>
                  <div className="text-[11px] text-muted-foreground">
                    {c.status.replace(/_/g, " ")}
                    {c.detail ? ` — ${c.detail}` : ""}
                  </div>
                </div>
              </div>
            ))}
        </div>
      </Panel>
    </div>
  );
}

function CollectorTable({ collectors }: { collectors: CollectorStatus[] }) {
  const cols: ColumnDef<CollectorStatus, unknown>[] = [
    { header: "Name", accessorKey: "name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Kind", accessorKey: "kind", cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue())}</span> },
    { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Every", accessorKey: "interval_seconds", cell: (c) => (c.getValue() ? `${c.getValue()}s` : "event") },
    { header: "Runs", accessorKey: "runs", cell: (c) => <span className="tabular-nums">{String(c.getValue())}</span> },
    { header: "Failures", accessorKey: "failures", cell: (c) => <span className={cn("tabular-nums", Number(c.getValue()) > 0 && "text-danger")}>{String(c.getValue())}</span> },
    { header: "Last success", accessorKey: "last_success", cell: (c) => <span className="text-xs text-muted-foreground">{timeAgo(c.getValue() as string)}</span> },
    { header: "Last error", accessorKey: "last_error", cell: (c) => <span className="line-clamp-2 max-w-xs text-xs text-danger/90">{String(c.getValue() ?? "")}</span> },
  ];
  return <DataTable data={collectors} columns={cols} pageSize={50} hideSearch initialSort={[{ id: "failures", desc: true }]} />;
}
