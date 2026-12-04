"use client";

import { Select } from "@/components/ui";

export const RANGES = ["15m", "1h", "6h", "24h", "7d"] as const;
export type Range = (typeof RANGES)[number];

export function rangeSeconds(r: string): number {
  const n = parseInt(r, 10);
  if (r.endsWith("m")) return n * 60;
  if (r.endsWith("h")) return n * 3600;
  if (r.endsWith("d")) return n * 86400;
  return 3600;
}

export function TimeRange({ value, onChange }: { value: string; onChange: (v: Range) => void }) {
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value as Range)} aria-label="Time range">
      {RANGES.map((r) => (
        <option key={r} value={r}>
          Last {r}
        </option>
      ))}
    </Select>
  );
}
