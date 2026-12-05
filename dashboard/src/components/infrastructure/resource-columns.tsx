"use client";

// Column definitions for every inventory resource table (processes,
// services, ports, disks, interfaces, apps, Docker and Kubernetes objects).

import type { ColumnDef } from "@tanstack/react-table";
import { AppWindow, Box, Cable, Cpu, Database, Disc3, Globe, HardDrive, Layers, Network, ShipWheel, Workflow } from "lucide-react";
import type { Resource } from "@/types/api";
import { StatusBadge } from "./status";
import { Badge } from "@/components/ui";
import { cn, formatBytes, formatDuration, timeAgo, titleCase } from "@/lib/utils";

type Col = ColumnDef<Resource, unknown>;

const a = (k: string) => (r: Resource) => r.attributes?.[k] ?? "";
const dash = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : String(v));

function col(header: string, get: (r: Resource) => string, mono = false, muted = false): Col {
  return {
    header,
    accessorFn: get,
    cell: (c) => <span className={cn(mono && "font-mono text-xs", muted && "text-muted-foreground")}>{dash(c.getValue())}</span>,
  };
}

/** Bold title with a muted second line. */
function stacked(header: string, title: (r: Resource) => string, sub: (r: Resource) => string, icon?: React.ComponentType<{ className?: string }>, monoSub = false): Col {
  const Icon = icon;
  return {
    header,
    accessorFn: title,
    cell: (c) => (
      <div className="flex min-w-0 items-center gap-2.5">
        {Icon && (
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border bg-panel-2">
            <Icon className="h-3.5 w-3.5 text-muted-foreground" />
          </span>
        )}
        <div className="min-w-0">
          <div className="max-w-[320px] truncate font-medium">{dash(title(c.row.original))}</div>
          {sub(c.row.original) && <div className={cn("max-w-[320px] truncate text-[11px] text-muted-foreground", monoSub && "font-mono")}>{sub(c.row.original)}</div>}
        </div>
      </div>
    ),
  };
}

function num(header: string, get: (r: Resource) => string, warnAbove?: number): Col {
  return {
    header,
    accessorFn: (r) => Number(get(r) || 0),
    cell: (c) => {
      const v = get(c.row.original);
      return <span className={cn("tabular-nums", warnAbove !== undefined && Number(v) > warnAbove && "font-medium text-warning")}>{dash(v)}</span>;
    },
  };
}

function bytes(header: string, get: (r: Resource) => string): Col {
  return { header, accessorFn: (r) => Number(get(r) || 0), cell: (c) => <span className="tabular-nums">{Number(c.getValue()) ? formatBytes(Number(c.getValue())) : "—"}</span> };
}

function chips(header: string, get: (r: Resource) => string, max = 3): Col {
  return {
    header,
    accessorFn: get,
    cell: (c) => {
      const items = String(c.getValue() || "")
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      if (!items.length) return <span className="text-muted-foreground">—</span>;
      return (
        <div className="flex max-w-[360px] flex-wrap gap-1">
          {items.slice(0, max).map((x) => (
            <span key={x} className="rounded border border-border bg-panel-2 px-1.5 py-0.5 font-mono text-[11px]">
              {x}
            </span>
          ))}
          {items.length > max && <span className="text-[11px] text-muted-foreground">+{items.length - max}</span>}
        </div>
      );
    },
  };
}

function badge(header: string, get: (r: Resource) => string, tone: (v: string) => "success" | "warning" | "danger" | "info" | "neutral" | "accent" = () => "neutral"): Col {
  return {
    header,
    accessorFn: get,
    cell: (c) => {
      const v = String(c.getValue() || "");
      return v ? <Badge tone={tone(v)}>{v}</Badge> : <span className="text-muted-foreground">—</span>;
    },
  };
}

function since(header: string, get: (r: Resource) => string): Col {
  return {
    header,
    accessorFn: (r) => {
      const v = get(r);
      const t = /^\d+$/.test(v) ? Number(v) * (v.length > 11 ? 1 : 1000) : new Date(v).getTime();
      return Number.isFinite(t) ? t : 0;
    },
    cell: (c) => {
      const t = Number(c.getValue());
      if (!t) return <span className="text-muted-foreground">—</span>;
      return (
        <span className="whitespace-nowrap text-xs text-muted-foreground" title={new Date(t).toLocaleString()}>
          {formatDuration((Date.now() - t) / 1000)}
        </span>
      );
    },
  };
}

const state: Col = { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue()) || undefined} /> };
const seen: Col = { header: "Last seen", accessorKey: "last_seen", cell: (c) => <span className="whitespace-nowrap text-xs text-muted-foreground">{timeAgo(String(c.getValue()))}</span> };
const typeIcon: Record<string, React.ComponentType<{ className?: string }>> = {
  filesystem: HardDrive,
  disk: Disc3,
  container_runtime: Workflow,
  application_service: AppWindow,
  k8s_deployment: Layers,
  k8s_statefulset: Database,
  k8s_daemonset: Cpu,
  k8s_job: Workflow,
};

