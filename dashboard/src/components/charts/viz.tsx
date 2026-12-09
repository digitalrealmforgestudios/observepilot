"use client";

// Non time-series visualisations: gauge, donut, heatmap, sparkline and
// Grafana-style bar gauges.

import { useMemo } from "react";
import type { MetricSeries } from "@/types/api";
import { cn } from "@/lib/utils";
import { formatterFor, type Formatter, type Unit } from "@/lib/units";
import { PALETTE, SEMANTIC, baseTooltip, useEChart } from "./echarts";

export interface Thresholds {
  warn: number;
  crit: number;
}

export function thresholdColor(v: number | undefined, t?: Thresholds, invert = false): string {
  if (v === undefined || !t) return SEMANTIC.info;
  if (invert) return v <= t.crit ? SEMANTIC.crit : v <= t.warn ? SEMANTIC.warn : SEMANTIC.ok;
  return v >= t.crit ? SEMANTIC.crit : v >= t.warn ? SEMANTIC.warn : SEMANTIC.ok;
}

// ── Gauge ────────────────────────────────────────────────────────────────

export function Gauge({
  value,
  max = 1,
  unit = "percent",
  thresholds = { warn: 0.75, crit: 0.9 },
  height = 150,
  label,
}: {
  value?: number;
  max?: number;
  unit?: Unit | Formatter;
  thresholds?: Thresholds;
  height?: number;
  label?: string;
}) {
  const fmt = useMemo(() => formatterFor(unit), [unit]);
  const color = thresholdColor(value, { warn: thresholds.warn * max, crit: thresholds.crit * max });
  // Threshold bands are fractions of the arc. Clamp them to [0, 1] and drop
  // zero-length bands: ECharts draws an empty band as a filled disc in the
  // middle of the gauge.
  const bands = useMemo(() => {
    const clamp = (v: number) => Math.min(1, Math.max(0, v));
    const warn = clamp(thresholds.warn);
    const crit = Math.max(warn, clamp(thresholds.crit));
    const out: [number, string][] = [];
    let prev = 0;
    for (const [stop, col] of [
      [warn, "track"],
      [crit, "rgba(255,152,48,0.28)"],
      [1, "rgba(242,73,92,0.32)"],
    ] as [number, string][]) {
      if (stop > prev) out.push([stop, col]);
      prev = Math.max(prev, stop);
    }
    return out;
  }, [thresholds.warn, thresholds.crit]);
  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      animation: true,
      animationDuration: 600,
      series: [
        {
          type: "gauge",
          startAngle: 210,
          endAngle: -30,
          min: 0,
          max,
          radius: "100%",
          center: ["50%", "60%"],
          progress: { show: true, width: 10, roundCap: true, itemStyle: { color } },
          axisLine: {
            roundCap: true,
            lineStyle: {
              width: 10,
              color: bands.map(([stop, col]) => [stop, col === "track" ? c.grid.replace(/[\d.]+\)$/, "0.22)") : col]),
            },
          },
          pointer: { show: false },
          axisTick: { show: false },
          splitLine: { show: false },
          axisLabel: { show: false },
          anchor: { show: false },
          title: { show: !!label, offsetCenter: [0, "42%"], color: c.muted, fontSize: 11 },
          detail: {
            valueAnimation: true,
            offsetCenter: [0, "2%"],
            fontSize: 22,
            fontWeight: 600,
            color: value === undefined ? c.muted : color,
            formatter: () => (value === undefined ? "—" : fmt(value)),
          },
          data: [{ value: value ?? 0, name: label ?? "" }],
        },
      ],
    }),
    [value, max, color, label, fmt, bands],
    { height },
  );
  return <div ref={ref} style={{ height, width: "100%" }} />;
}

// ── Donut ────────────────────────────────────────────────────────────────

export interface Slice {
  name: string;
  value: number;
  color?: string;
}

