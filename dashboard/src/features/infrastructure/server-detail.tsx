"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import {
  ArrowLeft,
  ArrowLeftRight,
  Braces,
  FileCode2,
  KeyRound,
  Shield,
  Bell,
  Bot,
  Box,
  Boxes,
  Cpu,
  Disc3,
  HardDrive,
  LayoutDashboard,
  ListTree,
  MemoryStick,
  Network,
  Plug,
  ScrollText,
  Settings2,
  ShipWheel,
  ShieldCheck,
} from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { StatusBadge } from "@/components/infrastructure/status";
import { OsIcon } from "@/components/infrastructure/os-icon";
import { MetricPanel, MetricStat, Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Badge, DefinitionList, EmptyState, ErrorBox, Skeleton, Tabs } from "@/components/ui";
import { ServerSecurity } from "@/features/security/security-view";
import { AgentPanel } from "@/features/agents/agent-panel";
import { FilesystemPanel, HostDashboard, TopList } from "./host-dashboard";
import { ServerLogs } from "./server-logs";
import { NetworkConnections } from "./network-connections";
import { FirewallPanel, firewallVerdict } from "./firewall-panel";
import { ContainerDrawer } from "@/components/docker/container-drawer";
import { K8sExplorer } from "@/features/kubernetes/k8s-explorer";
import { useServerTask } from "@/lib/api/tasks";
import { hostQueries, lastValue } from "@/lib/metrics";
import { useTimeRange } from "@/lib/ui-state";
import { formatBytes, formatDuration, labelsToString, timeAgo, titleCase } from "@/lib/utils";
import type { Alert, FirewallStatus, Page, Resource, Server } from "@/types/api";

export { AgentPanel };

type Tab = "overview" | "processes" | "services" | "ports" | "disks" | "network" | "apps" | "docker" | "kubernetes" | "logs" | "alerts" | "security" | "agent";

const T = { warn: 0.75, crit: 0.9 };

export function ServerDetail({ id }: { id: string }) {
  const [tab, setTab] = useState<Tab>("overview");
  useEffect(() => {
    const t = new URLSearchParams(window.location.search).get("tab");
    if (t) setTab(t as Tab);
  }, []);
  const { refreshMs } = useTimeRange();
  const srv = useApi<Server>(`/servers/${id}`, {}, { refetchInterval: refreshMs || false });
  const res = useApi<Page<Resource>>(`/servers/${id}/resources`, { limit: 5000 }, { refetchInterval: 60_000 });
  const byType = useMemo(() => {
    const m: Record<string, Resource[]> = {};
    for (const r of res.data?.items ?? []) (m[r.type] ??= []).push(r);
    return m;
  }, [res.data]);
  const s = srv.data;
  const count = (...t: string[]) => t.reduce((n, x) => n + (byType[x]?.length ?? 0), 0);

  const tabs: { id: Tab; label: string; count?: number; icon: React.ComponentType<{ className?: string }> }[] = [
    { id: "overview", label: "Dashboard", icon: LayoutDashboard },
    { id: "processes", label: "Processes", count: count("process"), icon: ListTree },
    { id: "services", label: "Services", count: count("system_service"), icon: Settings2 },
    { id: "ports", label: "Ports", count: count("listening_port"), icon: Plug },
    { id: "disks", label: "Disks", count: count("filesystem", "disk"), icon: HardDrive },
    { id: "network", label: "Network", count: count("network_interface"), icon: Network },
    { id: "apps", label: "Runtimes & apps", count: count("container_runtime", "application_service"), icon: Boxes },
    { id: "docker", label: "Docker", count: count("container"), icon: Box },
    { id: "kubernetes", label: "Kubernetes", count: count("k8s_pod", "k8s_node"), icon: ShipWheel },
    { id: "logs", label: "Logs", icon: ScrollText },
    { id: "alerts", label: "Alerts", icon: Bell },
    { id: "security", label: "Security", icon: ShieldCheck },
    { id: "agent", label: "Agent", icon: Bot },
  ];

  if (srv.error) return <ErrorBox error={srv.error} />;

  return (
    <div>
      <Link href="/infrastructure" className="mb-3 inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground">
        <ArrowLeft className="h-3.5 w-3.5" /> All servers
      </Link>
      {!s ? <Skeleton className="h-36" /> : <ServerHero server={s} resources={res.data?.items.length} />}
      {s && <KeyStats hostId={s.host_id} containers={count("container")} />}

      <Tabs tabs={tabs} value={tab} onChange={setTab} className="mt-5" />
      <div className="mt-4">
        {tab === "overview" && s && <HostDashboard hostId={s.host_id} hasContainers={count("container") > 0} hasServices={count("system_service") > 0} />}
        {tab === "processes" && s && <ProcessesTab hostId={s.host_id} rows={byType.process ?? []} />}
        {tab === "services" && <ServicesTab rows={byType.system_service ?? []} />}
        {tab === "ports" && s && <PortsSection server={s} rows={byType.listening_port ?? []} />}
        {tab === "disks" && s && <DisksTab hostId={s.host_id} rows={[...(byType.filesystem ?? []), ...(byType.disk ?? [])]} />}
        {tab === "network" && s && <NetworkSection server={s} rows={byType.network_interface ?? []} />}
        {tab === "apps" && <AppsTab rows={[...(byType.container_runtime ?? []), ...(byType.application_service ?? [])]} />}
        {tab === "docker" && s && <DockerSection server={s} byType={byType} />}
        {tab === "kubernetes" && s && <KubernetesSection server={s} byType={byType} />}
        {tab === "logs" && s && <ServerLogs server={s} resources={res.data?.items ?? []} />}
        {tab === "alerts" && s && <ServerAlerts hostname={s.hostname} />}
        {tab === "security" && <ServerSecurity serverId={id} />}
        {tab === "agent" && (s?.agent_id ? <AgentPanel agentId={s.agent_id} serverId={id} /> : <EmptyState title="No agent linked to this server" />)}
      </div>
    </div>
  );
}

