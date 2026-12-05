"use client";

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Box, Container, Database, Disc, HardDrive, Layers, Network, RotateCcw, Server, X } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { DashboardRow, PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { StatusBadge } from "@/components/infrastructure/status";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { MetricPanel, MetricStat, Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut, Meter, Sparkline } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Button, DefinitionList, EmptyState, ErrorBox, Skeleton, Tabs } from "@/components/ui";
import { lastByLabel, pointsByLabel } from "@/lib/metrics";
import { useTimeRange } from "@/lib/ui-state";
import { formatBytes, formatDuration, formatPercent, promEscape, timeAgo, titleCase } from "@/lib/utils";
import type { Page, Resource } from "@/types/api";

type Tab = "containers" | "compose" | "images" | "volumes" | "networks" | "engines";

const STATE_COLORS: Record<string, string> = { running: SEMANTIC.ok, exited: SEMANTIC.muted, paused: SEMANTIC.warn, restarting: SEMANTIC.warn, dead: SEMANTIC.crit, created: SEMANTIC.info, removed: "#3b4252" };

export function DockerView() {
  const { refreshMs, rateWindow } = useTimeRange();
  const refetch = refreshMs || false;
  const [tab, setTab] = useState<Tab>("containers");
  const [selected, setSelected] = useState<Resource>();
  const containers = useApi<Page<Resource>>("/docker/containers", { limit: 5000 }, { refetchInterval: refetch });
  const compose = useApi<Page<Resource>>("/docker/compose", { limit: 5000 }, { refetchInterval: refetch });
  const images = useApi<Page<Resource>>("/docker/images", { limit: 5000 });
  const volumes = useApi<Page<Resource>>("/docker/volumes", { limit: 5000 });
  const networks = useApi<Page<Resource>>("/docker/networks", { limit: 5000 });
  const engines = useApi<Page<Resource>>("/docker/engines", { limit: 500 });

  const list = useMemo(() => (containers.data?.items ?? []).filter((c) => c.state !== "removed"), [containers.data]);
  const byState: Record<string, number> = {};
  list.forEach((c) => (byState[c.state || "unknown"] = (byState[c.state || "unknown"] ?? 0) + 1));
  const running = byState.running ?? 0;
  const unhealthy = list.filter((c) => c.attributes?.["container.health"] === "unhealthy").length;
  const restarts = list.reduce((n, c) => n + Number(c.attributes?.["container.restart_count"] ?? 0), 0);
  const imageBytes = (images.data?.items ?? []).reduce((n, i) => n + Number(i.attributes?.["image.size_bytes"] ?? 0), 0);
  const noDocker = engines.data?.total === 0 && !engines.isLoading;

  const w = rateWindow;
  const q = {
    cpu: `topk(10, sum by (container_name) (container_cpu_utilization))`,
    mem: `topk(10, sum by (container_name) (container_memory_usage))`,
    rx: `topk(10, sum by (container_name) (rate(container_network_io{direction="receive"}[${w}])))`,
    tx: `topk(10, sum by (container_name) (rate(container_network_io{direction="transmit"}[${w}])))`,
    blk: `topk(10, sum by (container_name) (rate(container_blockio_io[${w}])))`,
    totalCpu: `sum(container_cpu_utilization)`,
    totalMem: `sum(container_memory_usage)`,
    totalNet: `sum(rate(container_network_io[${w}]))`,
  };

  return (
    <div>
      <PageHeader icon={Container} title="Docker" description="Containers, Compose projects, images, volumes and networks on every Docker host — with live resource usage." />
      {noDocker ? (
        <EmptyState title="No Docker host detected" icon={Container}>
          Agents report Docker automatically when the Engine socket is reachable (<code className="font-mono text-xs">/var/run/docker.sock</code>). Enable the <code className="font-mono text-xs">docker</code> capability profile on the agent.
        </EmptyState>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-8">
            <StatPanel title="Running" icon={Box} loading={containers.isLoading} value={running} unit="count" color={SEMANTIC.ok} sub={`of ${list.length} containers`} />
            <StatPanel title="Stopped" loading={containers.isLoading} value={list.length - running} unit="count" color={list.length - running ? SEMANTIC.warn : SEMANTIC.muted} sub="exited / created / paused" />
            <StatPanel title="Unhealthy" loading={containers.isLoading} value={unhealthy} unit="count" color={unhealthy ? SEMANTIC.crit : SEMANTIC.ok} sub="failing healthchecks" />
            <StatPanel title="Restarts" icon={RotateCcw} loading={containers.isLoading} value={restarts} unit="count" color={restarts ? SEMANTIC.warn : SEMANTIC.ok} sub="since container start" />
            <MetricStat title="Container CPU" query={q.totalCpu} unit="percent" color="#5794F2" sub="all containers" />
            <MetricStat title="Container memory" query={q.totalMem} unit="bytes" color="#B877D9" sub="all containers" />
            <StatPanel title="Images" icon={Layers} loading={images.isLoading} value={images.data?.total} unit="count" color={SEMANTIC.info} sub={formatBytes(imageBytes)} />
            <StatPanel title="Hosts" icon={Server} loading={engines.isLoading} value={engines.data?.total} unit="count" color={SEMANTIC.info} sub={`${volumes.data?.total ?? 0} volumes · ${networks.data?.total ?? 0} networks`} />
          </div>

          <DashboardRow title="Resource usage">
            <div className="grid gap-3 xl:grid-cols-3">
              <MetricPanel title="CPU by container" queries={[{ query: q.cpu, name: (l) => l.container_name ?? "?" }]} unit="percent" min={0} legend="table" group="docker" />
              <MetricPanel title="Memory by container" queries={[{ query: q.mem, name: (l) => l.container_name ?? "?" }]} unit="bytes" min={0} legend="table" group="docker" />
              <Panel title="Container states">
                <Donut data={Object.entries(byState).map(([k, v]) => ({ name: titleCase(k), value: v, color: STATE_COLORS[k] }))} unit="count" height={170} centerLabel="containers" />
              </Panel>
              <MetricPanel title="Network receive" queries={[{ query: q.rx, name: (l) => l.container_name ?? "?" }]} unit="bits" min={0} group="docker" />
              <MetricPanel title="Network transmit" queries={[{ query: q.tx, name: (l) => l.container_name ?? "?" }]} unit="bits" min={0} group="docker" />
              <MetricPanel title="Block I/O (read + write)" queries={[{ query: q.blk, name: (l) => l.container_name ?? "?" }]} unit="bytesRate" min={0} group="docker" />
            </div>
          </DashboardRow>

          <Tabs
            className="mt-6"
            value={tab}
            onChange={(t) => {
              setTab(t);
              setSelected(undefined);
            }}
            tabs={[
              { id: "containers", label: "Containers", count: list.length, icon: Box },
              { id: "compose", label: "Compose projects", count: compose.data?.total, icon: Layers },
              { id: "images", label: "Images", count: images.data?.total, icon: Disc },
              { id: "volumes", label: "Volumes", count: volumes.data?.total, icon: HardDrive },
              { id: "networks", label: "Networks", count: networks.data?.total, icon: Network },
              { id: "engines", label: "Docker hosts", count: engines.data?.total, icon: Server },
            ]}
          />
          <div className="mt-4 space-y-4">
            {tab === "containers" && <ContainerTable rows={list} loading={containers.isLoading} error={containers.error} onSelect={setSelected} />}
            {tab === "compose" && <ComposeGrid projects={compose.data?.items ?? []} containers={list} onSelect={setSelected} />}
            {tab === "images" && <ImagesTab rows={images.data?.items ?? []} />}
            {tab === "volumes" && <DataTable data={volumes.data?.items ?? []} columns={columns.volume} />}
            {tab === "networks" && <DataTable data={networks.data?.items ?? []} columns={columns.dockerNetwork} />}
            {tab === "engines" && <EnginesTab rows={engines.data?.items ?? []} />}
          </div>
        </>
      )}
      {selected && <ContainerDrawer container={selected} onClose={() => setSelected(undefined)} />}
    </div>
  );
}

