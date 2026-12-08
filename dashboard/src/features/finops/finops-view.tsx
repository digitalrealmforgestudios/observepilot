"use client";

// FinOps: Kubernetes rightsizing recommendations, cost allocation, idle
// resources and node efficiency, priced with per-scope settings.

import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { Check, Copy, PiggyBank, Server, Settings2, TrendingDown, Zap } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut } from "@/components/charts/viz";
import { PALETTE } from "@/components/charts/echarts";
import { DataTable } from "@/components/tables/data-table";
import { Badge, Button, EmptyState, ErrorBox, Input, Modal, Segmented, Select, Skeleton, Tabs } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { formatBytes } from "@/lib/utils";

interface Settings {
  currency: string;
  cpu_hour: number;
  memory_gb_hour: number;
  headroom: number;
  window: string;
  overprovision_ratio: number;
  idle_cpu_cores: number;
}
interface Rec {
  cluster?: string;
  namespace: string;
  workload: string;
  container: string;
  pods: number;
  cpu_request: number;
  cpu_limit: number;
  cpu_p95: number;
  cpu_max: number;
  cpu_recommended: number;
  mem_request: number;
  mem_limit: number;
  mem_p95: number;
  mem_max: number;
  mem_recommended: number;
  status: "overprovisioned" | "underprovisioned" | "missing_requests" | "ok";
  reasons?: string[];
  monthly_cost: number;
  monthly_savings: number;
}
interface Idle {
  kind: string;
  name: string;
  host?: string;
  cluster?: string;
  namespace?: string;
  cpu_avg: number;
  mem_avg: number;
  net_bytes_sec: number;
  monthly_cost?: number;
  reason: string;
}
interface Node {
  cluster?: string;
  node: string;
  cpu_allocatable: number;
  cpu_requested: number;
  cpu_used: number;
  mem_allocatable: number;
  mem_requested: number;
  mem_used: number;
  monthly_cost: number;
  monthly_idle_cost: number;
  requested_percent: number;
  used_percent: number;
}
interface Cost {
  group: string;
  cluster?: string;
  cpu_cores: number;
  mem_bytes: number;
  cpu_used: number;
  mem_used: number;
  monthly_cost: number;
  efficiency: number;
}
interface Summary {
  currency: string;
  monthly_cost: number;
  potential_savings: number;
  cpu_efficiency: number;
  memory_efficiency: number;
  overprovisioned: number;
  underprovisioned: number;
  missing_requests: number;
  idle_resources: number;
  cluster_nodes: number;
  nodes_idle_cost: number;
  window: string;
  has_kubernetes_data: boolean;
}

const STATUS: Record<Rec["status"], { label: string; tone: "warning" | "danger" | "info" | "success" }> = {
  overprovisioned: { label: "over-provisioned", tone: "warning" },
  underprovisioned: { label: "under-provisioned", tone: "danger" },
  missing_requests: { label: "no requests", tone: "info" },
  ok: { label: "right-sized", tone: "success" },
};

const cores = (v: number) => (v === 0 ? "—" : v < 1 ? `${Math.round(v * 1000)}m` : `${v.toFixed(2)}`);
const mib = (v: number) => (v === 0 ? "—" : v >= 1 << 30 ? `${(v / (1 << 30)).toFixed(1)}Gi` : `${Math.round(v / (1 << 20))}Mi`);

function money(v: number, cur: string) {
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency: cur || "USD", maximumFractionDigits: v >= 100 ? 0 : 2 }).format(v);
  } catch {
    return `${v.toFixed(2)} ${cur}`;
  }
}

type Tab = "rightsizing" | "costs" | "idle" | "nodes";

