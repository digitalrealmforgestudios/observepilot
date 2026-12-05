"use client";

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { ArrowDownToLine, ArrowUpFromLine, Globe, Info, Radio, RefreshCw, Server as ServerIcon } from "lucide-react";
import { useServerTask } from "@/lib/api/tasks";
import { DataTable } from "@/components/tables/data-table";
import { Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Badge, Button, ErrorBox, Segmented, Skeleton, Tabs } from "@/components/ui";
import { cn, timeAgo } from "@/lib/utils";
import type { Connection, ConnectionsReport } from "@/types/api";

type View = "outbound" | "inbound" | "listen" | "all";
type Scope = "all" | "public" | "private" | "loopback";

const SCOPE_TONE: Record<string, "warning" | "info" | "success" | "neutral"> = { public: "warning", private: "info", loopback: "success" };

/** Live socket table of a server: inbound / outbound with destinations. */
export function NetworkConnections({ serverId }: { serverId: string }) {
  const q = useServerTask<ConnectionsReport>(serverId, "net.connections", {}, { refetchInterval: 30_000 });
  const [view, setView] = useState<View>("outbound");
  const [scope, setScope] = useState<Scope>("all");
  const conns = useMemo(() => q.data?.connections ?? [], [q.data]);

  const stats = useMemo(() => {
    const by = (d: string) => conns.filter((c) => c.direction === d);
    const outbound = by("outbound");
    const inbound = by("inbound");
    const listen = by("listen");
    const destKey = (c: Connection) => `${c.remote_addr}:${c.remote_port}`;
    const dests = new Map<string, { c: Connection; n: number; procs: Set<string> }>();
    for (const c of outbound) {
      const k = destKey(c);
      const cur = dests.get(k) ?? { c, n: 0, procs: new Set<string>() };
      cur.n++;
      if (c.process) cur.procs.add(c.process);
      dests.set(k, cur);
    }
    const count = (list: Connection[], key: (c: Connection) => string) => {
      const m: Record<string, number> = {};
      list.forEach((c) => (m[key(c)] = (m[key(c)] ?? 0) + 1));
      return Object.entries(m)
        .map(([name, value]) => ({ name, value }))
        .sort((a, b) => b.value - a.value);
    };
    return {
      outbound,
      inbound,
      listen,
      dests: [...dests.values()].sort((a, b) => b.n - a.n),
      publicDests: new Set(outbound.filter((c) => c.remote_scope === "public").map((c) => c.remote_addr)).size,
      byProcess: count(outbound, (c) => c.process || "unknown"),
      byLocalPort: count(inbound, (c) => `${c.local_port}/${c.protocol.replace("6", "")}${c.process ? ` · ${c.process}` : ""}`),
      bySource: count(inbound, (c) => c.remote_addr),
      states: count(conns.filter((c) => c.direction !== "listen"), (c) => c.state),
    };
  }, [conns]);

  if (q.isLoading) return <Skeleton className="h-96" />;
  if (q.error) return <ErrorBox error={q.error} />;

  const rows = (view === "all" ? conns : conns.filter((c) => c.direction === view)).filter((c) => scope === "all" || view === "listen" || c.remote_scope === scope);

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        Live socket table · collected {q.data ? timeAgo(q.data.collected_at) : "—"}
        {q.data?.truncated && <Badge tone="warning">showing {conns.length} of {q.data.total}</Badge>}
        <Button size="xs" variant="outline" className="ml-auto" onClick={() => q.refetch()}>
          <RefreshCw className={cn("h-3 w-3", q.isFetching && "animate-spin")} /> Refresh
        </Button>
      </div>
      {q.data?.note && (
        <div className="flex items-start gap-2 rounded-lg border border-info/30 bg-info/10 px-3 py-2 text-xs text-info">
          <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" /> {q.data.note}
        </div>
      )}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel title="Outbound" icon={ArrowUpFromLine} value={stats.outbound.length} unit="count" color="#5794F2" sub="connections to other hosts" />
        <StatPanel title="Inbound" icon={ArrowDownToLine} value={stats.inbound.length} unit="count" color="#73BF69" sub="clients connected here" />
        <StatPanel title="Listening" icon={Radio} value={stats.listen.length} unit="count" color="#B877D9" sub="open sockets" />
        <StatPanel title="Destinations" icon={ServerIcon} value={stats.dests.length} unit="count" color={SEMANTIC.info} sub="unique ip:port" />
        <StatPanel title="Public destinations" icon={Globe} value={stats.publicDests} unit="count" color={stats.publicDests ? SEMANTIC.warn : SEMANTIC.ok} sub="internet hosts" />
        <StatPanel title="Inbound sources" value={stats.bySource.length} unit="count" color="#5AC8C8" sub="unique client IPs" />
      </div>

      <div className="grid gap-3 xl:grid-cols-3">
        <Panel title="Top outbound destinations" description="Where this server connects to (reverse DNS when available).">
          <BarGauge
            items={stats.dests.slice(0, 8).map((d) => ({
              name: `${d.c.remote_host || d.c.remote_addr}:${d.c.remote_port}`,
              sub: [d.c.remote_scope, [...d.procs].slice(0, 2).join(", ")].filter(Boolean).join(" · "),
              value: d.n,
            }))}
            unit="count"
            color="#5794F2"
            empty="No outbound connections"
          />
        </Panel>
        <Panel title="Outbound by process">
          <BarGauge items={stats.byProcess.slice(0, 8)} unit="count" color="#B877D9" empty="No outbound connections" />
        </Panel>
        <Panel title="Inbound by local port">
          <BarGauge items={stats.byLocalPort.slice(0, 8)} unit="count" color="#73BF69" empty="No inbound connections" />
        </Panel>
        <Panel title="Top inbound sources">
          <BarGauge items={stats.bySource.slice(0, 8)} unit="count" color="#5AC8C8" empty="No inbound connections" />
        </Panel>
        <Panel title="Connection states" className="xl:col-span-2">
          <Donut data={stats.states.map((s) => ({ name: s.name, value: s.value }))} unit="count" height={170} centerLabel="sockets" />
        </Panel>
      </div>

      <div className="flex flex-wrap items-end gap-2">
        <Tabs
          className="flex-1"
          value={view}
          onChange={setView}
          tabs={[
            { id: "outbound", label: "Outbound", count: stats.outbound.length, icon: ArrowUpFromLine },
            { id: "inbound", label: "Inbound", count: stats.inbound.length, icon: ArrowDownToLine },
            { id: "listen", label: "Listening", count: stats.listen.length, icon: Radio },
            { id: "all", label: "All", count: conns.length },
          ]}
        />
        {view !== "listen" && (
          <Segmented
            value={scope}
            onChange={setScope}
            size="xs"
            options={[
              { id: "all", label: "Any scope" },
              { id: "public", label: "Public" },
              { id: "private", label: "Private" },
              { id: "loopback", label: "Loopback" },
            ]}
          />
        )}
      </div>
      <DataTable data={rows} columns={columns(view)} searchPlaceholder="Filter by address, host, port, process…" pageSize={50} />
    </div>
  );
}

