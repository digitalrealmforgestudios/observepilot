"use client";

// Trace flamegraph (time-based icicle chart) rendered on a canvas so traces
// with tens of thousands of spans stay smooth. Each row is a depth level,
// x is time. Wheel = zoom around the cursor, drag = pan, click = select and
// zoom to the span, double-click / Reset = whole trace.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { RotateCcw, ZoomIn, ZoomOut } from "lucide-react";
import { useTheme } from "@/lib/ui-state";
import type { SpanNode, TraceModel } from "./trace-model";
import { formatNs, serviceColor } from "./utils";

const ROW_H = 20;
const RULER_H = 22;

interface Props {
  model: TraceModel;
  selected?: string;
  highlight?: Set<string>;
  critical?: Set<string>;
  onSelect: (spanId: string) => void;
  maxHeight?: number;
}

export function Flamegraph({ model, selected, highlight, critical, onSelect, maxHeight = 420 }: Props) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [width, setWidth] = useState(800);
  const [view, setView] = useState<[number, number]>([0, model.durationNs]);
  const [hover, setHover] = useState<{ node: SpanNode; x: number; y: number }>();
  const drag = useRef<{ x: number; view: [number, number]; moved: boolean } | null>(null);
  const { resolved } = useTheme();
  const dark = resolved === "dark";

  // Rows: spans per depth sorted by start (binary search for hit testing).
  const rows = useMemo(() => {
    const r: SpanNode[][] = Array.from({ length: model.maxDepth + 1 }, () => []);
    for (const n of model.ordered) r[n.depth].push(n);
    for (const row of r) row.sort((a, b) => a.start_offset_ns - b.start_offset_ns);
    return r;
  }, [model]);
  const height = RULER_H + rows.length * ROW_H + 4;

  useEffect(() => {
    setView([0, model.durationNs]);
  }, [model]);

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);

  // Draw.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, width, height);
    const [t0, t1] = view;
    const span = Math.max(1, t1 - t0);
    const sx = (t: number) => ((t - t0) / span) * width;

    // Ruler.
    const textMuted = dark ? "rgba(211,216,224,0.55)" : "rgba(31,38,51,0.55)";
    const grid = dark ? "rgba(204,214,235,0.07)" : "rgba(31,38,51,0.07)";
    ctx.font = "10px ui-sans-serif, system-ui, sans-serif";
    ctx.textBaseline = "middle";
    const ticks = 8;
    for (let i = 0; i <= ticks; i++) {
      const x = (i / ticks) * width;
      ctx.fillStyle = grid;
      ctx.fillRect(Math.round(x), RULER_H, 1, height - RULER_H);
      ctx.fillStyle = textMuted;
      const label = formatNs(t0 + (span * i) / ticks);
      const tw = ctx.measureText(label).width;
      ctx.fillText(label, Math.min(Math.max(2, x - tw / 2), width - tw - 2), RULER_H / 2);
    }

    ctx.font = "11px ui-sans-serif, system-ui, sans-serif";
    const dim = (highlight && highlight.size > 0) || (critical && critical.size > 0);
    for (let d = 0; d < rows.length; d++) {
      const y = RULER_H + d * ROW_H;
      for (const n of rows[d]) {
        if (n.endOffsetNs < t0 || n.start_offset_ns > t1) continue;
        const x = sx(n.start_offset_ns);
        const w = Math.max(1, sx(n.endOffsetNs) - x);
        const focused = !dim || highlight?.has(n.span_id) || critical?.has(n.span_id);
        ctx.globalAlpha = focused ? 1 : 0.25;
        ctx.fillStyle = serviceColor(n.service);
        ctx.fillRect(x, y + 1, w, ROW_H - 2);
        if (n.hasError) {
          ctx.fillStyle = "#F2495C";
          ctx.fillRect(x, y + ROW_H - 4, w, 3);
        }
        if (n.span_id === selected) {
          ctx.globalAlpha = 1;
          ctx.strokeStyle = dark ? "#ffffff" : "#111827";
          ctx.lineWidth = 2;
          ctx.strokeRect(x + 1, y + 2, Math.max(1, w - 2), ROW_H - 4);
        }
        if (w > 36) {
          ctx.fillStyle = "rgba(10,12,16,0.92)";
          const label = `${n.name} (${formatNs(n.duration_ns)})`;
          const clipX = Math.max(x, 0);
          const avail = Math.min(x + w, width) - clipX - 8;
          if (avail > 20) ctx.fillText(fit(ctx, label, avail), clipX + 4, y + ROW_H / 2);
        }
        ctx.globalAlpha = 1;
      }
    }
  }, [rows, view, width, height, selected, highlight, critical, dark]);

  const hit = useCallback(
    (clientX: number, clientY: number): SpanNode | undefined => {
      const canvas = canvasRef.current;
      if (!canvas) return;
      const r = canvas.getBoundingClientRect();
      const x = clientX - r.left;
      const y = clientY - r.top;
      const d = Math.floor((y - RULER_H) / ROW_H);
      if (d < 0 || d >= rows.length) return;
      const [t0, t1] = view;
      const t = t0 + (x / width) * (t1 - t0);
      const tol = ((t1 - t0) / width) * 2;
      const row = rows[d];
      // Binary search the last span starting before t.
      let lo = 0;
      let hi = row.length - 1;
      let best = -1;
      while (lo <= hi) {
        const mid = (lo + hi) >> 1;
        if (row[mid].start_offset_ns <= t + tol) {
          best = mid;
          lo = mid + 1;
        } else hi = mid - 1;
      }
      for (let i = best; i >= 0 && i > best - 50; i--) {
        if (row[i].endOffsetNs + tol >= t) return row[i];
      }
      return undefined;
    },
    [rows, view, width],
  );

  const zoom = (factor: number, centerFrac = 0.5) => {
    setView(([a, b]) => {
      const len = b - a;
      const center = a + len * centerFrac;
      const next = Math.max(1000, Math.min(model.durationNs, len * factor));
      let na = center - next * centerFrac;
      na = Math.max(0, Math.min(model.durationNs - next, na));
      return [na, na + next];
    });
  };

  const onWheel = (e: React.WheelEvent) => {
    if (!e.ctrlKey && !e.metaKey && Math.abs(e.deltaY) < Math.abs(e.deltaX)) return;
    const r = canvasRef.current!.getBoundingClientRect();
    zoom(e.deltaY > 0 ? 1.25 : 0.8, (e.clientX - r.left) / width);
  };

  // React's wheel listener is passive; register a native one to allow preventDefault.
  useEffect(() => {
    const c = canvasRef.current;
    if (!c) return;
    const h = (e: WheelEvent) => {
      if (e.ctrlKey || e.metaKey || Math.abs(e.deltaY) >= Math.abs(e.deltaX)) e.preventDefault();
    };
    c.addEventListener("wheel", h, { passive: false });
    return () => c.removeEventListener("wheel", h);
  }, []);

  const zoomed = view[0] > 0 || view[1] < model.durationNs;

  return (
    <div className="space-y-1.5">
      <div className="flex items-center gap-1 text-[11px] text-muted-foreground">
        <span>Scroll to zoom · drag to pan · click a span to select and focus it</span>
        <span className="ml-auto tabular-nums">
          {formatNs(view[0])} – {formatNs(view[1])}
        </span>
        <button className="rounded p-1 hover:bg-muted hover:text-foreground" onClick={() => zoom(0.6)} aria-label="Zoom in">
          <ZoomIn className="h-3.5 w-3.5" />
        </button>
        <button className="rounded p-1 hover:bg-muted hover:text-foreground" onClick={() => zoom(1.6)} aria-label="Zoom out">
          <ZoomOut className="h-3.5 w-3.5" />
        </button>
        <button
          className="flex items-center gap-1 rounded px-1.5 py-1 hover:bg-muted hover:text-foreground disabled:opacity-40"
          onClick={() => setView([0, model.durationNs])}
          disabled={!zoomed}
        >
          <RotateCcw className="h-3.5 w-3.5" /> Reset
        </button>
      </div>
      <div ref={wrapRef} className="relative overflow-y-auto overflow-x-hidden rounded-md border bg-panel-2" style={{ maxHeight }}>
        <canvas
          ref={canvasRef}
          className="block cursor-pointer select-none"
          onWheel={onWheel}
          onMouseDown={(e) => {
            drag.current = { x: e.clientX, view, moved: false };
          }}
          onMouseMove={(e) => {
            const dg = drag.current;
            if (dg) {
              const dx = e.clientX - dg.x;
              if (Math.abs(dx) > 3) dg.moved = true;
              if (dg.moved) {
                const len = dg.view[1] - dg.view[0];
                let a = dg.view[0] - (dx / width) * len;
                a = Math.max(0, Math.min(model.durationNs - len, a));
                setView([a, a + len]);
                setHover(undefined);
                return;
              }
            }
            const n = hit(e.clientX, e.clientY);
            const r = wrapRef.current!.getBoundingClientRect();
            setHover(n ? { node: n, x: e.clientX - r.left, y: e.clientY - r.top + wrapRef.current!.scrollTop } : undefined);
          }}
          onMouseUp={(e) => {
            const dg = drag.current;
            drag.current = null;
            if (dg?.moved) return;
            const n = hit(e.clientX, e.clientY);
            if (n) {
              onSelect(n.span_id);
              const pad = Math.max(n.duration_ns * 0.05, 1000);
              setView([Math.max(0, n.start_offset_ns - pad), Math.min(model.durationNs, n.endOffsetNs + pad)]);
            }
          }}
          onMouseLeave={() => {
            drag.current = null;
            setHover(undefined);
          }}
          onDoubleClick={() => setView([0, model.durationNs])}
        />
        {hover && (
          <div
            className="pointer-events-none absolute z-10 max-w-sm rounded-md border bg-panel px-2.5 py-1.5 text-xs shadow-xl"
            style={{ left: Math.min(hover.x + 12, width - 260), top: hover.y + 14 }}
          >
            <div className="flex items-center gap-1.5 font-medium">
              <span className="h-2 w-2 rounded-sm" style={{ background: serviceColor(hover.node.service) }} />
              {hover.node.service}
            </div>
            <div className="mt-0.5 break-all font-mono text-[11px]">{hover.node.name}</div>
            <div className="mt-1 grid grid-cols-2 gap-x-3 text-[11px] text-muted-foreground">
              <span>Duration</span>
              <span className="text-foreground tabular-nums">{formatNs(hover.node.duration_ns)}</span>
              <span>Self time</span>
              <span className="text-foreground tabular-nums">{formatNs(hover.node.selfNs)}</span>
              <span>Start</span>
              <span className="text-foreground tabular-nums">+{formatNs(hover.node.start_offset_ns)}</span>
              <span>Kind</span>
              <span className="text-foreground">{hover.node.kind}</span>
            </div>
            {hover.node.hasError && <div className="mt-1 text-[11px] font-medium text-danger">Error{hover.node.status_message ? `: ${hover.node.status_message}` : ""}</div>}
          </div>
        )}
      </div>
    </div>
  );
}

/** Truncates text to fit a pixel width. */
function fit(ctx: CanvasRenderingContext2D, text: string, max: number): string {
  if (ctx.measureText(text).width <= max) return text;
  let lo = 0;
  let hi = text.length;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (ctx.measureText(text.slice(0, mid) + "…").width <= max) lo = mid;
    else hi = mid - 1;
  }
  return lo > 0 ? text.slice(0, lo) + "…" : "";
}