export function FinOpsView() {
  const [tab, setTab] = useState<Tab>("rightsizing");
  const [window, setWindow] = useState("");
  const [settingsOpen, setSettingsOpen] = useState(false);
  const settings = useApi<Settings>("/finops/settings");
  const win = window || settings.data?.window || "7d";
  const summary = useApi<Summary>("/finops/summary", {}, { refetchInterval: 300_000 });
  const cur = settings.data?.currency ?? "USD";
  const s = summary.data;

  return (
    <>
      <PageHeader
        title="FinOps"
        icon={PiggyBank}
        description="Right-size Kubernetes workloads from real usage, find idle resources and see what each namespace costs."
        actions={
          <>
            <Select value={win} onChange={(e) => setWindow(e.target.value)} className="h-8 text-xs" aria-label="Analysis window">
              {["24h", "3d", "7d", "14d", "30d"].map((w) => (
                <option key={w} value={w}>
                  Usage of last {w}
                </option>
              ))}
            </Select>
            <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}>
              <Settings2 className="h-4 w-4" /> Pricing
            </Button>
          </>
        }
      />
      {summary.error && <ErrorBox error={summary.error} className="mb-3" />}
      <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-6">
        <StatPanel title="Monthly cost (requests)" display={s ? money(s.monthly_cost, cur) : undefined} loading={summary.isLoading} />
        <StatPanel title="Potential savings" icon={TrendingDown} display={s ? money(s.potential_savings, cur) : undefined} color="#73BF69" sub="per month" loading={summary.isLoading} />
        <StatPanel title="CPU efficiency" display={s ? `${Math.round(s.cpu_efficiency * 100)}%` : undefined} sub="used / requested" color={s && s.cpu_efficiency < 0.3 ? "#FF9830" : undefined} loading={summary.isLoading} />
        <StatPanel title="Memory efficiency" display={s ? `${Math.round(s.memory_efficiency * 100)}%` : undefined} sub="used / requested" color={s && s.memory_efficiency < 0.3 ? "#FF9830" : undefined} loading={summary.isLoading} />
        <StatPanel title="Needs attention" icon={Zap} display={s ? `${s.underprovisioned} / ${s.overprovisioned} / ${s.missing_requests}` : undefined} sub="under / over / no requests" loading={summary.isLoading} />
        <StatPanel title="Idle node capacity" icon={Server} display={s ? money(s.nodes_idle_cost, cur) : undefined} sub={s ? `${s.cluster_nodes} nodes · ${s.idle_resources} idle workloads` : undefined} loading={summary.isLoading} />
      </div>
      {s && !s.has_kubernetes_data && (
        <EmptyState title="No Kubernetes request / usage data yet" icon={PiggyBank}>
          Rightsizing needs the cluster collector (requests and limits) and node agents (kubelet usage). Idle Docker containers are still detected below.
        </EmptyState>
      )}
      <Tabs<Tab>
        className="my-3"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "rightsizing", label: "Rightsizing" },
          { id: "costs", label: "Cost allocation" },
          { id: "idle", label: "Idle resources", count: s?.idle_resources },
          { id: "nodes", label: "Node efficiency", count: s?.cluster_nodes },
        ]}
      />
      {tab === "rightsizing" && <Rightsizing window={win} currency={cur} />}
      {tab === "costs" && <Costs window={win} currency={cur} />}
      {tab === "idle" && <IdleList window={win} currency={cur} />}
      {tab === "nodes" && <Nodes currency={cur} />}
      {settings.data && <SettingsDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} value={settings.data} />}
    </>
  );
}

