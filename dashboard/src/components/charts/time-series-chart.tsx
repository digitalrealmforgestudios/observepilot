"use client";

import { useMemo, useState } from "react";
import { ChartNoAxesCombined } from "lucide-react";
import type { MetricSeries } from "@/types/api";
import { labelsToString, cn } from "@/lib/utils";
import { stats } from "@/lib/metrics";
import { axisFormatterFor, formatterFor, type Formatter, type Unit } from "@/lib/units";
import { PALETTE, baseTooltip, useEChart } from "./echarts";

export interface Threshold {
  value: number;
  color: string;
  label?: string;
}

export interface TimeSeriesChartProps {
  series: MetricSeries[];
  height?: number;
  /** Unit of the values (or a custom formatter). */
  unit?: Unit | Formatter;
  /** @deprecated use unit */
  format?: Formatter;
  stacked?: boolean;
  /** Fill the area under the lines (default: on for ≤ 3 series). */
  area?: boolean;
  type?: "line" | "bar";
  /** Legend placement: compact list, Grafana-style table with stats, or none. */
  legend?: "list" | "table" | "none";
  /** Series name from its labels (default: all labels). */
  name?: (labels: Record<string, string>) => string;
  /** Fixed colours per series name. */
  colors?: Record<string, string>;
  thresholds?: Threshold[];
  min?: number;
  max?: number;
  /** Charts with the same group share their crosshair / tooltip. */
  group?: string;
  emptyText?: string;
}

