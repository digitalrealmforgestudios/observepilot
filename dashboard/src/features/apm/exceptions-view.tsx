"use client";

// Exceptions grouped by service and type (span events "exception"), with
// links to example traces carrying the stack trace.

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { AlertOctagon, Bug } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { Badge, EmptyState, ErrorBox, Select, Skeleton } from "@/components/ui";
import { useAPMServices, useExceptions } from "@/lib/api/apm";
import type { APMException } from "@/types/apm";
import { timeAgo } from "@/lib/utils";
import { AnalyzeButton } from "@/features/assistant/assistant-panel";
import { APMNav } from "./apm-nav";
import { formatCount, serviceColor } from "./utils";

export function ExceptionsTable({ service }: { service?: string }) {
  const router = useRouter();
  const ex = useExceptions(service);
  const columns = useMemo<ColumnDef<APMException, unknown>[]>(
    () => [
      {
        accessorKey: "type",
        header: "Exception",
        cell: ({ getValue }) => (
          <span className="flex items-center gap-2 font-mono text-xs font-medium text-danger">
            <Bug className="h-3.5 w-3.5" /> {getValue() as string}
          </span>
        ),
      },
      ...(service
        ? []
        : [
            {
              accessorKey: "service",
              header: "Service",
              cell: ({ getValue }: { getValue: () => unknown }) => (
                <span className="flex items-center gap-2">
                  <span className="h-2.5 w-2.5 rounded-sm" style={{ background: serviceColor(getValue() as string) }} />
                  {getValue() as string}
                </span>
              ),
            } as ColumnDef<APMException, unknown>,
          ]),
      { accessorKey: "operation", header: "Operation", cell: ({ getValue }) => <span className="font-mono text-xs">{(getValue() as string) || "—"}</span> },
      { accessorKey: "count", header: "Count", cell: ({ getValue }) => <Badge tone="danger">{formatCount(getValue() as number)}</Badge> },
      { accessorKey: "last_seen", header: "Last seen", cell: ({ getValue }) => <span className="text-xs text-muted-foreground">{getValue() ? timeAgo(getValue() as string) : "—"}</span> },
      { id: "ai", header: "", cell: ({ row }) => <AnalyzeButton size="xs" label="Analyze" target={{ kind: "exception", id: `${row.original.service}|${row.original.type}`, label: `${row.original.type} in ${row.original.service}` }} /> },
    ],
    [service],
  );
  if (ex.error) return <ErrorBox error={ex.error} />;
  if (ex.isLoading) return <Skeleton className="h-48" />;
  if (!ex.data?.length)
    return (
      <EmptyState title="No exceptions recorded" icon={AlertOctagon}>
        Exceptions are span events named <span className="font-mono">exception</span> (recorded by OpenTelemetry instrumentation or <span className="font-mono">span.recordException()</span>).
      </EmptyState>
    );
  return (
    <div className="panel p-3">
      <DataTable
        data={ex.data}
        columns={columns}
        searchPlaceholder="Filter exceptions…"
        initialSort={[{ id: "count", desc: true }]}
        onRowClick={(r) =>
          router.push(`/apm/traces?service=${encodeURIComponent(r.service)}${r.operation ? `&operation=${encodeURIComponent(r.operation)}` : ""}&exception=${encodeURIComponent(r.type)}`)
        }
      />
    </div>
  );
}

export function ExceptionsView() {
  const services = useAPMServices();
  const [svc, setSvc] = useState("");
  return (
    <>
      <PageHeader
        title="Exceptions"
        icon={AlertOctagon}
        description="Exceptions thrown by your applications, grouped by service and type. Open a group to see example traces with the stack trace."
        actions={
          <Select value={svc} onChange={(e) => setSvc(e.target.value)} className="h-8 text-xs" aria-label="Service">
            <option value="">All services</option>
            {(services.data ?? []).map((s) => (
              <option key={s.name}>{s.name}</option>
            ))}
          </Select>
        }
      />
      <APMNav />
      <ExceptionsTable service={svc || undefined} />
    </>
  );
}
