"use client";

// Service detail: RED + Apdex charts, key operations, database / external
// calls, traces and exceptions of one service.

import { useMemo, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { ArrowLeft, Database, Globe, ListTree, MessageSquare, Route, Settings2 } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel, StatPanel } from "@/components/panels/panel";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { DataTable } from "@/components/tables/data-table";
import { Badge, Button, EmptyState, Input, Modal, Tabs } from "@/components/ui";
import { api } from "@/lib/api/client";
import { useAPMServices, useAPMSettings, useDependencies, useOperations, useServiceSeries } from "@/lib/api/apm";
import { useScope } from "@/lib/api/scope";
import { useQueryClient } from "@tanstack/react-query";
import type { APMDependency, APMOperation } from "@/types/apm";
import type { MetricSeries } from "@/types/api";
import { AnalyzeButton } from "@/features/assistant/assistant-panel";
import { APMNav } from "./apm-nav";
import { ExceptionsTable } from "./exceptions-view";
import { TracesExplorer } from "./traces-explorer";
import { apdexTone, errorTone, formatCount, formatPct, formatRate, formatSec, serviceColor } from "./utils";

type TabId = "overview" | "operations" | "dependencies" | "traces" | "exceptions";

function named(series: MetricSeries[] | undefined, name: string): MetricSeries[] {
  return (series ?? []).map((s) => ({ ...s, labels: { series: name } }));
}

export function ServiceDetail({ service }: { service: string }) {
  const search = useSearchParams();
  const entry = search.get("entry") !== "false";
  const [tab, setTab] = useState<TabId>((search.get("tab") as TabId) || "overview");
  const [operation, setOperation] = useState<string>();
  const [settingsOpen, setSettingsOpen] = useState(false);
  const services = useAPMServices();
  const row = services.data?.find((s) => s.name === service);
  const series = useServiceSeries(service, { entry });
  const ops = useOperations(service, entry);
  const deps = useDependencies(service);
  const d = series.data;

  const latency = useMemo(() => [...named(d?.p50, "p50"), ...named(d?.p90, "p90"), ...named(d?.p99, "p99")], [d]);

  return (
    <>
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            <span className="h-3 w-3 rounded-sm" style={{ background: serviceColor(service) }} />
            {service}
          </span>
        }
        description={row?.environment ? `Environment: ${row.environment}` : "Service performance from OpenTelemetry span metrics."}
        actions={
          <>
            <Link href="/apm/services">
              <Button variant="outline" size="sm">
                <ArrowLeft className="h-4 w-4" /> Services
              </Button>
            </Link>
            <AnalyzeButton target={{ kind: "service", id: service }} />
            <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}>
              <Settings2 className="h-4 w-4" /> Apdex
            </Button>
          </>
        }
      />
      <APMNav />
      <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-5">
        <StatPanel title="P99 latency" display={formatSec(row?.p99)} sub={`P50 ${formatSec(row?.p50)} · P90 ${formatSec(row?.p90)}`} loading={services.isLoading} />
        <StatPanel title="Throughput" display={formatRate(row?.rate)} sub={`${formatCount(row?.calls)} calls`} loading={services.isLoading} />
        <StatPanel
          title="Error rate"
          display={formatPct(row?.error_rate)}
          color={row ? { success: "#73BF69", warning: "#FF9830", danger: "#F2495C" }[errorTone(row.error_rate)] : undefined}
          sub={`${formatCount(row?.errors)} errors`}
          loading={services.isLoading}
        />
        <StatPanel title="Apdex" display={row?.apdex ? row.apdex.toFixed(2) : "—"} sub={`T = ${formatSec(row?.apdex_t)}`} loading={services.isLoading} />
        <StatPanel title="Operations" value={ops.data?.length} unit="count" loading={ops.isLoading} />
      </div>
      <Tabs<TabId>
        className="mb-4"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "overview", label: "Overview" },
          { id: "operations", label: "Operations", count: ops.data?.length },
          { id: "dependencies", label: "Dependencies", count: deps.data?.length },
          { id: "traces", label: "Traces" },
          { id: "exceptions", label: "Exceptions" },
        ]}
      />
      {tab === "overview" && (
        <div className="grid gap-3 lg:grid-cols-2">
          <Panel title="Latency" description="P50 / P90 / P99 of entry spans" error={series.error} loading={series.isFetching}>
            <TimeSeriesChart series={latency} unit="latency" group="svc" name={(l) => l.series} colors={{ p50: "#73BF69", p90: "#F2CC0C", p99: "#F2495C" }} area={false} />
          </Panel>
          <Panel title="Throughput" description="Operations per second" error={series.error}>
            <TimeSeriesChart series={named(d?.rate, "ops/s")} unit="ops" group="svc" name={(l) => l.series} />
          </Panel>
          <Panel title="Error rate" description="Share of spans with status ERROR" error={series.error}>
            <TimeSeriesChart series={named(d?.error_rate, "error rate")} unit="percent" group="svc" name={(l) => l.series} colors={{ "error rate": "#F2495C" }} min={0} />
          </Panel>
          <Panel title="Apdex" description={`Satisfied ≤ T, tolerating ≤ 4T (T = ${formatSec(row?.apdex_t)}); errors count as frustrated`} error={series.error}>
            <TimeSeriesChart series={named(d?.apdex, "apdex")} group="svc" name={(l) => l.series} min={0} max={1} colors={{ apdex: "#5794F2" }} />
          </Panel>
          <Panel title="Rate by operation" description="Top 10 operations" error={series.error}>
            <TimeSeriesChart series={d?.rate_by_operation ?? []} unit="ops" group="svc" name={(l) => l.span_name} stacked />
          </Panel>
          <Panel title="P99 by operation" description="Top 10 slowest operations" error={series.error}>
            <TimeSeriesChart series={d?.p99_by_operation ?? []} unit="latency" group="svc" name={(l) => l.span_name} area={false} />
          </Panel>
          <Panel title="Database calls" icon={Database} description="Client spans with db.system" error={series.error}>
            <TimeSeriesChart series={d?.db_rate ?? []} unit="ops" group="svc" name={(l) => l.db_system} emptyText="No database calls" />
          </Panel>
          <Panel title="External calls" icon={Globe} description="Outgoing HTTP / gRPC client spans (P99)" error={series.error}>
            <TimeSeriesChart series={named(d?.external_p99, "p99")} unit="latency" group="svc" name={(l) => l.series} emptyText="No external calls" />
          </Panel>
          <Panel title="Key operations" className="lg:col-span-2">
            <OperationsTable data={ops.data ?? []} onSelect={setOperation} compact />
          </Panel>
        </div>
      )}
      {tab === "operations" && (
        <div className="panel p-3">
          <OperationsTable data={ops.data ?? []} onSelect={setOperation} />
        </div>
      )}
      {tab === "dependencies" && <DependenciesTable data={deps.data ?? []} />}
      {tab === "traces" && <TracesExplorer embedded fixedService={service} />}
      {tab === "exceptions" && <ExceptionsTable service={service} />}
      {operation && <OperationModal service={service} operation={operation} onClose={() => setOperation(undefined)} />}
      <ApdexDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} service={service} />
    </>
  );
}

