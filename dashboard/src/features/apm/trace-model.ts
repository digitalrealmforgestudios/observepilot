// Trace tree model: parent/child relations, depth, self time and per
// service/operation statistics used by the flamegraph and waterfall.

import type { Span, Trace } from "@/types/apm";

export interface SpanNode extends Span {
  depth: number;
  children: SpanNode[];
  /** Time not covered by child spans (ns). */
  selfNs: number;
  /** Has a parent ID that is not part of the trace (orphan). */
  orphan: boolean;
  endOffsetNs: number;
  hasError: boolean;
}

export interface TraceModel {
  roots: SpanNode[];
  byId: Map<string, SpanNode>;
  /** Spans in depth-first order (waterfall order). */
  ordered: SpanNode[];
  maxDepth: number;
  durationNs: number;
}

/** Union length of [start, end) intervals clipped to [lo, hi). */
function covered(intervals: [number, number][], lo: number, hi: number): number {
  const xs = intervals
    .map(([a, b]) => [Math.max(a, lo), Math.min(b, hi)] as [number, number])
    .filter(([a, b]) => b > a)
    .sort((a, b) => a[0] - b[0]);
  let total = 0;
  let curA = -1;
  let curB = -1;
  for (const [a, b] of xs) {
    if (a > curB) {
      if (curB > curA) total += curB - curA;
      curA = a;
      curB = b;
    } else if (b > curB) {
      curB = b;
    }
  }
  if (curB > curA) total += curB - curA;
  return total;
}

export function buildModel(trace: Trace): TraceModel {
  const byId = new Map<string, SpanNode>();
  for (const s of trace.spans) {
    byId.set(s.span_id, {
      ...s,
      depth: 0,
      children: [],
      selfNs: s.duration_ns,
      orphan: false,
      endOffsetNs: s.start_offset_ns + s.duration_ns,
      hasError: s.status_code === "error",
    });
  }
  const roots: SpanNode[] = [];
  for (const n of byId.values()) {
    const parent = n.parent_span_id ? byId.get(n.parent_span_id) : undefined;
    if (parent && parent !== n) parent.children.push(n);
    else {
      n.orphan = !!n.parent_span_id;
      roots.push(n);
    }
  }
  const sortByStart = (a: SpanNode, b: SpanNode) => a.start_offset_ns - b.start_offset_ns || b.duration_ns - a.duration_ns;
  roots.sort((a, b) => Number(a.orphan) - Number(b.orphan) || sortByStart(a, b));
  const ordered: SpanNode[] = [];
  let maxDepth = 0;
  const seen = new Set<string>();
  const visit = (n: SpanNode, depth: number) => {
    if (seen.has(n.span_id)) return; // defensive: cycles in broken traces
    seen.add(n.span_id);
    n.depth = depth;
    maxDepth = Math.max(maxDepth, depth);
    ordered.push(n);
    n.children.sort(sortByStart);
    n.selfNs = Math.max(0, n.duration_ns - covered(n.children.map((c) => [c.start_offset_ns, c.endOffsetNs]), n.start_offset_ns, n.endOffsetNs));
    for (const c of n.children) visit(c, depth + 1);
  };
  for (const r of roots) visit(r, 0);
  return { roots, byId, ordered, maxDepth, durationNs: Math.max(1, trace.duration_ns) };
}

export interface OpStat {
  service: string;
  name: string;
  count: number;
  totalNs: number;
  selfNs: number;
  maxNs: number;
  errors: number;
}

/** Aggregate statistics per service + operation (trace statistics table). */
export function operationStats(model: TraceModel): OpStat[] {
  const m = new Map<string, OpStat>();
  for (const n of model.ordered) {
    const k = `${n.service}\u0000${n.name}`;
    let s = m.get(k);
    if (!s) {
      s = { service: n.service, name: n.name, count: 0, totalNs: 0, selfNs: 0, maxNs: 0, errors: 0 };
      m.set(k, s);
    }
    s.count++;
    s.totalNs += n.duration_ns;
    s.selfNs += n.selfNs;
    s.maxNs = Math.max(s.maxNs, n.duration_ns);
    if (n.hasError) s.errors++;
  }
  return [...m.values()].sort((a, b) => b.selfNs - a.selfNs);
}

/** Self time per service (share of the trace's work). */
export function serviceSelfTime(model: TraceModel): { service: string; selfNs: number; spans: number }[] {
  const m = new Map<string, { service: string; selfNs: number; spans: number }>();
  for (const n of model.ordered) {
    const s = m.get(n.service) ?? { service: n.service, selfNs: 0, spans: 0 };
    s.selfNs += n.selfNs;
    s.spans++;
    m.set(n.service, s);
  }
  return [...m.values()].sort((a, b) => b.selfNs - a.selfNs);
}

/** Critical path: from the root, repeatedly follow the child that ends last. */
export function criticalPath(model: TraceModel): Set<string> {
  const out = new Set<string>();
  const walk = (n: SpanNode) => {
    out.add(n.span_id);
    if (n.children.length === 0) return;
    const last = n.children.reduce((a, b) => (b.endOffsetNs > a.endOffsetNs ? b : a));
    walk(last);
  };
  if (model.roots[0]) walk(model.roots[0]);
  return out;
}

/** Spans matching a free-text search (name, service, attribute values). */
export function searchSpans(model: TraceModel, q: string): Set<string> {
  const out = new Set<string>();
  const s = q.trim().toLowerCase();
  if (!s) return out;
  for (const n of model.ordered) {
    if (n.name.toLowerCase().includes(s) || n.service.toLowerCase().includes(s) || n.span_id.includes(s)) {
      out.add(n.span_id);
      continue;
    }
    for (const [k, v] of Object.entries(n.attributes ?? {})) {
      if (k.toLowerCase().includes(s) || String(v).toLowerCase().includes(s)) {
        out.add(n.span_id);
        break;
      }
    }
  }
  return out;
}
