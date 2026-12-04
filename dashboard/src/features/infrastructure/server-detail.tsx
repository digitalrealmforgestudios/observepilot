"use client";

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { StatusBadge } from "@/components/infrastructure/status";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { TimeRange } from "@/components/filters/time-range";
import { Card, CardContent, CardHeader, CardTitle, ErrorBox, Skeleton, Tabs } from "@/components/ui";
import { formatBytes, formatPercent, timeAgo } from "@/lib/utils";
import type { Agent, Alert, Diagnosis, MetricSeries, Page, Resource, Server } from "@/types/api";

type Tab = "overview" | "processes" | "services" | "ports" | "disks" | "network" | "apps" | "docker" | "kubernetes" | "logs" | "alerts" | "agent";

export function ServerDetail({ id }: { id: string }) {
  const [tab, setTab] = useState<Tab>("overview");
  const [range, setRange] = useState("1h");
  const srv = useApi<Server>(`/servers/${id}`, {}, { refetchInterval: 30_000 });
  const res = useApi<Page<Resource>>(`/servers/${id}/resources`, { limit: 5000 }, { refetchInterval: 60_000 });
  const byType = useMemo(() => {
    const m: Record<string, Resource[]> = {};
    for (const r of res.data?.items ?? []) (m[r.type] ??= []).push(r);
    return m;
  }, [res.data]);
  const s = srv.data;
  const count = (...t: string[]) => t.reduce((n, x) => n + (byType[x]?.length ?? 0), 0);

  const tabs: { id: Tab; label: string; count?: number }[] = [
    { id: "overview", label: "Overview" },
    { id: "processes", label: "Processes", count: count("process") },
    { id: "services", label: "Services", count: count("system_service") },
    { id: "ports", label: "Ports", count: count("listening_port") },
    { id: "disks", label: "Disks", count: count("filesystem", "disk") },
    { id: "network", label: "Network", count: count("network_interface") },
    { id: "apps", label: "Runtimes & apps", count: count("container_runtime", "application_service") },
    { id: "docker", label: "Docker", count: count("container") },
    { id: "kubernetes", label: "Kubernetes", count: count("k8s_pod", "k8s_node") },
    { id: "logs", label: "Logs" },
    { id: "alerts", label: "Alerts" },
    { id: "agent", label: "Agent" },
  ];

  return (
    <div>
      <PageHeader
        title={s?.name ?? "Server"}
        description={s ? `${s.platform} · ${s.arch} · host ${s.host_id}` : undefined}
        actions={
          <>
            {s && <StatusBadge status={s.status} />}
            <TimeRange value={range} onChange={setRange} />
          </>
        }
      />
      {srv.error && <ErrorBox error={srv.error} />}
      <Tabs tabs={tabs} value={tab} onChange={setTab} />
      <div className="mt-4">
        {tab === "overview" && s && <HostMetrics id={id} range={range} server={s} />}
        {tab === "processes" && <DataTable data={byType.process ?? []} columns={columns.process} />}
        {tab === "services" && <DataTable data={byType.system_service ?? []} columns={columns.service} />}
        {tab === "ports" && <DataTable data={byType.listening_port ?? []} columns={columns.port} />}
        {tab === "disks" && <DataTable data={[...(byType.filesystem ?? []), ...(byType.disk ?? [])]} columns={columns.disk} />}
        {tab === "network" && <DataTable data={byType.network_interface ?? []} columns={columns.network} />}
        {tab === "apps" && <DataTable data={[...(byType.container_runtime ?? []), ...(byType.application_service ?? [])]} columns={columns.app} />}
        {tab === "docker" && (
          <div className="space-y-6">
            <DataTable data={byType.container ?? []} columns={columns.container} searchPlaceholder="Filter containers…" />
            <h3 className="font-semibold">Compose projects</h3>
            <DataTable data={byType.compose_project ?? []} columns={columns.compose} />
          </div>
        )}
        {tab === "kubernetes" && <DataTable data={[...(byType.k8s_node ?? []), ...(byType.k8s_pod ?? [])]} columns={columns.k8sPod} />}
        {tab === "logs" && s && <LogViewer filter={{ server: s.hostname }} />}
        {tab === "alerts" && s && <ServerAlerts hostname={s.hostname} />}
        {tab === "agent" && s?.agent_id && <AgentPanel agentId={s.agent_id} serverId={id} />}
      </div>
    </div>
  );
}

const CHARTS: { key: string; title: string; fmt: (v: number) => string }[] = [
  { key: "cpu", title: "CPU utilization", fmt: formatPercent },
  { key: "memory", title: "Memory utilization", fmt: formatPercent },
  { key: "disk", title: "Disk utilization by mountpoint", fmt: formatPercent },
  { key: "load1", title: "Load average (1m)", fmt: (v) => v.toFixed(2) },
  { key: "network_rx", title: "Network receive", fmt: (v) => formatBytes(v, "/s") },
  { key: "network_tx", title: "Network transmit", fmt: (v) => formatBytes(v, "/s") },
  { key: "disk_read", title: "Disk read", fmt: (v) => formatBytes(v, "/s") },
  { key: "disk_write", title: "Disk write", fmt: (v) => formatBytes(v, "/s") },
  { key: "containers_cpu", title: "Container CPU", fmt: formatPercent },
  { key: "containers_mem", title: "Container memory", fmt: (v) => formatBytes(v) },
];

