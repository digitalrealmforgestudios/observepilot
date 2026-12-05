import { formatBits, formatBytes, formatDuration, formatLatency, formatNumber, formatPercent } from "@/lib/utils";

export type Unit = "percent" | "percent0" | "bytes" | "bytesRate" | "bits" | "number" | "ops" | "seconds" | "latency" | "cores" | "count";

export type Formatter = (v: number) => string;

export function formatterFor(unit?: Unit | Formatter): Formatter {
  if (typeof unit === "function") return unit;
  switch (unit) {
    case "percent":
      return (v) => formatPercent(v);
    case "percent0":
      return (v) => formatPercent(v, 0);
    case "bytes":
      return (v) => formatBytes(v);
    case "bytesRate":
      return (v) => formatBytes(v, "/s");
    case "bits":
      return (v) => formatBits(v);
    case "ops":
      return (v) => `${formatNumber(v)}/s`;
    case "seconds":
      return (v) => formatDuration(v);
    case "latency":
      return (v) => formatLatency(v);
    case "cores":
      return (v) => `${formatNumber(v)} cores`;
    case "count":
      return (v) => formatNumber(Math.round(v));
    default:
      return (v) => formatNumber(v);
  }
}

/** Short axis labels (no trailing decimals noise). */
export function axisFormatterFor(unit?: Unit | Formatter): Formatter {
  if (typeof unit === "function") return unit;
  switch (unit) {
    case "percent":
    case "percent0":
      return (v) => `${Math.round(v * 100)}%`;
    case "bytes":
      return (v) => formatBytes(v).replace(/\.\d+ /, " ");
    case "bytesRate":
      return (v) => formatBytes(v, "/s").replace(/\.\d+ /, " ");
    default:
      return formatterFor(unit);
  }
}
