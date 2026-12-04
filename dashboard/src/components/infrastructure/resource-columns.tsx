"use client";

import type { ColumnDef } from "@tanstack/react-table";
import type { Resource } from "@/types/api";
import { StatusBadge } from "./status";
import { formatBytes, timeAgo } from "@/lib/utils";

const a = (k: string) => (r: Resource) => r.attributes?.[k] ?? "";

function col(header: string, get: (r: Resource) => string, mono = false): ColumnDef<Resource, unknown> {
  return {
    header,
    accessorFn: get,
    cell: (c) => <span className={mono ? "font-mono text-xs" : undefined}>{String(c.getValue() || "—")}</span>,
  };
}

const state: ColumnDef<Resource, unknown> = { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> };
const name: ColumnDef<Resource, unknown> = { header: "Name", accessorKey: "name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> };
const seen: ColumnDef<Resource, unknown> = { header: "Last seen", accessorKey: "last_seen", cell: (c) => <span className="text-muted-foreground">{timeAgo(String(c.getValue()))}</span> };

export const columns = {
  process: [col("PID", a("process.pid"), true), name, col("User", a("process.owner")), col("Status", a("process.status")), col("Started", a("process.start_time")), col("Executable", a("process.executable.path"), true)],
  service: [name, state, col("Sub", a("service.sub_state")), col("Enabled", a("service.enabled")), col("PID", a("process.pid"), true), col("Restarts", a("service.restart_count")), col("Manager", a("service.manager"))],
  port: [col("Proto", a("network.transport")), col("Address", a("network.local.address"), true), col("Port", a("network.local.port"), true), col("PID", a("process.pid"), true), col("Process", a("process.executable.name"))],
  disk: [
    { header: "Type", accessorKey: "type" } as ColumnDef<Resource, unknown>,
    name,
    col("Device", a("device"), true),
    col("FS", a("type")),
    { header: "Size", accessorFn: (r: Resource) => Number(r.attributes?.total_bytes ?? 0), cell: (c) => formatBytes(Number(c.getValue()) || undefined) } as ColumnDef<Resource, unknown>,
  ],
  network: [name, state, col("MAC", a("mac"), true), col("MTU", a("mtu")), col("Addresses", a("addresses"), true)],
  app: [
    { header: "Type", accessorKey: "type" } as ColumnDef<Resource, unknown>,
    name,
    col("Kind", (r) => a("app.kind")(r) || a("runtime.name")(r)),
    col("Deployment", a("app.deployment")),
    col("Ports", a("app.ports")),
    { header: "Coverage", accessorFn: (r: Resource) => a("integration.status")(r) || a("runtime.status")(r), cell: (c) => <StatusBadge status={String(c.getValue())} /> } as ColumnDef<Resource, unknown>,
  ],
  container: [
    col("ID", (r) => a("container.id")(r).slice(0, 12), true),
    name,
    col("Image", a("container.image.name")),
    state,
    { header: "Health", accessorFn: a("container.health"), cell: (c) => <StatusBadge status={String(c.getValue()) || undefined} /> } as ColumnDef<Resource, unknown>,
    col("Restarts", a("container.restart_count")),
    col("Compose", (r) => [a("compose.project")(r), a("compose.service")(r)].filter(Boolean).join("/")),
    col("Log driver", a("container.log_driver")),
    seen,
  ],
  compose: [name, state, col("Services", a("compose.services")), col("Containers", a("compose.containers")), col("Running", a("compose.running")), col("Working dir", a("compose.working_dir"), true)],
  image: [name, col("ID", (r) => a("image.id")(r).replace("sha256:", "").slice(0, 12), true), { header: "Size", accessorFn: (r: Resource) => Number(r.attributes?.["image.size_bytes"] ?? 0), cell: (c) => formatBytes(Number(c.getValue())) } as ColumnDef<Resource, unknown>, col("Containers", a("image.containers"))],
  volume: [name, col("Driver", a("volume.driver")), col("Compose", a("compose.project")), col("Mountpoint", a("volume.mountpoint"), true)],
  dockerNetwork: [name, col("ID", (r) => a("network.id")(r).slice(0, 12), true), col("Driver", a("network.driver")), col("Scope", a("network.scope")), col("Compose", a("compose.project"))],
  k8sCluster: [col("Cluster", a("k8s.cluster.name")), col("Version", a("k8s.version")), col("UID", a("k8s.cluster.uid"), true), state],
  k8sNode: [name, state, col("Role", a("k8s.node.role")), col("Kubelet", a("k8s.node.kubelet_version")), col("CPU", a("k8s.node.cpu.allocatable")), col("Memory", a("k8s.node.memory.allocatable")), col("Pressure", a("k8s.node.pressure")), col("Cluster", a("k8s.cluster.name"))],
  k8sNamespace: [name, state, col("Cluster", a("k8s.cluster.name"))],
  k8sPod: [col("Namespace", a("k8s.namespace.name")), col("Pod", a("k8s.pod.name")), state, col("Phase", a("k8s.pod.phase")), col("Restarts", a("k8s.pod.restarts")), col("Node", a("k8s.node.name")), col("Workload", a("k8s.owner"))],
  k8sWorkload: [
    col("Namespace", a("k8s.namespace.name")),
    { header: "Kind", accessorFn: (r: Resource) => r.type.replace("k8s_", "") } as ColumnDef<Resource, unknown>,
    name,
    state,
    col("Desired", (r) => a("k8s.replicas.desired")(r) || a("k8s.daemonset.desired")(r)),
    col("Ready", (r) => a("k8s.replicas.ready")(r) || a("k8s.daemonset.ready")(r)),
    col("Available", a("k8s.replicas.available")),
  ],
};