/** Grafana-like time-series panel body (Apache ECharts). */
export function TimeSeriesChart({
  series,
  height = 240,
  unit,
  format,
  stacked = false,
  area,
  type = "line",
  legend,
  name,
  colors,
  thresholds,
  min,
  max,
  group,
  emptyText = "No data in this time range",
}: TimeSeriesChartProps) {
  const fmt = useMemo(() => format ?? formatterFor(unit), [format, unit]);
  const axisFmt = useMemo(() => (format ? format : axisFormatterFor(unit)), [format, unit]);
  const [hidden, setHidden] = useState<Set<string>>(new Set());

  const named = useMemo(
    () =>
      series
        .map((s) => ({ name: (name ? name(s.labels) : labelsToString(s.labels)) || "value", points: s.points, stats: stats(s.points) }))
        .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
        // Colours follow the sorted order so they stay stable across refreshes.
        .map((s, i) => ({ ...s, color: colors?.[s.name] ?? PALETTE[i % PALETTE.length] })),
    [series, name, colors],
  );
  const visible = named.filter((s) => !hidden.has(s.name));
  const legendMode = legend ?? (named.length > 1 ? "list" : "none");
  const fill = area ?? (stacked || named.length <= 3);

  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      animation: false,
      color: visible.map((s) => s.color),
      grid: { left: 8, right: 12, top: 10, bottom: 4, containLabel: true },
      tooltip: {
        ...baseTooltip(c),
        trigger: "axis",
        axisPointer: { type: "line", lineStyle: { color: c.muted, type: "dashed", width: 1 } },
        order: "valueDesc",
        valueFormatter: (v: number) => (v === null || v === undefined ? "—" : fmt(v)),
      },
      xAxis: {
        type: "time",
        axisLine: { lineStyle: { color: c.border } },
        axisTick: { show: false },
        axisLabel: { color: c.muted, fontSize: 10, hideOverlap: true },
        splitLine: { show: false },
      },
      yAxis: {
        type: "value",
        min,
        max,
        splitNumber: 4,
        axisLabel: { color: c.muted, fontSize: 10, formatter: (v: number) => axisFmt(v) },
        splitLine: { lineStyle: { color: c.grid } },
      },
      series: visible.map((s, i) => ({
        name: s.name,
        type,
        showSymbol: false,
        symbolSize: 4,
        smooth: 0.15,
        sampling: "lttb",
        stack: stacked ? "total" : undefined,
        lineStyle: { width: 1.6 },
        barMaxWidth: 14,
        emphasis: { focus: "series" },
        areaStyle: fill
          ? {
              opacity: 1,
              color: {
                type: "linear",
                x: 0,
                y: 0,
                x2: 0,
                y2: 1,
                colorStops: [
                  { offset: 0, color: hexAlpha(s.color, stacked ? 0.55 : 0.32) },
                  { offset: 1, color: hexAlpha(s.color, stacked ? 0.25 : 0.02) },
                ],
              },
            }
          : undefined,
        data: s.points.map(([t, v]) => [t * 1000, v]),
        markLine:
          i === 0 && thresholds?.length
            ? {
                silent: true,
                symbol: "none",
                label: { show: false },
                data: thresholds.map((t) => ({ yAxis: t.value, lineStyle: { color: t.color, type: "dashed", width: 1 } })),
              }
            : undefined,
      })),
    }),
    [visible, fmt, axisFmt, stacked, fill, type, min, max, thresholds],
    { group, height },
  );

  if (!series.length) {
    return (
      <div style={{ height }} className="flex flex-col items-center justify-center gap-1 text-xs text-muted-foreground">
        <ChartNoAxesCombined className="h-5 w-5 opacity-40" aria-hidden />
        {emptyText}
      </div>
    );
  }

  const toggle = (n: string, solo: boolean) =>
    setHidden((h) => {
      if (solo) {
        const only = named.filter((s) => s.name !== n).map((s) => s.name);
        const isSolo = h.size === only.length && only.every((x) => h.has(x));
        return isSolo ? new Set() : new Set(only);
      }
      const next = new Set(h);
      if (next.has(n)) next.delete(n);
      else next.add(n);
      return next;
    });

  return (
    <div>
      <div ref={ref} style={{ height, width: "100%" }} />
      {legendMode === "list" && (
        <div className="mt-1 flex max-h-16 flex-wrap gap-x-3 gap-y-1 overflow-y-auto px-1 text-[11px]">
          {named.map((s) => (
            <button
              key={s.name}
              onClick={(e) => toggle(s.name, e.metaKey || e.ctrlKey || e.shiftKey)}
              className={cn("flex items-center gap-1.5 text-muted-foreground hover:text-foreground", hidden.has(s.name) && "opacity-40")}
              title="Click to hide · Ctrl/⌘-click to show only this series"
            >
              <span className="h-[3px] w-3 rounded-full" style={{ background: s.color }} />
              <span className="max-w-[220px] truncate">{s.name}</span>
            </button>
          ))}
        </div>
      )}
      {legendMode === "table" && (
        <div className="mt-2 max-h-40 overflow-y-auto">
          <table className="w-full text-[11px]">
            <thead className="sticky top-0 bg-panel text-muted-foreground">
              <tr>
                <th className="w-[45%] py-1 pl-1 text-left font-medium">Series</th>
                {["Min", "Max", "Avg", "Last"].map((h) => (
                  <th key={h} className="px-2 py-1 text-right font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {named.map((s) => (
                <tr
                  key={s.name}
                  onClick={(e) => toggle(s.name, e.metaKey || e.ctrlKey || e.shiftKey)}
                  className={cn("cursor-pointer border-t border-border/50 hover:bg-muted/40", hidden.has(s.name) && "opacity-40")}
                >
                  <td className="max-w-0 py-1 pl-1">
                    <span className="flex items-center gap-1.5">
                      <span className="h-[3px] w-3 shrink-0 rounded-full" style={{ background: s.color }} />
                      <span className="truncate">{s.name}</span>
                    </span>
                  </td>
                  {[s.stats.min, s.stats.max, s.stats.avg, s.stats.last].map((v, i) => (
                    <td key={i} className="whitespace-nowrap px-2 py-1 text-right tabular-nums">
                      {v === undefined ? "—" : fmt(v)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/** "#RRGGBB" + alpha → "rgba(...)". */
export function hexAlpha(hex: string, alpha: number): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex);
  if (!m) return hex;
  const n = parseInt(m[1], 16);
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`;
}