function ServerHero({ server: s, resources }: { server: Server; resources?: number }) {
  const online = s.status === "online";
  const labels = Object.entries(s.labels ?? {});
  return (
    <div className="panel relative overflow-hidden p-5">
      <div
        className="pointer-events-none absolute -right-24 -top-24 h-64 w-64 rounded-full opacity-25 blur-3xl"
        style={{ background: online ? "radial-gradient(circle, #5794F2, transparent 70%)" : "radial-gradient(circle, #F2495C, transparent 70%)" }}
      />
      <div className="relative flex flex-wrap items-start gap-4">
        <div className="flex h-14 w-14 shrink-0 items-center justify-center rounded-2xl border border-border bg-gradient-to-br from-primary/20 to-accent/10">
          <OsIcon os={s.os} platform={s.platform} className="h-7 w-7" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="truncate text-2xl font-semibold tracking-tight">{s.name}</h1>
            <StatusBadge status={s.status} />
            {s.agent_version && <Badge tone="info">agent {s.agent_version}</Badge>}
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            {s.hostname} · {s.platform || s.os} · {s.arch}
          </p>
          {labels.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1.5">
              {labels.map(([k, v]) => (
                <span key={k} className="rounded-md border border-border bg-panel-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                  {k}={v}
                </span>
              ))}
            </div>
          )}
        </div>
      </div>
      <DefinitionList
        className="relative mt-5 border-t pt-4"
        columns={4}
        items={[
          ["Last heartbeat", <span key="h" className={online ? "" : "text-danger"}>{timeAgo(s.last_heartbeat)}</span>],
          ["Operating system", `${s.os}`],
          ["Registered", new Date(s.created_at).toLocaleDateString()],
          ["Discovered resources", resources ?? "—"],
          ["Server ID", <span key="id" className="font-mono text-xs">{s.id}</span>],
          ["Host ID", <span key="host" className="font-mono text-xs">{s.host_id}</span>],
          ["Agent ID", <span key="agent" className="font-mono text-xs">{s.agent_id ?? "—"}</span>],
          ["Project", <span key="p" className="font-mono text-xs">{s.project_id}</span>],
        ]}
      />
    </div>
  );
}

