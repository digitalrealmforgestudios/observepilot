// Helpers to turn Platform API metric series into panel values, plus the
// MetricsQL queries used by the dashboards (metric names follow the agent's
// OpenTelemetry names with dots converted to underscores).

import { promEscape } from "@/lib/utils";
import type { MetricSeries } from "@/types/api";

export function lastValue(series?: MetricSeries[]): number | undefined {
  if (!series?.length) return undefined;
  let best: [number, number] | undefined;
  for (const s of series) {
    const p = s.points.at(-1);
    if (p && (!best || p[0] > best[0])) best = p;
  }
  return best?.[1];
}

/** Last value of each series keyed by one label (e.g. host_id). */
export function lastByLabel(series: MetricSeries[] | undefined, label: string): Record<string, number> {
  const out: Record<string, number> = {};
  for (const s of series ?? []) {
    const k = s.labels[label];
    const p = s.points.at(-1);
    if (k !== undefined && p) out[k] = p[1];
  }
  return out;
}

/** Points of each series keyed by one label. */
export function pointsByLabel(series: MetricSeries[] | undefined, label: string): Record<string, [number, number][]> {
  const out: Record<string, [number, number][]> = {};
  for (const s of series ?? []) {
    const k = s.labels[label];
    if (k !== undefined) out[k] = s.points;
  }
  return out;
}

export function values(series?: MetricSeries[]): number[] {
  return (series ?? []).flatMap((s) => s.points.map((p) => p[1]));
}

export function stats(points: [number, number][]): { min?: number; max?: number; avg?: number; last?: number } {
  if (!points.length) return {};
  let min = Infinity;
  let max = -Infinity;
  let sum = 0;
  for (const [, v] of points) {
    if (v < min) min = v;
    if (v > max) max = v;
    sum += v;
  }
  return { min, max, avg: sum / points.length, last: points.at(-1)?.[1] };
}

/** Change between the first and last point of the first series. */
export function delta(series?: MetricSeries[]): number | undefined {
  const pts = series?.[0]?.points;
  if (!pts || pts.length < 2) return undefined;
  return pts[pts.length - 1][1] - pts[0][1];
}

// ── Query builders ────────────────────────────────────────────────────────

/** Whole block devices only: skip partitions, loop and RAM devices (avoids double counting). */
const WHOLE_DISK = 'device!~"loop.*|ram.*|zram.*|dm-.*|(s|v|xv|h)d[a-z]+[0-9]+|nvme[0-9]+n[0-9]+p[0-9]+|mmcblk[0-9]+p[0-9]+|disk[0-9]+s[0-9]+"';

const sel = (hostId?: string, extra = "") => {
  const parts = [hostId ? `host_id="${promEscape(hostId)}"` : "", extra].filter(Boolean);
  return parts.length ? `{${parts.join(",")}}` : "";
};