function typed(header: string, title: (r: Resource) => string, sub: (r: Resource) => string): Col {
  return {
    header,
    accessorFn: title,
    cell: (c) => {
      const r = c.row.original;
      const Icon = typeIcon[r.type] ?? Box;
      return (
        <div className="flex min-w-0 items-center gap-2.5">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border bg-panel-2">
            <Icon className="h-3.5 w-3.5 text-muted-foreground" />
          </span>
          <div className="min-w-0">
            <div className="max-w-[320px] truncate font-medium">{dash(title(r))}</div>
            <div className="max-w-[320px] truncate text-[11px] text-muted-foreground">{sub(r)}</div>
          </div>
        </div>
      );
    },
  };
}

const protoTone = (v: string) => (v.startsWith("tcp") ? "info" : v.startsWith("udp") ? "accent" : "neutral");
const procTone = (v: string) => (/running|^r$/i.test(v) ? "success" : /zombie|^z$/i.test(v) ? "danger" : /stop|^t$/i.test(v) ? "warning" : "neutral");

export const columns = {
  process: [
    stacked("Process", (r) => r.name, a("process.executable.path"), Cpu, true),
    col("PID", a("process.pid"), true),
    col("Parent", a("process.parent_pid"), true, true),
    badge("User", a("process.owner"), (v) => (v === "root" ? "warning" : "neutral")),
    badge("Status", a("process.status"), procTone),
    since("Running for", a("process.start_time")),
  ] as Col[],
  service: [
    stacked("Service", (r) => r.name, a("service.description")),
    state,
    badge("Sub-state", a("service.sub_state"), (v) => (v === "running" ? "success" : v === "failed" ? "danger" : "neutral")),
    badge("Boot", a("service.enabled"), (v) => (v === "enabled" ? "info" : "neutral")),
    col("PID", a("process.pid"), true),
    num("Restarts", a("service.restart_count"), 0),
    since("Up for", a("service.started_at")),
    col("Manager", a("service.manager"), false, true),
  ] as Col[],
  port: [
    {
      header: "Port",
      accessorFn: (r) => Number(a("network.local.port")(r) || 0),
      cell: (c) => (
        <div className="flex items-center gap-2">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border bg-panel-2">
            <Cable className="h-3.5 w-3.5 text-muted-foreground" />
          </span>
          <span className="font-mono text-sm font-semibold tabular-nums">{a("network.local.port")(c.row.original)}</span>
        </div>
      ),
    },
    badge("Protocol", a("network.transport"), protoTone),
    {
      header: "Bind address",
      accessorFn: a("network.local.address"),
      cell: (c) => {
        const v = String(c.getValue() || "");
        const pub = v === "0.0.0.0" || v === "::" || v === "*";
        const local = v.startsWith("127.") || v === "::1" || v === "localhost";
        return (
          <span className="flex items-center gap-2">
            <span className="font-mono text-xs">{v || "—"}</span>
            {pub && (
              <Badge tone="warning">
                <Globe className="h-3 w-3" /> all interfaces
              </Badge>
            )}
            {local && <Badge tone="success">loopback</Badge>}
          </span>
        );
      },
    },
    stacked("Process", a("process.executable.name"), (r) => (a("process.pid")(r) ? `pid ${a("process.pid")(r)}` : "")),
    seen,
  ] as Col[],
  disk: [
    typed("Mount / device", (r) => a("mountpoint")(r) || r.name, (r) => [a("device")(r), a("disk.label")(r)].filter(Boolean).join(" · ") || titleCase(r.type)),
    badge("Type", (r) => (r.type === "disk" ? "disk" : a("type")(r)), (v) => (v === "disk" ? "accent" : "info")),
    bytes("Size", (r) => a("total_bytes")(r) || a("size_bytes")(r)),
    chips("Options", a("options"), 3),
    col("Vendor / serial", (r) => [a("vendor")(r), a("disk.serial")(r)].filter(Boolean).join(" · "), true, true),
    state,
  ] as Col[],
  network: [
    stacked("Interface", (r) => r.name, a("mac"), Network, true),
    state,
    chips("Addresses", a("addresses"), 4),
    col("MTU", a("mtu"), true),
    chips("Flags", a("flags"), 4),
  ] as Col[],
  app: [
    typed("Application", (r) => r.name, (r) => titleCase(r.type)),
    badge("Kind", (r) => a("app.kind")(r) || a("runtime.name")(r), () => "info"),
    col("Version", (r) => a("app.version")(r) || a("runtime.version")(r), true),
    badge("Deployment", a("app.deployment"), () => "neutral"),
    chips("Ports", a("app.ports"), 4),
    { header: "Coverage", accessorFn: (r: Resource) => a("integration.status")(r) || a("runtime.status")(r), cell: (c) => <StatusBadge status={String(c.getValue()) || undefined} /> } as Col,
  ] as Col[],
  container: [
    stacked("Container", (r) => r.name, (r) => `${a("container.id")(r).slice(0, 12)} · ${a("container.image.name")(r)}`, Box),
    state,
    { header: "Health", accessorFn: a("container.health"), cell: (c) => <StatusBadge status={String(c.getValue()) || undefined} /> } as Col,
    num("Restarts", a("container.restart_count"), 0),
    col("Compose", (r) => [a("compose.project")(r), a("compose.service")(r)].filter(Boolean).join(" / ")),
    chips("Ports", a("container.ports"), 2),
    since("Up for", a("container.started_at")),
  ] as Col[],
  compose: [
    stacked("Project", (r) => r.name, a("compose.working_dir"), Layers, true),
    state,
    num("Services", a("compose.services")),
    num("Containers", a("compose.containers")),
    num("Running", a("compose.running")),
  ] as Col[],
  image: [
    stacked("Image", (r) => a("image.tags")(r) || r.name, (r) => a("image.id")(r).replace("sha256:", "").slice(0, 12), Disc3, true),
    bytes("Size", a("image.size_bytes")),
    num("Containers", a("image.containers")),
    since("Created", a("image.created")),
  ] as Col[],
  volume: [stacked("Volume", (r) => r.name, a("volume.mountpoint"), HardDrive, true), badge("Driver", a("volume.driver"), () => "info"), col("Compose", a("compose.project"))] as Col[],
  dockerNetwork: [
    stacked("Network", (r) => r.name, (r) => a("network.id")(r).slice(0, 12), Network, true),
    badge("Driver", a("network.driver"), () => "info"),
    badge("Scope", a("network.scope"), () => "neutral"),
    badge("Internal", a("network.internal"), (v) => (v === "true" ? "warning" : "neutral")),
    col("Compose", a("compose.project")),
  ] as Col[],
  k8sCluster: [stacked("Cluster", a("k8s.cluster.name"), a("k8s.cluster.uid"), ShipWheel, true), badge("Version", a("k8s.version"), () => "info"), state, seen] as Col[],
  k8sNode: [
    stacked("Node", (r) => r.name, a("k8s.cluster.name"), Cpu),
    state,
    badge("Role", a("k8s.node.role"), (v) => (v.includes("control") ? "accent" : "neutral")),
    col("Kubelet", a("k8s.node.kubelet_version"), true),
    col("CPU", a("k8s.node.cpu.allocatable"), true),
    col("Memory", a("k8s.node.memory.allocatable"), true),
    badge("Pressure", a("k8s.node.pressure"), (v) => (v && v !== "none" ? "danger" : "success")),
  ] as Col[],
  k8sNamespace: [stacked("Namespace", (r) => r.name, a("k8s.cluster.name"), Layers), state, seen] as Col[],
  k8sPod: [
    stacked("Pod", a("k8s.pod.name"), (r) => `${a("k8s.namespace.name")(r)}${a("k8s.owner")(r) ? ` · ${a("k8s.owner")(r)}` : ""}`, Box),
    state,
    badge("Phase", a("k8s.pod.phase"), (v) => (v === "Running" ? "success" : v === "Pending" ? "warning" : v === "Failed" ? "danger" : v === "Succeeded" ? "info" : "neutral")),
    num("Restarts", a("k8s.pod.restarts"), 0),
    col("Node", a("k8s.node.name")),
    seen,
  ] as Col[],
  k8sWorkload: [
    typed("Workload", (r) => r.name, (r) => `${r.type.replace("k8s_", "")} · ${a("k8s.namespace.name")(r)}`),
    state,
    {
      header: "Ready",
      accessorFn: (r: Resource) => Number(a("k8s.replicas.ready")(r) || a("k8s.daemonset.ready")(r) || 0),
      cell: (c) => {
        const r = c.row.original;
        const ready = Number(a("k8s.replicas.ready")(r) || a("k8s.daemonset.ready")(r) || 0);
        const desired = Number(a("k8s.replicas.desired")(r) || a("k8s.daemonset.desired")(r) || 0);
        const ok = desired === 0 || ready >= desired;
        return (
          <div className="w-28">
            <div className={cn("text-xs tabular-nums", !ok && "text-warning")}>
              {ready}/{desired}
            </div>
            <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-muted">
              <div className={cn("h-full rounded-full", ok ? "bg-success" : "bg-warning")} style={{ width: `${desired ? Math.min(100, (ready / desired) * 100) : 100}%` }} />
            </div>
          </div>
        );
      },
    },
    num("Available", a("k8s.replicas.available")),
    num("Updated", a("k8s.replicas.updated")),
  ] as Col[],
};