function columns(view: View): ColumnDef<Connection, unknown>[] {
  const remote: ColumnDef<Connection, unknown> = {
    header: view === "inbound" ? "Client" : "Destination",
    accessorFn: (c) => `${c.remote_host ?? ""} ${c.remote_addr}:${c.remote_port}`,
    cell: (c) => {
      const r = c.row.original;
      if (!r.remote_addr) return <span className="text-muted-foreground">—</span>;
      return (
        <div className="min-w-0">
          <div className="truncate font-mono text-xs">
            {r.remote_addr}:{r.remote_port}
          </div>
          {r.remote_host && <div className="truncate text-[11px] text-muted-foreground">{r.remote_host}</div>}
        </div>
      );
    },
  };
  const cols: ColumnDef<Connection, unknown>[] = [
    {
      header: "Direction",
      accessorKey: "direction",
      cell: (c) => {
        const d = String(c.getValue());
        return <Badge tone={d === "outbound" ? "info" : d === "inbound" ? "success" : "accent"}>{d}</Badge>;
      },
    },
    { header: "Proto", accessorKey: "protocol", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "Local", accessorFn: (c) => `${c.local_addr}:${c.local_port}`, cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    remote,
    {
      header: "Scope",
      accessorKey: "remote_scope",
      cell: (c) => {
        const s = String(c.getValue());
        return s === "none" ? <span className="text-muted-foreground">—</span> : <Badge tone={SCOPE_TONE[s] ?? "neutral"}>{s}</Badge>;
      },
    },
    { header: "State", accessorKey: "state", cell: (c) => <span className="text-xs">{String(c.getValue())}</span> },
    {
      header: "Process",
      accessorFn: (c) => c.process ?? "",
      cell: (c) => (
        <span className="text-xs">
          {c.row.original.process || <span className="text-muted-foreground">—</span>}
          {c.row.original.pid ? <span className="ml-1 font-mono text-muted-foreground">({c.row.original.pid})</span> : null}
        </span>
      ),
    },
  ];
  return view === "all" ? cols : cols.filter((c) => c.header !== "Direction");
}