function KeyStats({ hostId, containers }: { hostId: string; containers: number }) {
  const { rateWindow } = useTimeRange();
  const q = useMemo(() => hostQueries(hostId, rateWindow), [hostId, rateWindow]);
  const cores = useMetricQuery(q.cpuCount);
  const memTotal = useMetricQuery(q.memLimit);
  const uptime = useMetricQuery(q.uptime);
  return (
    <div className="mt-3 grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-8">
      <MetricStat title="CPU" icon={Cpu} query={q.cpuBusy} unit="percent" thresholds={T} sparkMax={1} sub={`${lastValue(cores.data?.series) ?? "?"} cores`} />
      <MetricStat title="Memory" icon={MemoryStick} query={q.memUtil} unit="percent" thresholds={T} sparkMax={1} sub={`of ${formatBytes(lastValue(memTotal.data?.series))}`} />
      <MetricStat title="Swap" query={q.swapUtil} unit="percent" thresholds={{ warn: 0.5, crit: 0.8 }} sparkMax={1} sub="paging used" />
      <MetricStat title="Fullest disk" icon={Disc3} query={`max(${q.fsUtil})`} unit="percent" thresholds={{ warn: 0.8, crit: 0.9 }} sparkMax={1} sub="max mountpoint" />
      <MetricStat title="Network in" query={q.netTotalRx} unit="bits" color="#73BF69" sub="receive" />
      <MetricStat title="Network out" query={q.netTotalTx} unit="bits" color="#5794F2" sub="transmit" />
      <MetricStat title="TCP established" query={q.tcpEstablished} unit="count" color="#B877D9" sub="open connections" />
      <StatPanel title="Uptime" display={formatDuration(lastValue(uptime.data?.series))} color={SEMANTIC.info} sub={containers ? `${containers} containers` : "since boot"} />
    </div>
  );
}

function ResourceTab({ rows, cols, empty = "No data", search }: { rows?: Resource[]; cols: ColumnDef<Resource, unknown>[]; empty?: string; search?: string }) {
  if (!rows?.length) return <EmptyState title={empty} />;
  return <DataTable data={rows} columns={cols} searchPlaceholder={search ?? "Filter…"} pageSize={50} />;
}

function useHostQ(hostId: string) {
  const { rateWindow } = useTimeRange();
  return useMemo(() => hostQueries(hostId, rateWindow), [hostId, rateWindow]);
}

function countBy(rows: Resource[], get: (r: Resource) => string): Record<string, number> {
  const m: Record<string, number> = {};
  rows.forEach((r) => {
    const k = get(r) || "unknown";
    m[k] = (m[k] ?? 0) + 1;
  });
  return m;
}

function ProcessesTab({ hostId, rows }: { hostId: string; rows: Resource[] }) {
  const q = useHostQ(hostId);
  const owners = countBy(rows, (r) => r.attributes?.["process.owner"] ?? "");
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-3">
        <TopList title="Top processes by CPU" query={q.topProcCpu} label="process_executable_name" unit="percent" />
        <TopList title="Top processes by memory" query={q.topProcMem} label="process_executable_name" unit="bytes" />
        <Panel title="Processes by user">
          <Donut data={Object.entries(owners).map(([name, value]) => ({ name, value }))} unit="count" height={150} centerLabel="processes" />
        </Panel>
      </div>
      <ResourceTab rows={rows} cols={columns.process} empty="No processes reported (process collector disabled?)" search="Filter by name, user, executable…" />
    </div>
  );
}

