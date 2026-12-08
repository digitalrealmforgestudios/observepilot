// Shared helpers of the APM pages.

import { PALETTE } from "@/components/charts/echarts";

/** Nanoseconds → "12.3 ms", "1.24 s", "830 µs". */
export function formatNs(ns: number | undefined | null): string {
  if (ns === undefined || ns === null || !Number.isFinite(ns)) return "—";
  if (ns >= 60e9) return `${(ns / 60e9).toFixed(1)} min`;
  if (ns >= 1e9) return `${(ns / 1e9).toFixed(ns >= 10e9 ? 1 : 2)} s`;
  if (ns >= 1e6) return `${(ns / 1e6).toFixed(ns >= 100e6 ? 0 : ns >= 10e6 ? 1 : 2)} ms`;
  if (ns >= 1e3) return `${(ns / 1e3).toFixed(ns >= 100e3 ? 0 : 1)} µs`;
  return `${Math.round(ns)} ns`;
}

/** Seconds → latency string. */
export function formatSec(s: number | undefined | null): string {
  if (s === undefined || s === null || !Number.isFinite(s)) return "—";
  return formatNs(s * 1e9);
}

export function formatRate(v: number | undefined | null): string {
  if (v === undefined || v === null || !Number.isFinite(v)) return "—";
  if (v >= 1000) return `${(v / 1000).toFixed(1)}k/s`;
  if (v >= 10) return `${v.toFixed(0)}/s`;
  if (v >= 1) return `${v.toFixed(1)}/s`;
  if (v > 0) return `${(v * 60).toFixed(1)}/min`;
  return "0/s";
}

export function formatPct(v: number | undefined | null, digits = 2): string {
  if (v === undefined || v === null || !Number.isFinite(v)) return "—";
  return `${(v * 100).toFixed(v === 0 ? 0 : digits)}%`;
}

export function formatCount(v: number | undefined | null): string {
  if (v === undefined || v === null || !Number.isFinite(v)) return "—";
  if (v >= 1e9) return `${(v / 1e9).toFixed(1)}B`;
  if (v >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return `${Math.round(v)}`;
}

/** Stable colour per service name (flamegraph, waterfall, map). */
const SERVICE_COLORS = [...PALETTE, "#E0752D", "#6ED0E0", "#EF843C", "#1F78C1", "#BA43A9", "#705DA0", "#508642", "#CCA300"];
export function serviceColor(name: string): string {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return SERVICE_COLORS[h % SERVICE_COLORS.length];
}

export function apdexTone(v: number): "success" | "warning" | "danger" | "neutral" {
  if (!Number.isFinite(v) || v === 0) return "neutral";
  if (v >= 0.94) return "success";
  if (v >= 0.7) return "warning";
  return "danger";
}

export function errorTone(v: number): "success" | "warning" | "danger" {
  if (v >= 0.05) return "danger";
  if (v >= 0.01) return "warning";
  return "success";
}

/** Window in ISO strings for the global time range. */
export function windowFor(rangeSeconds: number): { start: string; end: string } {
  const end = new Date();
  return { start: new Date(end.getTime() - rangeSeconds * 1000).toISOString(), end: end.toISOString() };
}

export function attrString(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "string") return v;
  return JSON.stringify(v);
}

/** Short trace ID for display. */
export function shortId(id: string, n = 8): string {
  return id.length > n ? id.slice(0, n) : id;
}
