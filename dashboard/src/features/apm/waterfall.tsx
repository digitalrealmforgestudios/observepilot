"use client";

// Trace waterfall (Gantt): collapsible span tree on the left, timeline bars
// on the right. Rows are virtualised so traces with thousands of spans
// render quickly.

import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronRight, ChevronsDownUp, ChevronsUpDown, TriangleAlert } from "lucide-react";
import { cn } from "@/lib/utils";
import type { SpanNode, TraceModel } from "./trace-model";
import { formatNs, serviceColor } from "./utils";

const ROW_H = 30;

interface Props {
  model: TraceModel;
  selected?: string;
  highlight?: Set<string>;
  critical?: Set<string>;
  onSelect: (spanId: string) => void;
  height?: number;
}

export function Waterfall({ model, selected, highlight, critical, onSelect, height = 560 }: Props) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [scrollTop, setScrollTop] = useState(0);
  const [treeWidth, setTreeWidth] = useState(38);
  const scrollRef = useRef<HTMLDivElement>(null);

  const visible = useMemo(() => {
    const out: SpanNode[] = [];
    const walk = (n: SpanNode) => {
      out.push(n);
      if (!collapsed.has(n.span_id)) n.children.forEach(walk);
    };
    model.roots.forEach(walk);
    return out;
  }, [model, collapsed]);

  // Scroll the selected span into view (selection from the flamegraph).
  useEffect(() => {
    if (!selected) return;
    const i = visible.findIndex((n) => n.span_id === selected);
    const el = scrollRef.current;
    if (i < 0 || !el) return;
    const top = i * ROW_H;
    if (top < el.scrollTop || top > el.scrollTop + el.clientHeight - ROW_H) el.scrollTo({ top: Math.max(0, top - el.clientHeight / 3) });
  }, [selected, visible]);

  // Expand ancestors of the selected span.
  useEffect(() => {
    if (!selected) return;
    let n = model.byId.get(selected);
    const open: string[] = [];
    while (n?.parent_span_id) {
      const p = model.byId.get(n.parent_span_id);
      if (!p) break;
      if (collapsed.has(p.span_id)) open.push(p.span_id);
      n = p;
    }
    if (open.length) setCollapsed((c) => new Set([...c].filter((id) => !open.includes(id))));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, model]);

  const toggle = (id: string) =>
    setCollapsed((c) => {
      const next = new Set(c);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  const collapseAll = () => setCollapsed(new Set(model.ordered.filter((n) => n.children.length > 0 && n.depth >= 1).map((n) => n.span_id)));

  const first = Math.max(0, Math.floor(scrollTop / ROW_H) - 10);
  const last = Math.min(visible.length, Math.ceil((scrollTop + height) / ROW_H) + 10);
  const dur = model.durationNs;
  const dim = (highlight && highlight.size > 0) || (critical && critical.size > 0);

  return (
    <div className="rounded-md border">
      <div className="flex h-8 items-center border-b bg-panel-2 text-[11px] text-muted-foreground">
        <div className="flex shrink-0 items-center gap-1 px-2" style={{ width: `${treeWidth}%` }}>
          <span className="font-medium uppercase tracking-wider">Span</span>
          <span className="ml-1 tabular-nums">({model.ordered.length})</span>
          <button className="ml-auto rounded p-1 hover:bg-muted hover:text-foreground" onClick={() => setCollapsed(new Set())} title="Expand all" aria-label="Expand all">
            <ChevronsUpDown className="h-3.5 w-3.5" />
          </button>
          <button className="rounded p-1 hover:bg-muted hover:text-foreground" onClick={collapseAll} title="Collapse all" aria-label="Collapse all">
            <ChevronsDownUp className="h-3.5 w-3.5" />
          </button>
        </div>
        <div
          className="h-full w-1 shrink-0 cursor-col-resize bg-border hover:bg-primary/50"
          onPointerDown={(e) => {
            const startX = e.clientX;
            const start = treeWidth;
            const total = (e.currentTarget.parentElement as HTMLElement).clientWidth;
            const move = (ev: PointerEvent) => setTreeWidth(Math.min(70, Math.max(20, start + ((ev.clientX - startX) / total) * 100)));
            const up = () => {
              window.removeEventListener("pointermove", move);
              window.removeEventListener("pointerup", up);
            };
            window.addEventListener("pointermove", move);
            window.addEventListener("pointerup", up);
          }}
          role="separator"
          aria-orientation="vertical"
        />
        <div className="relative flex-1">
          {[0, 0.25, 0.5, 0.75, 1].map((f) => (
            <span key={f} className="absolute top-1/2 -translate-y-1/2 tabular-nums" style={{ left: `calc(${f * 100}% - ${f === 1 ? 44 : f === 0 ? -4 : 20}px)` }}>
              {formatNs(dur * f)}
            </span>
          ))}
        </div>
      </div>
      <div ref={scrollRef} className="relative overflow-y-auto" style={{ height: Math.min(height, Math.max(ROW_H * 3, visible.length * ROW_H)) }} onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}>
        <div style={{ height: visible.length * ROW_H, position: "relative" }}>
          {visible.slice(first, last).map((n, i) => {
            const idx = first + i;
            const left = (n.start_offset_ns / dur) * 100;
            const width = Math.max(0.15, (n.duration_ns / dur) * 100);
            const focused = !dim || highlight?.has(n.span_id) || critical?.has(n.span_id);
            const color = serviceColor(n.service);
            return (
              <div
                key={n.span_id}
                onClick={() => onSelect(n.span_id)}
                className={cn(
                  "absolute inset-x-0 flex cursor-pointer items-center border-b border-border/50 text-xs hover:bg-muted/60",
                  n.span_id === selected && "bg-primary/10 hover:bg-primary/15",
                  !focused && "opacity-40",
                )}
                style={{ top: idx * ROW_H, height: ROW_H }}
              >
                <div className="flex h-full shrink-0 items-center gap-1 overflow-hidden pr-2" style={{ width: `${treeWidth}%`, paddingLeft: 6 + n.depth * 14 }}>
                  {n.children.length > 0 ? (
                    <button
                      onClick={(e) => {
                        e.stopPropagation();
                        toggle(n.span_id);
                      }}
                      className="flex shrink-0 items-center rounded px-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                      aria-label={collapsed.has(n.span_id) ? "Expand" : "Collapse"}
                    >
                      {collapsed.has(n.span_id) ? <ChevronRight className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                      {collapsed.has(n.span_id) && <span className="text-[10px] tabular-nums">{countDescendants(n)}</span>}
                    </button>
                  ) : (
                    <span className="w-4 shrink-0" />
                  )}
                  <span className="h-3.5 w-1 shrink-0 rounded-full" style={{ background: color }} />
                  <span className="shrink-0 font-medium" style={{ color }}>
                    {n.service}
                  </span>
                  <span className="truncate font-mono text-[11px] text-foreground/85" title={n.name}>
                    {n.name}
                  </span>
                  {n.hasError && <TriangleAlert className="h-3.5 w-3.5 shrink-0 text-danger" />}
                  {n.orphan && (
                    <span className="shrink-0 text-[10px] text-warning" title="Parent span not received">
                      orphan
                    </span>
                  )}
                </div>
                <div className="w-1 shrink-0" />
                <div className="relative h-full flex-1">
                  <div
                    className={cn("absolute top-1/2 h-3 -translate-y-1/2 rounded-sm", n.hasError && "ring-1 ring-danger")}
                    style={{ left: `${left}%`, width: `${width}%`, background: color, minWidth: 2 }}
                  />
                  {(n.events ?? []).map((ev, k) => (
                    <span
                      key={k}
                      title={ev.name}
                      className={cn("absolute top-1/2 h-1.5 w-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-1 ring-background", ev.name === "exception" ? "bg-danger" : "bg-foreground/70")}
                      style={{ left: `${(ev.time_offset_ns / dur) * 100}%` }}
                    />
                  ))}
                  <span
                    className="absolute top-1/2 -translate-y-1/2 whitespace-nowrap text-[10px] tabular-nums text-muted-foreground"
                    style={left + width > 82 ? { right: `${100 - left + 0.5}%` } : { left: `calc(${left + width}% + 4px)` }}
                  >
                    {formatNs(n.duration_ns)}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function countDescendants(n: SpanNode): number {
  let c = 0;
  const stack = [...n.children];
  while (stack.length) {
    const x = stack.pop()!;
    c++;
    stack.push(...x.children);
  }
  return c;
}