function PortsSection({ server, rows }: { server: Server; rows: Resource[] }) {
  const [sub, setSub] = useState<"active" | "firewall">("active");
  const fw = useServerTask<FirewallStatus>(server.id, "firewall.status");
  return (
    <div className="space-y-3">
      <Tabs
        value={sub}
        onChange={setSub}
        tabs={[
          { id: "active", label: "Active ports", count: rows.length, icon: Plug },
          { id: "firewall", label: "Firewall (UFW)", count: fw.data?.rules.length, icon: Shield },
        ]}
      />
      {sub === "active" ? <PortsTab rows={rows} firewall={fw.data} /> : <FirewallPanel serverId={server.id} hostname={server.hostname} />}
    </div>
  );
}

function PortsTab({ rows, firewall }: { rows: Resource[]; firewall?: FirewallStatus }) {
  const exposure = countBy(rows, (r) => {
    const v = r.attributes?.["network.local.address"] ?? "";
    if (v === "0.0.0.0" || v === "::" || v === "*") return "all interfaces";
    if (v.startsWith("127.") || v === "::1" || v === "localhost") return "loopback only";
    return "specific address";
  });
  const proto = countBy(rows, (r) => r.attributes?.["network.transport"] ?? "");
  const procs = countBy(rows, (r) => r.attributes?.["process.executable.name"] ?? "");
  const exposed = exposure["all interfaces"] ?? 0;
  if (!rows.length) return <EmptyState title="No listening ports discovered" icon={Plug} />;
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-3">
        <Panel title="Exposure" description="Ports bound to 0.0.0.0 / :: are reachable from every interface — make sure a firewall covers them.">
          <Donut
            data={Object.entries(exposure).map(([name, value]) => ({ name, value, color: name === "all interfaces" ? SEMANTIC.warn : name === "loopback only" ? SEMANTIC.ok : SEMANTIC.info }))}
            unit="count"
            height={150}
            center={String(exposed)}
            centerLabel="exposed"
          />
        </Panel>
        <Panel title="By protocol">
          <Donut data={Object.entries(proto).map(([name, value]) => ({ name, value }))} unit="count" height={150} centerLabel="ports" />
        </Panel>
        <Panel title="Listening processes">
          <BarGauge items={Object.entries(procs).map(([name, value]) => ({ name, value })).sort((x, y) => y.value - x.value).slice(0, 6)} unit="count" color="#5794F2" />
        </Panel>
      </div>
      <ResourceTab rows={rows} cols={[...columns.port.slice(0, 3), firewallColumn(firewall), ...columns.port.slice(3)]} search="Filter by port, address, process…" />
    </div>
  );
}

function DisksTab({ hostId, rows }: { hostId: string; rows: Resource[] }) {
  const q = useHostQ(hostId);
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-3">
        <FilesystemPanel q={q} />
        <MetricPanel
          title="Disk throughput"
          queries={[
            { query: q.diskTotalRead, name: "read" },
            { query: q.diskTotalWrite, name: "write" },
          ]}
          unit="bytesRate"
          min={0}
          colors={{ read: "#5AC8C8", write: "#FF9830" }}
          height={170}
        />
        <MetricPanel title="Average I/O latency" queries={[{ query: q.diskLatency, name: (l) => l.direction ?? "latency" }]} unit="latency" min={0} colors={{ read: "#5AC8C8", write: "#FF9830" }} height={170} />
      </div>
      <ResourceTab rows={rows} cols={columns.disk} empty="No disks reported" search="Filter by mountpoint, device, type…" />
    </div>
  );
}

function NetworkSection({ server, rows }: { server: Server; rows: Resource[] }) {
  const [sub, setSub] = useState<"connections" | "interfaces">("connections");
  return (
    <div className="space-y-3">
      <Tabs
        value={sub}
        onChange={setSub}
        tabs={[
          { id: "connections", label: "Connections (inbound / outbound)", icon: ArrowLeftRight },
          { id: "interfaces", label: "Interfaces & traffic", count: rows.length, icon: Network },
        ]}
      />
      {sub === "connections" ? <NetworkConnections serverId={server.id} /> : <NetworkTab hostId={server.host_id} rows={rows} />}
    </div>
  );
}