function Rightsizing({ window, currency }: { window: string; currency: string }) {
  const recs = useApi<Rec[]>("/finops/rightsizing", { window });
  const [filter, setFilter] = useState<"all" | Rec["status"]>("all");
  const [snippet, setSnippet] = useState<Rec>();
  const data = useMemo(() => (recs.data ?? []).filter((r) => filter === "all" || r.status === filter), [recs.data, filter]);
  const cols = useMemo<ColumnDef<Rec, unknown>[]>(
    () => [
      {
        accessorKey: "workload",
        header: "Workload / container",
        cell: ({ row }) => (
          <div>
            <div className="font-medium">
              {row.original.namespace}/{row.original.workload}
            </div>
            <div className="text-[11px] text-muted-foreground">
              {row.original.container} · {row.original.pods} pod{row.original.pods === 1 ? "" : "s"}
              {row.original.cluster ? ` · ${row.original.cluster}` : ""}
            </div>
          </div>
        ),
      },
      { accessorKey: "status", header: "Status", cell: ({ row }) => <Badge tone={STATUS[row.original.status].tone}>{STATUS[row.original.status].label}</Badge> },
      {
        id: "cpu",
        header: "CPU request → recommended",
        accessorFn: (r) => r.cpu_request - r.cpu_recommended,
        cell: ({ row }) => (
          <div className="font-mono text-xs">
            {cores(row.original.cpu_request)} → <b>{cores(row.original.cpu_recommended)}</b>
            <div className="text-[10px] text-muted-foreground">p95 {cores(row.original.cpu_p95)} · max {cores(row.original.cpu_max)}{row.original.cpu_limit ? ` · limit ${cores(row.original.cpu_limit)}` : ""}</div>
          </div>
        ),
      },
      {
        id: "mem",
        header: "Memory request → recommended",
        accessorFn: (r) => r.mem_request - r.mem_recommended,
        cell: ({ row }) => (
          <div className="font-mono text-xs">
            {mib(row.original.mem_request)} → <b>{mib(row.original.mem_recommended)}</b>
            <div className="text-[10px] text-muted-foreground">max {mib(row.original.mem_max)}{row.original.mem_limit ? ` · limit ${mib(row.original.mem_limit)}` : ""}</div>
          </div>
        ),
      },
      { accessorKey: "monthly_cost", header: "Cost / month", cell: ({ getValue }) => <span className="tabular-nums">{money(getValue() as number, currency)}</span> },
      {
        accessorKey: "monthly_savings",
        header: "Savings / month",
        cell: ({ getValue }) => {
          const v = getValue() as number;
          return v === 0 ? <span className="text-muted-foreground">—</span> : <span className={v > 0 ? "font-medium text-success" : "text-warning"}>{v > 0 ? money(v, currency) : `+${money(-v, currency)}`}</span>;
        },
      },
      {
        id: "why",
        header: "Why",
        cell: ({ row }) => <div className="max-w-xs space-y-0.5 text-[11px] text-muted-foreground">{(row.original.reasons ?? []).map((r, i) => <div key={i}>{r}</div>)}</div>,
      },
    ],
    [currency],
  );
  if (recs.error) return <ErrorBox error={recs.error} />;
  if (recs.isLoading) return <Skeleton className="h-64" />;
  return (
    <div className="panel p-3">
      <DataTable
        data={data}
        columns={cols}
        searchPlaceholder="Filter workloads…"
        onRowClick={setSnippet}
        empty="No Kubernetes workloads with requests or usage in this window"
        toolbar={
          <Segmented
            value={filter}
            onChange={setFilter}
            size="xs"
            options={[
              { id: "all", label: "All" },
              { id: "underprovisioned", label: "Under" },
              { id: "overprovisioned", label: "Over" },
              { id: "missing_requests", label: "No requests" },
              { id: "ok", label: "OK" },
            ]}
          />
        }
      />
      {snippet && <SnippetDialog rec={snippet} onClose={() => setSnippet(undefined)} />}
    </div>
  );
}

