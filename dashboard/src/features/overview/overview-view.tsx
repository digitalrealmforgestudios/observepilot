"use client";

import Link from "next/link";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { StatCard, UsageBar } from "@/components/infrastructure/stat-card";
import { StatusBadge } from "@/components/infrastructure/status";
import { Card, CardContent, CardHeader, CardTitle, ErrorBox, Skeleton } from "@/components/ui";
import { formatPercent, labelsToString, timeAgo } from "@/lib/utils";
import type { Overview, Page, Server } from "@/types/api";

interface TopRow {
  labels: Record<string, string>;
  value: number;
}

export function OverviewView() {
  const ov = useApi<Overview>("/overview", {}, { refetchInterval: 30_000 });
  const servers = useApi<Page<Server>>("/servers", { limit: 8 }, { refetchInterval: 30_000 });
  const topCPU = useApi<TopRow[]>("/metrics/top", { kind: "host", metric: "cpu", limit: 5 }, { retry: false });
  const topMem = useApi<TopRow[]>("/metrics/top", { kind: "container", metric: "memory", limit: 5 }, { retry: false });
  const o = ov.data;

  return (
    <div>
      <PageHeader title="Overview" description="Global infrastructure summary across all monitored servers." />
      {ov.error && <ErrorBox error={ov.error} />}
      {!o ? (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4">{Array.from({ length: 8 }).map((_, i) => <Skeleton key={i} className="h-24" />)}</div>
      ) : (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-5">
          <StatCard label="Servers" value={o.total_servers} hint={`${o.online_servers} online · ${o.offline_servers} offline`} />
          <StatCard label="Offline" value={o.offline_servers} tone={o.offline_servers ? "danger" : "success"} />
          <StatCard label="Active alerts" value={o.active_alerts} tone={o.active_alerts ? "danger" : "success"} />
          <StatCard label="Containers" value={o.container_count} hint={`${o.running_containers} running`} />
          <StatCard label="Kubernetes clusters" value={o.kubernetes_clusters} />
          <StatCard label="CPU (avg)" value={formatPercent(o.cpu_utilization)} />
          <StatCard label="Memory (avg)" value={formatPercent(o.memory_utilization)} />
          <StatCard label="Disk (avg max)" value={formatPercent(o.disk_utilization)} />
          <StatCard label="System services" value={o.resource_counts?.system_service ?? 0} />
          <StatCard label="Processes" value={o.resource_counts?.process ?? 0} />
        </div>
      )}

      <div className="mt-6 grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Servers</CardTitle>
            <Link href="/infrastructure" className="text-xs text-primary">
              View all
            </Link>
          </CardHeader>
          <CardContent className="space-y-2">
            {servers.data?.items.map((s) => (
              <Link key={s.id} href={`/infrastructure/${s.id}`} className="flex items-center justify-between rounded-md px-2 py-1.5 hover:bg-muted">
                <span className="font-medium">{s.name}</span>
                <span className="flex items-center gap-3 text-xs text-muted-foreground">
                  {s.platform} · {timeAgo(s.last_heartbeat)} <StatusBadge status={s.status} />
                </span>
              </Link>
            ))}
            {servers.data?.items.length === 0 && <p className="text-sm text-muted-foreground">No servers yet — install an agent from the Agents page.</p>}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Recent incidents</CardTitle>
            <Link href="/alerts" className="text-xs text-primary">
              Alerts
            </Link>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {(o?.recent_incidents ?? []).map((e) => (
              <div key={e.id} className="flex items-start justify-between gap-2">
                <div>
                  <div className="font-medium">{e.rule_name}</div>
                  <div className="text-xs text-muted-foreground">{labelsToString(e.labels)}</div>
                </div>
                <div className="flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
                  {timeAgo(e.created_at)} <StatusBadge status={e.state} />
                </div>
              </div>
            ))}
            {o && !o.recent_incidents?.length && <p className="text-muted-foreground">No incidents.</p>}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Top hosts by CPU</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {topCPU.error && <p className="text-muted-foreground">Metrics storage unavailable.</p>}
            {topCPU.data?.map((r) => (
              <div key={r.labels.host_id} className="flex items-center justify-between">
                <span>{r.labels.host_name}</span>
                <UsageBar value={r.value} />
              </div>
            ))}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Top containers by memory</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {topMem.error && <p className="text-muted-foreground">Metrics storage unavailable.</p>}
            {topMem.data?.map((r, i) => (
              <div key={i} className="flex items-center justify-between">
                <span>
                  {r.labels.container_name} <span className="text-xs text-muted-foreground">@ {r.labels.host_name}</span>
                </span>
                <span className="tabular-nums">{(r.value / 1048576).toFixed(0)} MiB</span>
              </div>
            ))}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