function DockerSection({ server, byType }: { server: Server; byType: Record<string, Resource[]> }) {
  const [open, setOpen] = useState<Resource>();
  const containers = (byType.container ?? []).filter((c) => c.state !== "removed");
  if (!containers.length) return <EmptyState title="Docker not detected on this server" icon={Box} />;
  return (
    <div className="space-y-5">
      <DataTable
        data={containers}
        columns={[
          ...columns.container,
          {
            header: "",
            id: "inspect",
            enableSorting: false,
            cell: () => (
              <span className="inline-flex items-center gap-1 text-xs text-primary">
                <Braces className="h-3.5 w-3.5" /> Inspect
              </span>
            ),
          },
        ]}
        onRowClick={setOpen}
        searchPlaceholder="Filter containers… (click a row for stats, inspect and logs)"
        pageSize={50}
      />
      {!!byType.compose_project?.length && (
        <div>
          <h3 className="mb-2 text-sm font-semibold">Compose projects</h3>
          <ResourceTab rows={byType.compose_project} cols={columns.compose} />
        </div>
      )}
      {open && <ContainerDrawer container={open} serverId={server.id} onClose={() => setOpen(undefined)} />}
    </div>
  );
}

function KubernetesSection({ server, byType }: { server: Server; byType: Record<string, Resource[]> }) {
  const [sub, setSub] = useState<"inventory" | "explorer" | "configmaps">("inventory");
  const inventory = [...(byType.k8s_node ?? []), ...(byType.k8s_pod ?? [])];
  return (
    <div className="space-y-3">
      <Tabs
        value={sub}
        onChange={setSub}
        tabs={[
          { id: "inventory", label: "Pods on this node", count: inventory.length, icon: Boxes },
          { id: "explorer", label: "Workloads & YAML", icon: FileCode2 },
          { id: "configmaps", label: "ConfigMaps", icon: KeyRound },
        ]}
      />
      {sub === "inventory" && <ResourceTab rows={inventory} cols={columns.k8sPod} empty="This server is not a Kubernetes node" />}
      {sub === "explorer" && <K8sExplorer nodeName={server.hostname} initialKind="deployment" />}
      {sub === "configmaps" && <K8sExplorer key="cm" initialKind="configmap" />}
    </div>
  );
}

function firewallColumn(fw?: FirewallStatus): ColumnDef<Resource, unknown> {
  return {
    header: "Firewall",
    id: "firewall",
    accessorFn: (r) => firewallVerdict(Number(r.attributes?.["network.local.port"] ?? 0), r.attributes?.["network.transport"] ?? "tcp", fw).label,
    cell: (c) => {
      const r = c.row.original;
      const local = /^(127\.|::1$|localhost)/.test(r.attributes?.["network.local.address"] ?? "");
      if (local) return <span className="text-xs text-muted-foreground">n/a (loopback)</span>;
      const v = firewallVerdict(Number(r.attributes?.["network.local.port"] ?? 0), r.attributes?.["network.transport"] ?? "tcp", fw);
      return <Badge tone={v.tone}>{v.label}</Badge>;
    },
  };
}

function NetworkTab({ hostId, rows }: { hostId: string; rows: Resource[] }) {
  const q = useHostQ(hostId);
  const up = rows.filter((r) => r.state === "active").length;
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-3">
        <Panel title="Interfaces">
          <Donut
            data={[
              { name: "up", value: up, color: SEMANTIC.ok },
              { name: "down", value: rows.length - up, color: SEMANTIC.muted },
            ]}
            unit="count"
            height={150}
            centerLabel="interfaces"
          />
        </Panel>
        <MetricPanel
          title="Throughput by interface"
          queries={[
            { query: q.netRx, name: (l) => `${l.device} rx` },
            { query: q.netTx, name: (l) => `${l.device} tx` },
          ]}
          unit="bits"
          min={0}
          height={170}
          className="lg:col-span-2"
        />
      </div>
      <ResourceTab rows={rows} cols={columns.network} empty="No interfaces reported" search="Filter by name, address, MAC…" />
    </div>
  );
}

