import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

const isNum = (v: number | undefined | null): v is number => v !== undefined && v !== null && !Number.isNaN(v) && Number.isFinite(v);

export function formatBytes(v: number | undefined | null, suffix = ""): string {
  if (!isNum(v)) return "—";
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  let n = Math.abs(v);
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  const sign = v < 0 ? "-" : "";
  return `${sign}${n.toFixed(n < 10 && i > 0 ? 2 : n < 100 && i > 0 ? 1 : 0)} ${units[i]}${suffix}`;
}

/** Bits per second, the unit network engineers expect for throughput. */
export function formatBits(bytesPerSecond: number | undefined | null): string {
  if (!isNum(bytesPerSecond)) return "—";
  const units = ["b/s", "Kb/s", "Mb/s", "Gb/s", "Tb/s"];
  let n = bytesPerSecond * 8;
  let i = 0;
  while (n >= 1000 && i < units.length - 1) {
    n /= 1000;
    i++;
  }
  return `${n.toFixed(n < 10 ? 2 : n < 100 ? 1 : 0)} ${units[i]}`;
}

/** Fraction (0..1) → percent. */
export function formatPercent(v: number | undefined | null, digits = 1): string {
  if (!isNum(v)) return "—";
  return `${(v * 100).toFixed(digits)}%`;
}

export function formatNumber(v: number | undefined | null, digits = 2): string {
  if (!isNum(v)) return "—";
  const a = Math.abs(v);
  if (a >= 1e9) return `${(v / 1e9).toFixed(1)}B`;
  if (a >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (a >= 1e4) return `${(v / 1e3).toFixed(1)}k`;
  if (Number.isInteger(v)) return String(v);
  return v.toFixed(a < 1 ? Math.max(digits, 3) : digits);
}

export function formatRate(v: number | undefined | null, unit = "/s"): string {
  if (!isNum(v)) return "—";
  return `${formatNumber(v)}${unit}`;
}

/** Seconds → "3d 4h", "12m 5s", … */
export function formatDuration(seconds: number | undefined | null): string {
  if (!isNum(seconds)) return "—";
  const s = Math.max(0, Math.floor(seconds));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

/** Seconds per operation → "1.2 ms". */
export function formatLatency(seconds: number | undefined | null): string {
  if (!isNum(seconds)) return "—";
  if (seconds >= 1) return `${seconds.toFixed(2)} s`;
  if (seconds >= 1e-3) return `${(seconds * 1e3).toFixed(seconds >= 0.1 ? 0 : 1)} ms`;
  return `${(seconds * 1e6).toFixed(0)} µs`;
}

export function timeAgo(iso?: string | null): string {
  if (!iso) return "never";
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return `${Math.round(s)}s ago`;
  if (s < 3600) return `${Math.round(s / 60)}m ago`;
  if (s < 172800) return `${Math.round(s / 3600)}h ago`;
  return `${Math.round(s / 86400)}d ago`;
}

export function labelsToString(labels?: Record<string, string>, omit: string[] = []): string {
  if (!labels) return "";
  return Object.keys(labels)
    .filter((k) => !omit.includes(k))
    .sort()
    .map((k) => `${k}=${labels[k]}`)
    .join(", ");
}

/** Escapes a value for a PromQL / MetricsQL label matcher. */
export function promEscape(v: string): string {
  return v.replace(/\\/g, "\\\\").replace(/"/g, '\\"');
}

export function titleCase(s: string): string {
  return s.replace(/[_-]+/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());
}

/** Severity level of a value against [warn, crit] thresholds. */
export function level(v: number | undefined | null, warn: number, crit: number): "ok" | "warn" | "crit" | "none" {
  if (!isNum(v)) return "none";
  if (v >= crit) return "crit";
  if (v >= warn) return "warn";
  return "ok";
}