function SnippetDialog({ rec, onClose }: { rec: Rec; onClose: () => void }) {
  const [ok, setOk] = useState(false);
  const cpu = cores(rec.cpu_recommended);
  const mem = mib(rec.mem_recommended);
  const memLimit = mib(Math.max(rec.mem_recommended * 1.5, rec.mem_limit));
  const kubectl = `kubectl -n ${rec.namespace} set resources deployment/${rec.workload} -c ${rec.container} \\\n  --requests=cpu=${cpu},memory=${mem} --limits=memory=${memLimit}`;
  const yaml = `# ${rec.namespace}/${rec.workload} — container ${rec.container}
resources:
  requests:
    cpu: ${cpu}
    memory: ${mem}
  limits:
    memory: ${memLimit}   # CPU limits are usually better left unset (avoid throttling)`;
  return (
    <Modal open onClose={onClose} size="lg" title={`Apply recommendation: ${rec.workload}`} description="Review and apply through your usual deployment process (GitOps, Helm values, kubectl).">
      <div className="space-y-3">
        {[yaml, kubectl].map((t, i) => (
          <div key={i} className="relative">
            <pre className="overflow-x-auto rounded-md bg-[#0b0e14] p-3 font-mono text-[12px] text-[#d8dee9]">{t}</pre>
            <button
              className="absolute right-2 top-2 rounded p-1 text-white/60 hover:text-white"
              onClick={() => {
                void navigator.clipboard?.writeText(t);
                setOk(true);
                setTimeout(() => setOk(false), 1200);
              }}
              aria-label="Copy"
            >
              {ok ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
            </button>
          </div>
        ))}
        <p className="text-xs text-muted-foreground">Use the StatefulSet / DaemonSet kind instead of deployment when applicable. Recommendations use P95 CPU and maximum memory with the configured headroom.</p>
      </div>
    </Modal>
  );
}

function Costs({ window, currency }: { window: string; currency: string }) {
  const [group, setGroup] = useState<"namespace" | "workload" | "cluster">("namespace");
  const costs = useApi<Cost[]>("/finops/costs", { window, group_by: group });
  const data = costs.data ?? [];
  const cols = useMemo<ColumnDef<Cost, unknown>[]>(
    () => [
      { accessorKey: "group", header: group[0].toUpperCase() + group.slice(1), cell: ({ getValue }) => <span className="font-medium">{getValue() as string}</span> },
      { accessorKey: "monthly_cost", header: "Cost / month", cell: ({ getValue }) => <span className="tabular-nums">{money(getValue() as number, currency)}</span> },
      { accessorKey: "cpu_cores", header: "CPU allocated", cell: ({ row }) => <span className="font-mono text-xs">{cores(row.original.cpu_cores)} <span className="text-muted-foreground">(used {cores(row.original.cpu_used)})</span></span> },
      { accessorKey: "mem_bytes", header: "Memory allocated", cell: ({ row }) => <span className="font-mono text-xs">{formatBytes(row.original.mem_bytes)} <span className="text-muted-foreground">(used {formatBytes(row.original.mem_used)})</span></span> },
      { accessorKey: "efficiency", header: "Efficiency", cell: ({ getValue }) => <Badge tone={(getValue() as number) < 0.3 ? "warning" : "success"}>{Math.round((getValue() as number) * 100)}%</Badge> },
    ],
    [group, currency],
  );
  if (costs.error) return <ErrorBox error={costs.error} />;
  return (
    <div className="grid gap-3 xl:grid-cols-[360px_minmax(0,1fr)]">
      <Panel title="Share of monthly cost">
        <Donut data={data.slice(0, 12).map((c, i) => ({ name: c.group, value: c.monthly_cost, color: PALETTE[i % PALETTE.length] }))} height={280} unit={(v) => money(v, currency)} />
      </Panel>
      <div className="panel p-3">
        <DataTable
          data={data}
          columns={cols}
          searchPlaceholder="Filter…"
          toolbar={
            <Segmented
              value={group}
              onChange={setGroup}
              size="xs"
              options={[
                { id: "namespace", label: "Namespace" },
                { id: "workload", label: "Workload" },
                { id: "cluster", label: "Cluster" },
              ]}
            />
          }
          empty="No Kubernetes data"
        />
        <p className="mt-2 text-[11px] text-muted-foreground">Allocated = max(request, average usage) × pods, priced with the configured vCPU-hour and GiB-hour rates. Efficiency = cost of what is used / cost of what is allocated.</p>
      </div>
    </div>
  );
}

function IdleList({ window, currency }: { window: string; currency: string }) {
  const idle = useApi<Idle[]>("/finops/idle", { window });
  const cols = useMemo<ColumnDef<Idle, unknown>[]>(
    () => [
      { accessorKey: "kind", header: "Type", cell: ({ getValue }) => <Badge>{(getValue() as string) === "docker_container" ? "Docker" : "Kubernetes"}</Badge> },
      { accessorKey: "name", header: "Name", cell: ({ row }) => <div><div className="font-medium">{row.original.name}</div><div className="text-[11px] text-muted-foreground">{row.original.host ?? `${row.original.cluster ?? ""} ${row.original.namespace ?? ""}`}</div></div> },
      { accessorKey: "mem_avg", header: "Memory held", cell: ({ getValue }) => <span className="font-mono text-xs">{formatBytes(getValue() as number)}</span> },
      { accessorKey: "monthly_cost", header: "Cost / month", cell: ({ getValue }) => (getValue() ? <span className="tabular-nums">{money(getValue() as number, currency)}</span> : <span className="text-muted-foreground">—</span>) },
      { accessorKey: "reason", header: "Why", cell: ({ getValue }) => <span className="text-xs text-muted-foreground">{getValue() as string}</span> },
    ],
    [currency],
  );
  if (idle.error) return <ErrorBox error={idle.error} />;
  return (
    <div className="panel p-3">
      <DataTable data={idle.data ?? []} columns={cols} searchPlaceholder="Filter…" empty="Nothing idle in this window" />
      <p className="mt-2 text-[11px] text-muted-foreground">Idle = running the whole window with almost no CPU (Docker &lt; 0.2 % of the host, Kubernetes below the configured millicores) and network traffic. Consider scaling to zero or removing them.</p>
    </div>
  );
}

function Nodes({ currency }: { currency: string }) {
  const nodes = useApi<Node[]>("/finops/nodes");
  if (nodes.error) return <ErrorBox error={nodes.error} />;
  if (nodes.isLoading) return <Skeleton className="h-48" />;
  const list = nodes.data ?? [];
  if (!list.length) return <EmptyState title="No Kubernetes nodes" icon={Server} />;
  return (
    <div className="grid gap-3 lg:grid-cols-2">
      <Panel title="CPU requested (share of allocatable)">
        <BarGauge items={list.map((n) => ({ name: n.node, value: n.requested_percent, sub: `${cores(n.cpu_requested)} / ${cores(n.cpu_allocatable)}` }))} unit="percent" max={1} thresholds={{ warn: 0.85, crit: 0.95 }} />
      </Panel>
      <Panel title="CPU used (share of allocatable)">
        <BarGauge items={list.map((n) => ({ name: n.node, value: n.used_percent, sub: `${cores(n.cpu_used)} / ${cores(n.cpu_allocatable)}` }))} unit="percent" max={1} thresholds={{ warn: 0.85, crit: 0.95 }} />
      </Panel>
      <Panel title="Idle capacity cost per node" className="lg:col-span-2">
        <BarGauge items={list.map((n) => ({ name: n.node, value: n.monthly_idle_cost, sub: `of ${money(n.monthly_cost, currency)}` }))} unit={(v) => money(v, currency)} color="#FF9830" />
      </Panel>
    </div>
  );
}

function SettingsDialog({ open, onClose, value }: { open: boolean; onClose: () => void; value: Settings }) {
  const { params } = useScope();
  const qc = useQueryClient();
  const [v, setV] = useState(value);
  const [err, setErr] = useState<string>();
  const num = (k: keyof Settings) => (e: React.ChangeEvent<HTMLInputElement>) => setV({ ...v, [k]: Number(e.target.value) });
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Pricing & analysis"
      description="Used for all cost figures of this scope (admin role). Set your own on-demand or negotiated rates."
      footer={
        <>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            onClick={async () => {
              try {
                await api("/finops/settings", { method: "PUT", query: params, body: v });
                qc.invalidateQueries({ predicate: (q) => String(q.queryKey[0]).startsWith("/finops") });
                onClose();
              } catch (e) {
                setErr((e as Error).message);
              }
            }}
          >
            Save
          </Button>
        </>
      }
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="text-xs font-medium">
          Currency
          <Input className="mt-1" value={v.currency} onChange={(e) => setV({ ...v, currency: e.target.value.toUpperCase() })} />
        </label>
        <label className="text-xs font-medium">
          Default window
          <Select className="mt-1 w-full" value={v.window} onChange={(e) => setV({ ...v, window: e.target.value })}>
            {["24h", "3d", "7d", "14d", "30d"].map((w) => (
              <option key={w}>{w}</option>
            ))}
          </Select>
        </label>
        <label className="text-xs font-medium">
          Price per vCPU-hour
          <Input className="mt-1" type="number" step="0.0001" value={v.cpu_hour} onChange={num("cpu_hour")} />
        </label>
        <label className="text-xs font-medium">
          Price per GiB-hour of memory
          <Input className="mt-1" type="number" step="0.0001" value={v.memory_gb_hour} onChange={num("memory_gb_hour")} />
        </label>
        <label className="text-xs font-medium">
          Headroom (× observed usage)
          <Input className="mt-1" type="number" step="0.05" min="1" value={v.headroom} onChange={num("headroom")} />
        </label>
        <label className="text-xs font-medium">
          Over-provisioned below (usage / request)
          <Input className="mt-1" type="number" step="0.05" value={v.overprovision_ratio} onChange={num("overprovision_ratio")} />
        </label>
      </div>
      {err && <ErrorBox error={err} className="mt-3" />}
    </Modal>
  );
}