function AppsTab({ rows }: { rows: Resource[] }) {
  if (!rows.length) return <EmptyState title="No runtimes or known applications detected" icon={Boxes} />;
  const coverage = countBy(rows, (r) => r.attributes?.["integration.status"] || r.attributes?.["runtime.status"] || "");
  const kinds = countBy(rows, (r) => r.attributes?.["app.kind"] || r.attributes?.["runtime.name"] || r.type);
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-2">
        <Panel title="Integration coverage" description="Supported = metrics collected natively; requires integration = add credentials / exporter to get deep metrics.">
          <Donut data={Object.entries(coverage).map(([name, value]) => ({ name: titleCase(name), value }))} unit="count" height={150} centerLabel="apps" />
        </Panel>
        <Panel title="Detected technologies">
          <BarGauge items={Object.entries(kinds).map(([name, value]) => ({ name, value })).sort((x, y) => y.value - x.value).slice(0, 6)} unit="count" color="#B877D9" />
        </Panel>
      </div>
      <ResourceTab rows={rows} cols={columns.app} search="Filter applications…" />
    </div>
  );
}

function ServicesTab({ rows }: { rows: Resource[] }) {
  const byState: Record<string, number> = {};
  rows.forEach((r) => (byState[r.state || "unknown"] = (byState[r.state || "unknown"] ?? 0) + 1));
  const failed = rows.filter((r) => r.state === "failed");
  const colors: Record<string, string> = { active: SEMANTIC.ok, running: SEMANTIC.ok, failed: SEMANTIC.crit, inactive: SEMANTIC.muted, activating: SEMANTIC.warn };
  if (!rows.length) return <EmptyState title="No system services discovered" />;
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-3">
        <Panel title="Services by state">
          <Donut data={Object.entries(byState).map(([k, v]) => ({ name: titleCase(k), value: v, color: colors[k] }))} unit="count" height={150} centerLabel="services" />
        </Panel>
        <Panel title={`Failed units (${failed.length})`} className="lg:col-span-2">
          {failed.length === 0 ? (
            <div className="flex h-36 items-center justify-center text-sm text-success">No failed services</div>
          ) : (
            <div className="grid max-h-40 gap-1.5 overflow-y-auto sm:grid-cols-2">
              {failed.map((r) => (
                <div key={r.id} className="flex items-center gap-2 rounded-md border border-danger/25 bg-danger/10 px-2.5 py-1.5 text-xs">
                  <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-danger" />
                  <span className="truncate font-mono text-danger">{r.name}</span>
                  <span className="ml-auto shrink-0 text-muted-foreground">{r.attributes?.["service.sub_state"]}</span>
                </div>
              ))}
            </div>
          )}
        </Panel>
      </div>
      <DataTable data={rows} columns={columns.service} pageSize={50} searchPlaceholder="Filter services…" initialSort={[{ id: "state", desc: false }]} />
    </div>
  );
}

function ServerAlerts({ hostname }: { hostname: string }) {
  const q = useApi<Alert[]>("/alerts", { state: "all" });
  const items = (q.data ?? []).filter((a) => a.labels.host_name === hostname || a.labels.hostname === hostname);
  const cols: ColumnDef<Alert, unknown>[] = [
    { header: "Rule", accessorKey: "rule_name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Value", accessorKey: "value", cell: (c) => <span className="tabular-nums">{Number(c.getValue()).toPrecision(4)}</span> },
    { header: "Labels", accessorFn: (a) => labelsToString(a.labels, ["alertname", "host_name"]), cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue())}</span> },
    { header: "Since", accessorKey: "starts_at", cell: (c) => <span className="text-xs text-muted-foreground">{timeAgo(String(c.getValue()))}</span> },
  ];
  if (q.error) return <ErrorBox error={q.error} />;
  if (!items.length && !q.isLoading) return <EmptyState title="No alerts for this server" icon={Bell} />;
  return <DataTable data={items} columns={cols} />;
}