/** Queries for one host (server detail). `w` is the rate window. */
export function hostQueries(hostId: string, w: string) {
  const s = (extra = "") => sel(hostId, extra);
  return {
    cpuBusy: `avg(system_cpu_busy${s()})`,
    cpuByState: `avg by (state) (system_cpu_utilization${s('state!="idle"')})`,
    cpuCores: `max by (cpu) (system_cpu_core_utilization${s()})`,
    cpuCount: `max(system_cpu_logical_count${s()})`,
    cpuFreq: `avg(system_cpu_frequency${s()})`,
    load: `max by (__name__) ({__name__=~"system_cpu_load_average_(1m|5m|15m)",host_id="${promEscape(hostId)}"})`,
    memUtil: `max(system_memory_utilization${s()})`,
    memByState: `max by (state) (system_memory_usage${s()})`,
    memLimit: `max(system_memory_limit${s()})`,
    memAvailable: `max(system_memory_available${s()})`,
    swapUtil: `max(system_paging_utilization${s()})`,
    swapUsage: `max by (state) (system_paging_usage${s()})`,
    swapLimit: `max(system_paging_limit${s()})`,
    uptime: `max(system_uptime${s()})`,
    processes: `max(system_processes_count${s()})`,
    fsUtil: `max by (mountpoint) (system_filesystem_utilization${s()})`,
    fsUsage: `max by (mountpoint) (system_filesystem_usage${s('state="used"')})`,
    fsLimit: `max by (mountpoint) (system_filesystem_limit${s()})`,
    inodes: `max by (mountpoint) (system_filesystem_inodes_utilization${s()})`,
    diskRead: `sum by (device) (rate(system_disk_io${s(`direction="read",${WHOLE_DISK}`)}[${w}]))`,
    diskWrite: `sum by (device) (rate(system_disk_io${s(`direction="write",${WHOLE_DISK}`)}[${w}]))`,
    diskIops: `sum by (direction) (rate(system_disk_operations${s(WHOLE_DISK)}[${w}]))`,
    diskLatency: `sum by (direction) (rate(system_disk_operation_time${s(WHOLE_DISK)}[${w}])) / clamp_min(sum by (direction) (rate(system_disk_operations${s(WHOLE_DISK)}[${w}])), 0.001)`,
    diskBusy: `max by (device) (rate(system_disk_io_time${s(WHOLE_DISK)}[${w}]))`,
    diskTotalRead: `sum(rate(system_disk_io${s(`direction="read",${WHOLE_DISK}`)}[${w}]))`,
    diskTotalWrite: `sum(rate(system_disk_io${s(`direction="write",${WHOLE_DISK}`)}[${w}]))`,
    netRx: `sum by (device) (rate(system_network_io${s('direction="receive",device!~"lo|lo0"')}[${w}]))`,
    netTx: `sum by (device) (rate(system_network_io${s('direction="transmit",device!~"lo|lo0"')}[${w}]))`,
    netTotalRx: `sum(rate(system_network_io${s('direction="receive",device!~"lo|lo0"')}[${w}]))`,
    netTotalTx: `sum(rate(system_network_io${s('direction="transmit",device!~"lo|lo0"')}[${w}]))`,
    netPackets: `sum by (direction) (rate(system_network_packets${s('device!~"lo|lo0"')}[${w}]))`,
    netErrors: `sum by (direction) (rate(system_network_errors${s()}[${w}])) + sum by (direction) (rate(system_network_dropped${s()}[${w}]))`,
    tcpStates: `sum by (state) (system_network_connections${s('protocol="tcp"')})`,
    tcpEstablished: `sum(system_network_connections${s('protocol="tcp",state="established"')})`,
    topProcCpu: `topk(10, sum by (process_executable_name) (process_cpu_utilization${s()}))`,
    topProcMem: `topk(10, sum by (process_executable_name) (process_memory_usage${s()}))`,
    servicesFailed: `sum(system_service_failed${s()})`,
    servicesActive: `sum(system_service_active${s()})`,
    failedServices: `max by (service_name) (system_service_failed${s()}) > 0`,
    serviceMem: `topk(10, max by (service_name) (system_service_memory_usage${s()}))`,
    containerCpu: `topk(10, sum by (container_name) (container_cpu_utilization${s()}))`,
    containerMem: `topk(10, sum by (container_name) (container_memory_usage${s()}))`,
    containersRunning: `sum(container_up${s()})`,
    agentCpu: `max(observepilot_agent_cpu_utilization${s()}) / 100`,
    agentRss: `max(observepilot_agent_memory_rss${s()})`,
    agentQueue: `max(observepilot_agent_queue_bytes${s()})`,
  };
}

/** Fleet-wide queries (overview and infrastructure list), grouped by host. */
export function fleetQueries(w: string) {
  return {
    cpuByHost: `avg by (host_id, host_name) (system_cpu_busy)`,
    memByHost: `max by (host_id, host_name) (system_memory_utilization)`,
    diskByHost: `max by (host_id, host_name) (system_filesystem_utilization)`,
    loadByHost: `max by (host_id, host_name) (system_cpu_load_average_1m)`,
    cpuCountByHost: `max by (host_id) (system_cpu_logical_count)`,
    memLimitByHost: `max by (host_id) (system_memory_limit)`,
    uptimeByHost: `max by (host_id) (system_uptime)`,
    netRxByHost: `sum by (host_id, host_name) (rate(system_network_io{direction="receive",device!~"lo|lo0"}[${w}]))`,
    netTxByHost: `sum by (host_id, host_name) (rate(system_network_io{direction="transmit",device!~"lo|lo0"}[${w}]))`,
    fleetCpu: `avg(system_cpu_busy)`,
    fleetMem: `avg(system_memory_utilization)`,
    fleetDisk: `max(system_filesystem_utilization)`,
    fleetNetRx: `sum(rate(system_network_io{direction="receive",device!~"lo|lo0"}[${w}]))`,
    fleetNetTx: `sum(rate(system_network_io{direction="transmit",device!~"lo|lo0"}[${w}]))`,
    fleetDiskRead: `sum(rate(system_disk_io{direction="read",${WHOLE_DISK}}[${w}]))`,
    fleetDiskWrite: `sum(rate(system_disk_io{direction="write",${WHOLE_DISK}}[${w}]))`,
    fleetTcp: `sum by (state) (system_network_connections{protocol="tcp"})`,
    fleetCores: `sum(system_cpu_logical_count)`,
    fleetMemTotal: `sum(system_memory_limit)`,
    fleetMemUsed: `sum(system_memory_limit) - sum(system_memory_available)`,
    containersUp: `sum(container_up)`,
    containerCpuTop: `topk(8, sum by (container_name, host_name) (container_cpu_utilization))`,
    containerMemTop: `topk(8, sum by (container_name, host_name) (container_memory_usage))`,
    failedServices: `sum(system_service_failed)`,
    agentDropped: `sum(observepilot_agent_dropped_queue) + sum(observepilot_agent_dropped_export)`,
  };
}