export function Donut({ data, height = 200, unit, center, centerLabel }: { data: Slice[]; height?: number; unit?: Unit | Formatter; center?: string; centerLabel?: string }) {
  const fmt = useMemo(() => formatterFor(unit), [unit]);
  const slices = data.filter((d) => d.value > 0);
  const total = slices.reduce((n, d) => n + d.value, 0);
  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      tooltip: { ...baseTooltip(c), trigger: "item", valueFormatter: (v: number) => `${fmt(v)} (${total ? ((v / total) * 100).toFixed(1) : 0}%)` },
      title: {
        text: center ?? fmt(total),
        subtext: centerLabel ?? "total",
        left: "center",
        top: "38%",
        textStyle: { color: c.text, fontSize: 18, fontWeight: 600 },
        subtextStyle: { color: c.muted, fontSize: 11 },
        itemGap: 2,
      },
      series: [
        {
          type: "pie",
          radius: ["62%", "86%"],
          center: ["50%", "50%"],
          avoidLabelOverlap: true,
          padAngle: 2,
          itemStyle: { borderRadius: 4, borderColor: c.panel, borderWidth: 2 },
          label: { show: false },
          emphasis: { scale: true, scaleSize: 4 },
          data: slices.map((d, i) => ({ name: d.name, value: d.value, itemStyle: { color: d.color ?? PALETTE[i % PALETTE.length] } })),
        },
      ],
    }),
    [JSON.stringify(slices), center, centerLabel, fmt, total],
    { height },
  );
  if (!slices.length) {
    return (
      <div style={{ height }} className="flex items-center justify-center text-xs text-muted-foreground">
        No data
      </div>
    );
  }
  return (
    <div className="flex items-center gap-3">
      <div ref={ref} style={{ height, width: height }} className="shrink-0" />
      <div className="min-w-0 flex-1 space-y-1.5 text-xs">
        {slices
          .slice()
          .sort((a, b) => b.value - a.value)
          .slice(0, 8)
          .map((d) => {
            const i = slices.indexOf(d);
            return (
              <div key={d.name} className="flex items-center gap-2">
                <span className="h-2 w-2 shrink-0 rounded-sm" style={{ background: d.color ?? PALETTE[i % PALETTE.length] }} />
                <span className="min-w-0 flex-1 truncate text-muted-foreground">{d.name}</span>
                <span className="tabular-nums">{fmt(d.value)}</span>
                <span className="w-10 text-right tabular-nums text-muted-foreground">{total ? Math.round((d.value / total) * 100) : 0}%</span>
              </div>
            );
          })}
      </div>
    </div>
  );
}

// ── Heatmap (series × time) ─────────────────────────────────────────────

export function SeriesHeatmap({ series, label, height = 220, unit = "percent", max = 1 }: { series: MetricSeries[]; label: string; height?: number; unit?: Unit | Formatter; max?: number }) {
  const fmt = useMemo(() => formatterFor(unit), [unit]);
  const rows = useMemo(
    () => [...series].sort((a, b) => (a.labels[label] ?? "").localeCompare(b.labels[label] ?? "", undefined, { numeric: true })),
    [series, label],
  );
  const times = useMemo(() => Array.from(new Set(rows.flatMap((s) => s.points.map((p) => p[0])))).sort((a, b) => a - b), [rows]);
  const ref = useEChart(
    (c) => {
      const idx = new Map(times.map((t, i) => [t, i]));
      const data: [number, number, number][] = [];
      rows.forEach((s, y) => s.points.forEach(([t, v]) => data.push([idx.get(t) ?? 0, y, v])));
      return {
        backgroundColor: "transparent",
        animation: false,
        tooltip: {
          ...baseTooltip(c),
          formatter: (p: { value: [number, number, number] }) =>
            `${rows[p.value[1]]?.labels[label] ?? ""}<br/>${new Date((times[p.value[0]] ?? 0) * 1000).toLocaleTimeString()} · <b>${fmt(p.value[2])}</b>`,
        },
        grid: { left: 8, right: 8, top: 6, bottom: 22, containLabel: true },
        xAxis: {
          type: "category",
          data: times.map((t) => new Date(t * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })),
          axisLabel: { color: c.muted, fontSize: 10, hideOverlap: true },
          axisLine: { lineStyle: { color: c.border } },
          axisTick: { show: false },
        },
        yAxis: {
          type: "category",
          data: rows.map((s) => s.labels[label] ?? ""),
          axisLabel: { color: c.muted, fontSize: 10 },
          axisLine: { show: false },
          axisTick: { show: false },
        },
        visualMap: {
          show: false,
          min: 0,
          max,
          inRange: { color: ["#0B3D2E", "#1F7A4D", "#73BF69", "#F2CC0C", "#FF9830", "#F2495C"] },
        },
        series: [{ type: "heatmap", data, itemStyle: { borderColor: c.panel, borderWidth: 1 }, progressive: 0 }],
      };
    },
    [rows, times, fmt, max],
    { height },
  );
  if (!series.length) {
    return (
      <div style={{ height }} className="flex items-center justify-center text-xs text-muted-foreground">
        No data in this time range
      </div>
    );
  }
  return <div ref={ref} style={{ height, width: "100%" }} />;
}

