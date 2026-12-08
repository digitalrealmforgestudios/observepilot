import { formatterFor, type Formatter, type Unit } from "@/lib/units";

/** Maps dashboard units (incl. imported Grafana ones) to formatters. */
export function panelFormatter(unit?: string, decimals?: number): Formatter | Unit {
  const fix = (v: number) => (decimals !== undefined ? v.toFixed(decimals) : String(Math.round(v * 100) / 100));
  const latency = formatterFor("latency");
  switch (unit) {
    case "percent100":
      return (v) => `${fix(v)}%`;
    case "ms":
      return (v) => latency(v / 1e3);
    case "us":
      return (v) => latency(v / 1e6);
    case "ns":
      return (v) => latency(v / 1e9);
    case undefined:
    case "":
    case "number":
      return decimals !== undefined ? (v) => fix(v) : "number";
    default:
      return unit as Unit;
  }
}

export const UNIT_OPTIONS = [
  { id: "number", label: "Number" },
  { id: "percent", label: "Percent (0–1)" },
  { id: "percent100", label: "Percent (0–100)" },
  { id: "bytes", label: "Bytes" },
  { id: "bytesRate", label: "Bytes/s" },
  { id: "bits", label: "Bits/s" },
  { id: "ops", label: "Ops/s" },
  { id: "seconds", label: "Duration (s)" },
  { id: "latency", label: "Latency (s)" },
  { id: "ms", label: "Latency (ms)" },
  { id: "cores", label: "CPU cores" },
  { id: "count", label: "Count" },
];