function HostMetrics({ id, range, server }: { id: string; range: string; server: Server }) {
  const m = useApi<Record<string, MetricSeries[]>>(`/servers/${id}/metrics`, { period: range }, { refetchInterval: 30_000, retry: false });
  return (
    <div className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {Object.entries({ Hostname: server.hostname, OS: server.os, Platform: server.platform, Arch: server.arch, Agent: server.agent_version ?? "—", Heartbeat: timeAgo(server.last_heartbeat) }).map(([k, v]) => (
          <Card key={k}>
            <CardContent className="p-3">
              <div className="text-xs text-muted-foreground">{k}</div>
              <div className="truncate text-sm font-medium">{v}</div>
            </CardContent>
          </Card>
        ))}
      </div>
      {m.error && <ErrorBox error={m.error} />}
      {m.isLoading && <Skeleton className="h-64" />}
      {m.data && (
        <div className="grid gap-4 lg:grid-cols-2">
          {CHARTS.map((c) => (
            <Card key={c.key}>
              <CardHeader>
                <CardTitle>{c.title}</CardTitle>
              </CardHeader>
              <CardContent className="p-2">
                <TimeSeriesChart series={m.data[c.key] ?? []} format={c.fmt} height={200} />
              </CardContent>
            </Card>
          ))}
        </div>
      )}
    </div>
  );
}

function ServerAlerts({ hostname }: { hostname: string }) {
  const q = useApi<Alert[]>("/alerts", { state: "all" });
  const items = (q.data ?? []).filter((a) => a.labels.host_name === hostname || a.labels.hostname === hostname);
  const cols: ColumnDef<Alert, unknown>[] = [
    { header: "Rule", accessorKey: "rule_name" },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Value", accessorKey: "value", cell: (c) => Number(c.getValue()).toPrecision(4) },
    { header: "Since", accessorKey: "starts_at", cell: (c) => timeAgo(String(c.getValue())) },
  ];
  return <DataTable data={items} columns={cols} />;
}

export function AgentPanel({ agentId, serverId }: { agentId: string; serverId?: string }) {
  const ag = useApi<Agent>(`/agents/${agentId}`, {}, { refetchInterval: 15_000 });
  const diag = useApi<Diagnosis>(serverId ? `/diagnose/server/${serverId}` : null);
  const a = ag.data;
  if (ag.error) return <ErrorBox error={ag.error} />;
  if (!a) return <Skeleton className="h-48" />;
  const st = a.stats;
  return (
    <div className="space-y-4">
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {[
          ["Status", <StatusBadge key="s" status={a.status} />],
          ["Version", a.version],
          ["Mode", a.mode],
          ["Config", `v${a.applied_config_version} / v${a.config_version}`],
          ["Queue", st ? `${st.queue_items} items · ${formatBytes(st.queue_bytes)}` : "—"],
          ["Dropped", st?.dropped ?? "—"],
          ["Agent CPU", st ? `${st.cpu_percent.toFixed(1)}%` : "—"],
          ["Agent memory", st ? formatBytes(st.memory_rss_bytes) : "—"],
          ["Exported batches", st?.exported ?? "—"],
          ["Last export", timeAgo(st?.last_export)],
          ["Heartbeat", timeAgo(a.last_heartbeat)],
          ["Credential expires", a.credential_expires_at ? new Date(a.credential_expires_at).toLocaleDateString() : "—"],
        ].map(([k, v]) => (
          <Card key={String(k)}>
            <CardContent className="p-3">
              <div className="text-xs text-muted-foreground">{k}</div>
              <div className="text-sm font-medium">{v}</div>
            </CardContent>
          </Card>
        ))}
      </div>
      {diag.data && (
        <Card>
          <CardHeader>
            <CardTitle>Diagnosis</CardTitle>
            <StatusBadge status={diag.data.status} />
          </CardHeader>
          <CardContent className="space-y-1 text-sm">
            {diag.data.findings.map((f, i) => (
              <div key={i} className="flex gap-3">
                <StatusBadge status={f.status} /> <span className="font-medium">{f.check}</span> <span className="text-muted-foreground">{f.message}</span>
              </div>
            ))}
          </CardContent>
        </Card>
      )}
      <Card>
        <CardHeader>
          <CardTitle>Collectors &amp; discovery modules</CardTitle>
        </CardHeader>
        <CardContent>
          <DataTable
            data={a.collectors ?? []}
            pageSize={50}
            columns={[
              { header: "Kind", accessorKey: "kind" },
              { header: "Name", accessorKey: "name" },
              { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
              { header: "Last success", accessorKey: "last_success", cell: (c) => timeAgo(c.getValue() as string) },
              { header: "Failures", accessorKey: "failures" },
              { header: "Last error", accessorKey: "last_error", cell: (c) => <span className="text-xs text-danger">{String(c.getValue() ?? "")}</span> },
            ]}
          />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Capability coverage</CardTitle>
        </CardHeader>
        <CardContent>
          <DataTable
            data={a.capabilities ?? []}
            pageSize={50}
            columns={[
              { header: "Capability", accessorKey: "name" },
              { header: "Status", accessorKey: "status", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
              { header: "Detail", accessorKey: "detail" },
            ]}
          />
        </CardContent>
      </Card>
    </div>
  );
}
