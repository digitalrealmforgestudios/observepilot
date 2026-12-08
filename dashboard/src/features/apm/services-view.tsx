"use client";

// APM services list: RED metrics (rate, errors, duration) and Apdex per
// service, computed from span metrics.

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { Activity, AlertTriangle, Boxes, Gauge, Rocket, Timer } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { StatPanel } from "@/components/panels/panel";
import { DataTable } from "@/components/tables/data-table";
import { Badge, Button, EmptyState, ErrorBox, Select, Skeleton } from "@/components/ui";
import { useAPMServices } from "@/lib/api/apm";
import type { APMService } from "@/types/apm";
import { APMNav } from "./apm-nav";
import { apdexTone, errorTone, formatCount, formatPct, formatRate, formatSec, serviceColor } from "./utils";

export function ServicesView() {
  const router = useRouter();
  const [env, setEnv] = useState("");
  const services = useAPMServices(env || undefined);
  const list = useMemo(() => services.data ?? [], [services.data]);
  const envs = useMemo(() => Array.from(new Set(list.map((s) => s.environment).filter(Boolean))) as string[], [list]);

  const totals = useMemo(() => {
    const calls = list.reduce((a, s) => a + s.calls, 0);
    const errors = list.reduce((a, s) => a + s.errors, 0);
    const rate = list.reduce((a, s) => a + s.rate, 0);
    const worst = [...list].sort((a, b) => b.p99 - a.p99)[0];
    return { calls, errors, rate, errorRate: calls ? errors / calls : 0, worst };
  }, [list]);

  const columns = useMemo<ColumnDef<APMService, unknown>[]>(
    () => [
      {
        accessorKey: "name",
        header: "Service",
        cell: ({ row }) => (
          <div className="flex items-center gap-2">
            <span className="h-2.5 w-2.5 shrink-0 rounded-sm" style={{ background: serviceColor(row.original.name) }} />
            <span className="font-medium">{row.original.name}</span>
            {row.original.environment && <Badge className="py-0 text-[10px]">{row.original.environment}</Badge>}
            {!row.original.entry_spans && (
              <span title="No server/consumer spans: metrics computed from all spans" className="text-[10px] text-muted-foreground">
                (all spans)
              </span>
            )}
          </div>
        ),
      },
      { accessorKey: "p50", header: "P50", cell: ({ getValue }) => <span className="tabular-nums">{formatSec(getValue() as number)}</span> },
      { accessorKey: "p90", header: "P90", cell: ({ getValue }) => <span className="tabular-nums">{formatSec(getValue() as number)}</span> },
      {
        accessorKey: "p99",
        header: "P99 latency",
        cell: ({ getValue }) => <span className="font-medium tabular-nums">{formatSec(getValue() as number)}</span>,
      },
      {
        accessorKey: "error_rate",
        header: "Error rate",
        cell: ({ getValue }) => {
          const v = getValue() as number;
          return <Badge tone={errorTone(v)}>{formatPct(v)}</Badge>;
        },
      },
      { accessorKey: "rate", header: "Operations/s", cell: ({ getValue }) => <span className="tabular-nums">{formatRate(getValue() as number)}</span> },
      { accessorKey: "calls", header: "Calls", cell: ({ getValue }) => <span className="tabular-nums text-muted-foreground">{formatCount(getValue() as number)}</span> },
      {
        accessorKey: "apdex",
        header: "Apdex",
        cell: ({ row }) => (
          <span title={`T = ${formatSec(row.original.apdex_t)}`}>
            <Badge tone={apdexTone(row.original.apdex)}>{row.original.apdex ? row.original.apdex.toFixed(2) : "—"}</Badge>
          </span>
        ),
      },
    ],
    [],
  );

  return (
    <>
      <PageHeader
        title="APM"
        icon={Activity}
        description="Application performance from OpenTelemetry traces: latency, errors, throughput and Apdex for every instrumented service."
        actions={
          envs.length > 0 && (
            <Select value={env} onChange={(e) => setEnv(e.target.value)} className="h-8 text-xs" aria-label="Environment">
              <option value="">All environments</option>
              {envs.map((e) => (
                <option key={e} value={e}>
                  {e}
                </option>
              ))}
            </Select>
          )
        }
      />
      <APMNav />
      {services.error && <ErrorBox error={services.error} className="mb-4" />}
      <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatPanel title="Services" icon={Boxes} value={list.length} unit="count" loading={services.isLoading} />
        <StatPanel title="Throughput" icon={Activity} display={formatRate(totals.rate)} loading={services.isLoading} />
        <StatPanel
          title="Error rate"
          icon={AlertTriangle}
          display={formatPct(totals.errorRate)}
          color={totals.errorRate >= 0.05 ? "#F2495C" : totals.errorRate >= 0.01 ? "#FF9830" : "#73BF69"}
          sub={`${formatCount(totals.errors)} errors`}
          loading={services.isLoading}
        />
        <StatPanel
          title="Slowest P99"
          icon={Timer}
          display={totals.worst ? formatSec(totals.worst.p99) : "—"}
          sub={totals.worst?.name}
          loading={services.isLoading}
        />
      </div>
      {services.isLoading ? (
        <Skeleton className="h-64" />
      ) : list.length === 0 ? (
        <EmptyState
          title="No traces received yet"
          icon={Gauge}
          action={
            <Button size="sm" onClick={() => router.push("/apm/setup")}>
              <Rocket className="h-4 w-4" /> Instrument an application
            </Button>
          }
        >
          Send OpenTelemetry traces from your applications to an ObservePilot agent (localhost:4317 / 4318) or directly to the ingest endpoint with an ingestion key. Services appear here within a minute.
        </EmptyState>
      ) : (
        <div className="panel p-3">
          <DataTable
            data={list}
            columns={columns}
            searchPlaceholder="Filter services…"
            onRowClick={(s) => router.push(`/apm/services/${encodeURIComponent(s.name)}${s.entry_spans ? "" : "?entry=false"}`)}
            initialSort={[{ id: "rate", desc: true }]}
          />
        </div>
      )}
    </>
  );
}