function ContainerTable({ rows, loading, error, onSelect }: { rows: Resource[]; loading: boolean; error: unknown; onSelect: (r: Resource) => void }) {
  const cpu = useMetricQuery(`sum by (container_id) (container_cpu_utilization)`);
  const mem = useMetricQuery(`sum by (container_id) (container_memory_usage)`);
  const memPct = useMetricQuery(`max by (container_id) (container_memory_utilization)`);
  const cpuBy = lastByLabel(cpu.data?.series, "container_id");
  const cpuPts = pointsByLabel(cpu.data?.series, "container_id");
  const memBy = lastByLabel(mem.data?.series, "container_id");
  const memPctBy = lastByLabel(memPct.data?.series, "container_id");
  const cid = (r: Resource) => r.attributes?.["container.id"] ?? "";
  const cols: ColumnDef<Resource, unknown>[] = [
    {
      header: "Container",
      accessorKey: "name",
      cell: (c) => {
        const r = c.row.original;
        return (
          <div className="min-w-0">
            <div className="truncate font-medium">{r.name}</div>
            <div className="truncate font-mono text-[11px] text-muted-foreground">
              {cid(r).slice(0, 12)} · {r.attributes?.["container.image.name"]}
            </div>
          </div>
        );
      },
    },
    { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Health", accessorFn: (r) => r.attributes?.["container.health"] ?? "", cell: (c) => <StatusBadge status={String(c.getValue()) || undefined} /> },
    { header: "CPU", accessorFn: (r) => cpuBy[cid(r)] ?? -1, cell: (c) => <span className="tabular-nums">{c.row.original.state === "running" ? formatPercent(cpuBy[cid(c.row.original)]) : "—"}</span> },
    { header: "CPU trend", id: "spark", enableSorting: false, cell: (c) => <Sparkline points={cpuPts[cid(c.row.original)]} width={90} height={22} color="#5794F2" /> },
    {
      header: "Memory",
      accessorFn: (r) => memBy[cid(r)] ?? -1,
      cell: (c) => {
        const id = cid(c.row.original);
        return (
          <div className="w-36">
            <div className="text-xs tabular-nums">{formatBytes(memBy[id])}</div>
            {memPctBy[id] !== undefined && <Meter value={memPctBy[id]} showLabel={false} className="mt-1" />}
          </div>
        );
      },
    },
    { header: "Restarts", accessorFn: (r) => Number(r.attributes?.["container.restart_count"] ?? 0), cell: (c) => <span className={Number(c.getValue()) > 0 ? "text-warning tabular-nums" : "tabular-nums"}>{String(c.getValue())}</span> },
    { header: "Compose", accessorFn: (r) => [r.attributes?.["compose.project"], r.attributes?.["compose.service"]].filter(Boolean).join("/"), cell: (c) => <span className="text-xs">{String(c.getValue()) || "—"}</span> },
    { header: "Started", accessorFn: (r) => r.attributes?.["container.started_at"] ?? "", cell: (c) => <span className="text-xs text-muted-foreground">{c.getValue() ? timeAgo(String(c.getValue())) : "—"}</span> },
  ];
  if (error) return <ErrorBox error={error} />;
  if (loading) return <Skeleton className="h-64" />;
  return <DataTable data={rows} columns={cols} onRowClick={onSelect} searchPlaceholder="Filter by name, image, compose project…" pageSize={50} initialSort={[{ id: "state", desc: true }]} />;
}

function ComposeGrid({ projects, containers, onSelect }: { projects: Resource[]; containers: Resource[]; onSelect: (r: Resource) => void }) {
  if (!projects.length) return <EmptyState title="No Compose projects" icon={Layers}>Projects are detected from the <code className="font-mono text-xs">com.docker.compose.project</code> label.</EmptyState>;
  return (
    <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
      {projects.map((p) => {
        const members = containers.filter((c) => c.attributes?.["compose.project"] === p.name && c.host_id === p.host_id);
        const up = members.filter((c) => c.state === "running").length;
        return (
          <Panel
            key={p.id}
            title={p.name}
            icon={Layers}
            actions={<StatusBadge status={up === members.length && members.length ? "running" : up ? "degraded" : p.state || "stopped"} />}
          >
            <div className="mb-3 text-xs text-muted-foreground">
              {up}/{members.length} running · {p.attributes?.["compose.services"] ?? "?"} services
              {p.attributes?.["compose.working_dir"] && <span className="mt-0.5 block truncate font-mono">{p.attributes["compose.working_dir"]}</span>}
            </div>
            <div className="space-y-1.5">
              {members.map((c) => (
                <button key={c.id} onClick={() => onSelect(c)} className="flex w-full items-center gap-2 rounded-md border border-border/60 bg-panel-2 px-2.5 py-1.5 text-left text-xs hover:border-border-strong">
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${c.state === "running" ? "bg-success" : "bg-muted-foreground"}`} />
                  <span className="font-medium">{c.attributes?.["compose.service"] ?? c.name}</span>
                  <span className="ml-auto truncate text-muted-foreground">{c.attributes?.["container.image.name"]}</span>
                </button>
              ))}
            </div>
          </Panel>
        );
      })}
    </div>
  );
}

function ImagesTab({ rows }: { rows: Resource[] }) {
  const items = rows
    .map((r) => ({ name: r.attributes?.["image.tags"] || r.name, value: Number(r.attributes?.["image.size_bytes"] ?? 0), sub: `${r.attributes?.["image.containers"] ?? 0} containers` }))
    .sort((a, b) => b.value - a.value);
  return (
    <div className="grid gap-3 xl:grid-cols-3">
      <Panel title="Largest images" className="xl:col-span-1">
        <BarGauge items={items.slice(0, 10)} unit="bytes" color="#B877D9" />
      </Panel>
      <div className="xl:col-span-2">
        <DataTable data={rows} columns={columns.image} searchPlaceholder="Filter images…" />
      </div>
    </div>
  );
}

function EnginesTab({ rows }: { rows: Resource[] }) {
  if (!rows.length) return <EmptyState title="No Docker hosts" />;
  return (
    <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
      {rows.map((r) => {
        const a = r.attributes ?? {};
        return (
          <Panel key={r.id} title={`Docker ${a["docker.version"] ?? ""}`} icon={Database} actions={<StatusBadge status={r.state || "running"} />}>
            <DefinitionList
              columns={2}
              items={[
                ["Containers", a["docker.containers"]],
                ["Images", a["docker.images"]],
                ["Storage driver", a["docker.storage_driver"]],
                ["Logging driver", a["docker.logging_driver"]],
                ["Cgroup", `${a["docker.cgroup_driver"] ?? "?"} v${a["docker.cgroup_version"] ?? "?"}`],
                ["Kernel", a["docker.kernel"]],
                ["API", a["docker.api_version"]],
                ["Swarm", a["docker.swarm"]],
              ]}
            />
            <div className="mt-3 truncate font-mono text-[11px] text-muted-foreground">host {r.host_id}</div>
          </Panel>
        );
      })}
    </div>
  );
}

function ContainerDrawer({ container: c, onClose }: { container: Resource; onClose: () => void }) {
  const { rateWindow: w } = useTimeRange();
  const id = promEscape(c.attributes?.["container.id"] ?? "");
  const sel = `{container_id="${id}"}`;
  const a = c.attributes ?? {};
  const g = `ctr-${id.slice(0, 12)}`;
  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div className="absolute inset-0 bg-black/50 backdrop-blur-[2px]" onClick={onClose} />
      <div className="relative flex h-full w-full max-w-5xl flex-col overflow-y-auto border-l bg-background shadow-2xl">
        <div className="sticky top-0 z-10 flex items-center gap-3 border-b bg-background/90 px-5 py-3 backdrop-blur">
          <div className="flex h-9 w-9 items-center justify-center rounded-lg border bg-panel">
            <Box className="h-4 w-4 text-primary" />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className="truncate font-semibold">{c.name}</span>
              <StatusBadge status={c.state} />
            </div>
            <div className="truncate text-xs text-muted-foreground">{a["container.image.name"]}</div>
          </div>
          <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close">
            <X className="h-4 w-4" />
          </Button>
        </div>
        <div className="space-y-3 p-5">
          <Panel>
            <DefinitionList
              columns={4}
              items={[
                ["Container ID", <span key="id" className="font-mono text-xs">{(a["container.id"] ?? "").slice(0, 12)}</span>],
                ["Started", a["container.started_at"] ? timeAgo(a["container.started_at"]) : "—"],
                ["Restarts", a["container.restart_count"] ?? "0"],
                ["Restart policy", a["container.restart_policy"]],
                ["Compose", [a["compose.project"], a["compose.service"]].filter(Boolean).join(" / ") || "—"],
                ["Networks", a["container.networks"]],
                ["Ports", a["container.ports"] || "—"],
                ["Log driver", a["container.log_driver"]],
              ]}
            />
          </Panel>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <MetricStat title="CPU" query={`sum(container_cpu_utilization${sel})`} unit="percent" thresholds={{ warn: 0.75, crit: 0.9 }} />
            <MetricStat title="Memory" query={`sum(container_memory_usage${sel})`} unit="bytes" color="#B877D9" />
            <MetricStat title="Memory of limit" query={`max(container_memory_utilization${sel})`} unit="percent" thresholds={{ warn: 0.8, crit: 0.95 }} sparkMax={1} />
            <MetricStat title="Processes" query={`max(container_pids_count${sel})`} unit="count" color="#5AC8C8" />
          </div>
          <div className="grid gap-3 lg:grid-cols-2">
            <MetricPanel title="CPU" queries={[{ query: `sum(container_cpu_utilization${sel})`, name: "cpu" }]} unit="percent" min={0} height={170} group={g} />
            <MetricPanel
              title="Memory"
              queries={[
                { query: `sum(container_memory_usage${sel})`, name: "usage" },
                { query: `max(container_memory_limit${sel})`, name: "limit" },
              ]}
              unit="bytes"
              min={0}
              area={false}
              colors={{ usage: "#B877D9", limit: "#F2495C" }}
              height={170}
              group={g}
            />
            <MetricPanel
              title="Network"
              queries={[
                { query: `sum(rate(container_network_io{container_id="${id}",direction="receive"}[${w}]))`, name: "receive" },
                { query: `sum(rate(container_network_io{container_id="${id}",direction="transmit"}[${w}]))`, name: "transmit" },
              ]}
              unit="bits"
              min={0}
              colors={{ receive: "#73BF69", transmit: "#5794F2" }}
              height={170}
              group={g}
            />
            <MetricPanel
              title="Block I/O"
              queries={[{ query: `sum by (direction) (rate(container_blockio_io${sel}[${w}]))`, name: (l) => l.direction ?? "io" }]}
              unit="bytesRate"
              min={0}
              colors={{ read: "#5AC8C8", write: "#FF9830" }}
              height={170}
              group={g}
            />
          </div>
          <Panel title="Logs" description="stdout / stderr of this container.">
            <LogViewer filter={{ container: c.name, source: "docker" }} height={380} />
          </Panel>
          <div className="text-right text-[11px] text-muted-foreground">
            uptime {formatDuration(a["container.started_at"] ? (Date.now() - new Date(a["container.started_at"]).getTime()) / 1000 : undefined)} · first seen {timeAgo(c.first_seen)}
          </div>
        </div>
      </div>
    </div>
  );
}
