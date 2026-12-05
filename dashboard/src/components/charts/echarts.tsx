"use client";

// Thin React wrapper around a tree-shaken Apache ECharts build. Charts read
// colours from the active theme, resize with their container and can join a
// "group" so tooltips / crosshairs move together across panels (Grafana's
// shared crosshair).

import { useEffect, useRef, useState } from "react";
import type { EChartsCoreOption, ECharts } from "echarts/core";
import { useTheme } from "@/lib/ui-state";

type EChartsModule = typeof import("echarts/core");

let loader: Promise<EChartsModule> | null = null;

function loadECharts(): Promise<EChartsModule> {
  if (!loader) {
    loader = Promise.all([import("echarts/core"), import("echarts/charts"), import("echarts/components"), import("echarts/renderers")]).then(
      ([core, charts, components, renderers]) => {
        core.use([
          charts.LineChart,
          charts.BarChart,
          charts.PieChart,
          charts.GaugeChart,
          charts.HeatmapChart,
          components.GridComponent,
          components.TitleComponent,
          components.TooltipComponent,
          components.LegendComponent,
          components.MarkLineComponent,
          components.MarkAreaComponent,
          components.VisualMapComponent,
          components.DataZoomComponent,
          components.AxisPointerComponent,
          renderers.CanvasRenderer,
        ]);
        return core;
      },
    );
  }
  return loader;
}

/** Series colour palette (Grafana "classic" inspired, readable in both themes). */
export const PALETTE = ["#5794F2", "#73BF69", "#F2CC0C", "#FF9830", "#F2495C", "#B877D9", "#8AB8FF", "#FADE2A", "#5AC8C8", "#C0D8FF", "#FF7383", "#96D98D"];

export const SEMANTIC = {
  ok: "#73BF69",
  warn: "#FF9830",
  crit: "#F2495C",
  info: "#5794F2",
  muted: "#6E7787",
};

export interface ChartColors {
  text: string;
  muted: string;
  grid: string;
  border: string;
  panel: string;
  tooltipBg: string;
}

export function chartColors(theme: "dark" | "light"): ChartColors {
  return theme === "dark"
    ? { text: "#D3D8E0", muted: "#8E96A4", grid: "rgba(204, 214, 235, 0.08)", border: "#262B36", panel: "#12151C", tooltipBg: "rgba(18, 21, 28, 0.96)" }
    : { text: "#1F2633", muted: "#5F6878", grid: "rgba(31, 38, 51, 0.08)", border: "#E1E5EC", panel: "#FFFFFF", tooltipBg: "rgba(255, 255, 255, 0.98)" };
}

export function useEChart(build: (c: ChartColors) => EChartsCoreOption, deps: unknown[], opts: { group?: string; height: number | string; onReady?: (chart: ECharts) => void }) {
  // Callback ref: the chart element may mount after the component (e.g. once
  // data arrives), so initialisation keys off the element itself.
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  const chartRef = useRef<ECharts | null>(null);
  const { resolved } = useTheme();
  // Always build from the latest render (data may arrive before ECharts loads).
  const buildRef = useRef(build);
  buildRef.current = build;

  // (Re)create the chart when the theme changes.
  useEffect(() => {
    let disposed = false;
    let observer: ResizeObserver | undefined;
    if (!el) return;
    loadECharts().then((echarts) => {
      if (disposed) return;
      const chart = echarts.init(el, undefined, { renderer: "canvas" });
      chartRef.current = chart;
      chart.setOption(buildRef.current(chartColors(resolved)), { notMerge: true });
      if (opts.group) {
        chart.group = opts.group;
        echarts.connect(opts.group);
      }
      opts.onReady?.(chart);
      observer = new ResizeObserver(() => chart.resize());
      observer.observe(el);
      // Layout may still settle after init (grids, fonts): resize once more.
      requestAnimationFrame(() => !disposed && chart.resize());
    });
    return () => {
      disposed = true;
      observer?.disconnect();
      chartRef.current?.dispose();
      chartRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [el, resolved, opts.group]);

  // Update data / options in place.
  useEffect(() => {
    chartRef.current?.setOption(buildRef.current(chartColors(resolved)), { notMerge: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  return setEl;
}

export function baseTooltip(c: ChartColors) {
  return {
    backgroundColor: c.tooltipBg,
    borderColor: c.border,
    borderWidth: 1,
    padding: [8, 10],
    textStyle: { color: c.text, fontSize: 12 },
    extraCssText: "box-shadow: 0 8px 24px rgba(0,0,0,0.25); border-radius: 8px; backdrop-filter: blur(6px);",
  };
}