// ── Sparkline (SVG, cheap enough for tables and cards) ──────────────────

export function Sparkline({ points, color = SEMANTIC.info, height = 28, width = 120, fill = true, max }: { points?: [number, number][]; color?: string; height?: number; width?: number | string; fill?: boolean; max?: number }) {
  const path = useMemo(() => {
    if (!points || points.length < 2) return null;
    const xs = points.map((p) => p[0]);
    const ys = points.map((p) => p[1]);
    const x0 = Math.min(...xs);
    const x1 = Math.max(...xs);
    const y1 = max ?? Math.max(...ys);
    const y0 = Math.min(0, ...ys);
    const sx = (x: number) => ((x - x0) / (x1 - x0 || 1)) * 100;
    const sy = (y: number) => 100 - ((y - y0) / (y1 - y0 || 1)) * 92 - 4;
    const line = points.map((p, i) => `${i ? "L" : "M"}${sx(p[0]).toFixed(2)},${sy(p[1]).toFixed(2)}`).join(" ");
    return { line, area: `${line} L100,100 L0,100 Z` };
  }, [points, max]);
  if (!path) return <div style={{ height, width }} />;
  const id = `g${color.replace("#", "")}`;
  return (
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" style={{ height, width }} className="block overflow-visible" aria-hidden>
      <defs>
        <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity={0.35} />
          <stop offset="100%" stopColor={color} stopOpacity={0} />
        </linearGradient>
      </defs>
      {fill && <path d={path.area} fill={`url(#${id})`} />}
      <path d={path.line} fill="none" stroke={color} strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  );
}

// ── Bar gauge list (top-N) ──────────────────────────────────────────────

export interface BarItem {
  name: string;
  value: number;
  sub?: string;
  href?: string;
}

export function BarGauge({
  items,
  unit = "percent",
  max,
  thresholds,
  color,
  empty = "No data",
  onSelect,
}: {
  items: BarItem[];
  unit?: Unit | Formatter;
  max?: number;
  thresholds?: Thresholds;
  color?: string;
  empty?: string;
  onSelect?: (item: BarItem) => void;
}) {
  const fmt = formatterFor(unit);
  const top = max ?? Math.max(...items.map((i) => i.value), 0);
  if (!items.length) return <div className="py-6 text-center text-xs text-muted-foreground">{empty}</div>;
  return (
    <div className="space-y-2.5">
      {items.map((it, i) => {
        const pct = top > 0 ? Math.min(100, (it.value / top) * 100) : 0;
        const c = color ?? (thresholds ? thresholdColor(it.value, thresholds) : PALETTE[i % PALETTE.length]);
        const Row = onSelect ? "button" : "div";
        return (
          <Row key={`${it.name}-${i}`} className={cn("block w-full text-left", onSelect && "group")} onClick={onSelect ? () => onSelect(it) : undefined}>
            <div className="mb-1 flex items-baseline justify-between gap-2 text-xs">
              <span className={cn("min-w-0 truncate", onSelect && "group-hover:text-primary")}>
                {it.name}
                {it.sub && <span className="ml-1.5 text-muted-foreground">{it.sub}</span>}
              </span>
              <span className="shrink-0 font-medium tabular-nums">{fmt(it.value)}</span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full transition-[width] duration-500" style={{ width: `${pct}%`, background: `linear-gradient(90deg, ${c}99, ${c})` }} />
            </div>
          </Row>
        );
      })}
    </div>
  );
}

/** Compact horizontal usage meter used in tables and cards. */
export function Meter({
  value,
  thresholds = { warn: 0.75, crit: 0.9 },
  invert = false,
  className,
  showLabel = true,
}: {
  value?: number;
  thresholds?: Thresholds;
  /** Lower is worse (e.g. share of healthy collectors). */
  invert?: boolean;
  className?: string;
  showLabel?: boolean;
}) {
  if (value === undefined || Number.isNaN(value)) return <span className="text-xs text-muted-foreground">—</span>;
  const pct = Math.min(100, Math.max(0, value * 100));
  const c = thresholdColor(value, thresholds, invert);
  return (
    <div className={cn("flex items-center gap-2", className)}>
      <div className="h-1.5 min-w-12 flex-1 overflow-hidden rounded-full bg-muted">
        <div className="h-full rounded-full" style={{ width: `${pct}%`, background: c }} />
      </div>
      {showLabel && <span className="w-10 text-right text-xs tabular-nums">{pct.toFixed(0)}%</span>}
    </div>
  );
}
