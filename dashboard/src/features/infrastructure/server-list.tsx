"use client";

import { useRouter } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { ErrorBox, Skeleton } from "@/components/ui";
import { timeAgo } from "@/lib/utils";
import type { Page, Server } from "@/types/api";

const columns: ColumnDef<Server, unknown>[] = [
  { header: "Name", accessorKey: "name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
  { header: "Status", accessorKey: "status", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
  { header: "Platform", accessorKey: "platform" },
  { header: "Arch", accessorKey: "arch" },
  { header: "Agent", accessorKey: "agent_version" },
  { header: "Heartbeat", accessorKey: "last_heartbeat", cell: (c) => timeAgo(c.getValue() as string) },
  { header: "Containers", accessorFn: (s) => s.resource_counts?.container ?? 0 },
  { header: "Services", accessorFn: (s) => s.resource_counts?.system_service ?? 0 },
  { header: "Ports", accessorFn: (s) => s.resource_counts?.listening_port ?? 0 },
  { header: "K8s pods", accessorFn: (s) => s.resource_counts?.k8s_pod ?? 0 },
];

export function ServerList() {
  const router = useRouter();
  const q = useApi<Page<Server>>("/servers", { limit: 500 }, { refetchInterval: 30_000 });
  return (
    <div>
      <PageHeader title="Infrastructure" description="Every server with an ObservePilot agent. Click a server for its full resource inventory." />
      {q.error && <ErrorBox error={q.error} />}
      {q.isLoading ? <Skeleton className="h-64" /> : <DataTable data={q.data?.items ?? []} columns={columns} searchPlaceholder="Filter servers…" onRowClick={(s) => router.push(`/infrastructure/${s.id}`)} />}
    </div>
  );
}