function OperationsTable({ data, onSelect, compact }: { data: APMOperation[]; onSelect: (op: string) => void; compact?: boolean }) {
  const columns = useMemo<ColumnDef<APMOperation, unknown>[]>(
    () => [
      {
        accessorKey: "name",
        header: "Operation",
        cell: ({ row }) => (
          <span className="flex items-center gap-2">
            <span className="font-mono text-xs">{row.original.name}</span>
            {row.original.kind && <Badge className="py-0 text-[10px]">{row.original.kind}</Badge>}
          </span>
        ),
      },
      { accessorKey: "p50", header: "P50", cell: ({ getValue }) => <span className="tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "p90", header: "P90", cell: ({ getValue }) => <span className="tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "p99", header: "P99", cell: ({ getValue }) => <span className="font-medium tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "rate", header: "Ops/s", cell: ({ getValue }) => <span className="tabular-nums">{formatRate(getValue() as number)}</span> },
      { accessorKey: "calls", header: "Calls", cell: ({ getValue }) => <span className="tabular-nums">{formatCount(getValue() as number)}</span> },
      {
        accessorKey: "error_rate",
        header: "Error rate",
        cell: ({ getValue }) => <Badge tone={errorTone(getValue() as number)}>{formatPct(getValue() as number)}</Badge>,
      },
    ],
    [],
  );
  return (
    <DataTable
      data={data}
      columns={columns}
      pageSize={compact ? 8 : 25}
      hideSearch={compact}
      searchPlaceholder="Filter operations…"
      onRowClick={(r) => onSelect(r.name)}
      initialSort={[{ id: "calls", desc: true }]}
      empty="No operations in this time range"
    />
  );
}

function DependenciesTable({ data }: { data: APMDependency[] }) {
  const icon = { database: Database, external: Globe, messaging: MessageSquare };
  const columns = useMemo<ColumnDef<APMDependency, unknown>[]>(
    () => [
      {
        accessorKey: "name",
        header: "Dependency",
        cell: ({ row }) => {
          const Icon = icon[row.original.kind];
          return (
            <span className="flex items-center gap-2">
              <Icon className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="font-medium">{row.original.name}</span>
            </span>
          );
        },
      },
      { accessorKey: "kind", header: "Type", cell: ({ getValue }) => <Badge>{getValue() as string}</Badge> },
      { accessorKey: "system", header: "System", cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "p50", header: "P50", cell: ({ getValue }) => <span className="tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "p99", header: "P99", cell: ({ getValue }) => <span className="font-medium tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "rate", header: "Calls/s", cell: ({ getValue }) => <span className="tabular-nums">{formatRate(getValue() as number)}</span> },
      {
        accessorKey: "error_rate",
        header: "Error rate",
        cell: ({ getValue }) => <Badge tone={errorTone(getValue() as number)}>{formatPct(getValue() as number)}</Badge>,
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );
  if (data.length === 0) {
    return (
      <EmptyState title="No dependencies detected" icon={ListTree}>
        Client spans with <span className="font-mono">db.system</span>, <span className="font-mono">server.address</span> /{" "}
        <span className="font-mono">peer.service</span> or <span className="font-mono">messaging.system</span> attributes appear here.
      </EmptyState>
    );
  }
  return (
    <div className="panel p-3">
      <DataTable data={data} columns={columns} searchPlaceholder="Filter dependencies…" initialSort={[{ id: "rate", desc: true }]} />
    </div>
  );
}

function OperationModal({ service, operation, onClose }: { service: string; operation: string; onClose: () => void }) {
  const router = useRouter();
  const s = useServiceSeries(service, { operation });
  const d = s.data;
  const latency = [...named(d?.p50, "p50"), ...named(d?.p90, "p90"), ...named(d?.p99, "p99")];
  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      icon={Route}
      title={<span className="font-mono text-sm">{operation}</span>}
      description={service}
      footer={
        <>
          <Button variant="outline" size="sm" onClick={() => router.push(`/apm/traces?service=${encodeURIComponent(service)}&operation=${encodeURIComponent(operation)}`)}>
            <Route className="h-4 w-4" /> View traces
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => router.push(`/apm/traces?service=${encodeURIComponent(service)}&operation=${encodeURIComponent(operation)}&status=error`)}
          >
            Error traces
          </Button>
          <Button size="sm" onClick={onClose}>
            Close
          </Button>
        </>
      }
    >
      <div className="grid gap-3 lg:grid-cols-3">
        <Panel title="Latency" error={s.error} loading={s.isFetching}>
          <TimeSeriesChart series={latency} unit="latency" height={200} group="op" name={(l) => l.series} colors={{ p50: "#73BF69", p90: "#F2CC0C", p99: "#F2495C" }} area={false} />
        </Panel>
        <Panel title="Throughput" error={s.error}>
          <TimeSeriesChart series={named(d?.rate, "ops/s")} unit="ops" height={200} group="op" name={(l) => l.series} />
        </Panel>
        <Panel title="Error rate" error={s.error}>
          <TimeSeriesChart series={named(d?.error_rate, "error rate")} unit="percent" height={200} group="op" name={(l) => l.series} colors={{ "error rate": "#F2495C" }} />
        </Panel>
      </div>
      <div className="mt-3">
        <TracesExplorer embedded fixedService={service} fixedOperation={operation} compact />
      </div>
    </Modal>
  );
}

function ApdexDialog({ open, onClose, service }: { open: boolean; onClose: () => void; service: string }) {
  const settings = useAPMSettings();
  const { params } = useScope();
  const qc = useQueryClient();
  const current = settings.data?.apdex_t?.[service] ?? settings.data?.default_apdex_t ?? 0.5;
  const [value, setValue] = useState<string>("");
  const [err, setErr] = useState<string>();
  const save = async () => {
    const t = Number(value || current);
    if (!(t > 0)) {
      setErr("Enter a positive number of seconds");
      return;
    }
    try {
      await api("/apm/settings", {
        method: "PUT",
        query: params,
        body: { default_apdex_t: settings.data?.default_apdex_t ?? 0.5, apdex_t: { ...(settings.data?.apdex_t ?? {}), [service]: t } },
      });
      qc.invalidateQueries({ queryKey: ["apm-settings"] });
      qc.invalidateQueries({ queryKey: ["apm-services"] });
      qc.invalidateQueries({ queryKey: ["apm-series"] });
      onClose();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="sm"
      title="Apdex threshold"
      description={`Requests faster than T are satisfied, up to 4T tolerating, slower or failed are frustrated. Current T for ${service}: ${formatSec(current)}.`}
      footer={
        <>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button size="sm" onClick={save}>
            Save
          </Button>
        </>
      }
    >
      <label className="block text-xs font-medium">Threshold T (seconds)</label>
      <Input className="mt-1" type="number" step="0.05" min="0.001" placeholder={String(current)} value={value} onChange={(e) => setValue(e.target.value)} />
      {err && <p className="mt-2 text-xs text-danger">{err}</p>}
      <p className="mt-2 text-xs text-muted-foreground">
        <Badge tone={apdexTone(0.95)}>≥ 0.94 excellent</Badge> <Badge tone={apdexTone(0.8)}>≥ 0.70 fair</Badge> <Badge tone={apdexTone(0.5)}>&lt; 0.70 poor</Badge>
      </p>
    </Modal>
  );
}
