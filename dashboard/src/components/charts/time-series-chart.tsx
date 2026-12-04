"use client";

import { useEffect, useRef } from "react";
import type { MetricSeries } from "@/types/api";
import { labelsToString } from "@/lib/utils";

type Formatter = (v: number) => string;

/** Apache ECharts line chart for Platform API metric series. */
export function TimeSeriesChart({ series, height = 240, format, stacked = false }: { series: MetricSeries[]; height?: number; format?: Formatter; stacked?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let chart: import("echarts").ECharts | undefined;
    let disposed = false;
    let observer: ResizeObserver | undefined;
    import("echarts").then((echarts) => {
      if (disposed || !ref.current) return;
      const dark = window.matchMedia?.("(prefers-color-scheme: dark)").matches;
      chart = echarts.init(ref.current, dark ? "dark" : undefined, { renderer: "canvas" });
      chart.setOption({
        backgroundColor: "transparent",
        animation: false,
        grid: { left: 56, right: 16, top: 16, bottom: series.length > 1 ? 56 : 28 },
        tooltip: {
          trigger: "axis",
          valueFormatter: (v: number) => (format ? format(v) : String(Math.round(v * 1000) / 1000)),
        },
        legend: series.length > 1 ? { bottom: 0, type: "scroll", textStyle: { fontSize: 11 } } : undefined,
        xAxis: { type: "time" },
        yAxis: { type: "value", axisLabel: { formatter: (v: number) => (format ? format(v) : String(v)) } },
        series: series.map((s) => ({
          name: labelsToString(s.labels) || "value",
          type: "line",
          showSymbol: false,
          smooth: true,
          stack: stacked ? "total" : undefined,
          areaStyle: stacked || series.length === 1 ? { opacity: 0.15 } : undefined,
          data: s.points.map(([t, v]) => [t * 1000, v]),
        })),
      });
      observer = new ResizeObserver(() => chart?.resize());
      observer.observe(ref.current);
    });
    return () => {
      disposed = true;
      observer?.disconnect();
      chart?.dispose();
    };
  }, [series, format, stacked]);

  if (!series.length) {
    return (
      <div style={{ height }} className="flex items-center justify-center text-sm text-muted-foreground">
        No data in this time range
      </div>
    );
  }
  return <div ref={ref} style={{ height, width: "100%" }} />;
}
