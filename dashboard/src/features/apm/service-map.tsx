"use client";

// Service map: services, databases and external systems with call rate,
// error rate and latency on every edge (service-graph metrics).

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import { Database, Globe, Network } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Panel } from "@/components/panels/panel";
import { baseTooltip, useEChart } from "@/components/charts/echarts";
import { Badge, EmptyState, ErrorBox, Segmented, Skeleton } from "@/components/ui";
import { useServiceMap } from "@/lib/api/apm";
import type { ServiceMap as Map, ServiceMapEdge, ServiceMapNode } from "@/types/apm";
import { APMNav } from "./apm-nav";
import { formatPct, formatRate, formatSec, serviceColor } from "./utils";

type LayoutKind = "force" | "circular";

function nodeColor(n: ServiceMapNode): string {
  if (n.type === "database") return "#B877D9";
  if (n.type === "external") return "#8E96A4";
  return serviceColor(n.name);
}

function edgeColor(e: ServiceMapEdge): string {
  if (e.error_rate >= 0.05) return "#F2495C";
  if (e.error_rate >= 0.01) return "#FF9830";
  return "#73BF69";
}

export function ServiceMapView() {
  const router = useRouter();
  const map = useServiceMap();
  const [layout, setLayout] = useState<LayoutKind>("force");
  const [focus, setFocus] = useState<string>();
  const data = map.data ?? { nodes: [], edges: [] };

  return (
    <>
      <PageHeader title="Service Map" icon={Network} description="How your services call each other, databases and external systems. Edge colour = error rate, width = call rate." />
      <APMNav />
      {map.error && <ErrorBox error={map.error} className="mb-3" />}
      <div className="mb-3 flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
        <Segmented<LayoutKind>
          value={layout}
          onChange={setLayout}
          options={[
            { id: "force", label: "Force" },
            { id: "circular", label: "Circular" },
          ]}
        />
        <span className="flex items-center gap-1"><span className="h-2 w-2 rounded-full bg-[#5794F2]" /> service</span>
        <span className="flex items-center gap-1"><Database className="h-3 w-3 text-[#B877D9]" /> database</span>
        <span className="flex items-center gap-1"><Globe className="h-3 w-3" /> external</span>
        <span className="flex items-center gap-1"><span className="h-0.5 w-4 bg-[#73BF69]" /> &lt;1% errors</span>
        <span className="flex items-center gap-1"><span className="h-0.5 w-4 bg-[#FF9830]" /> 1–5%</span>
        <span className="flex items-center gap-1"><span className="h-0.5 w-4 bg-[#F2495C]" /> ≥5%</span>
        {focus && (
          <button className="ml-auto text-primary" onClick={() => setFocus(undefined)}>
            Clear focus ({focus})
          </button>
        )}
      </div>
      {map.isLoading ? (
        <Skeleton className="h-[600px]" />
      ) : data.nodes.length === 0 ? (
        <EmptyState title="No service dependencies yet" icon={Network}>
          The map is built from client/server span pairs. Instrument at least two services (or a service calling a database) and send traces to ObservePilot.
        </EmptyState>
      ) : (
        <div className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_320px]">
          <Panel bodyClassName="p-0">
            <Graph map={data} layout={layout} focus={focus} onNode={(n) => (n.type === "service" ? (focus === n.name ? router.push(`/apm/services/${encodeURIComponent(n.name)}`) : setFocus(n.name)) : setFocus(n.name))} />
          </Panel>
          <EdgeList map={data} focus={focus} />
        </div>
      )}
    </>
  );
}

function Graph({ map, layout, focus, onNode }: { map: Map; layout: LayoutKind; focus?: string; onNode: (n: ServiceMapNode) => void }) {
  const maxRate = Math.max(1e-9, ...map.edges.map((e) => e.rate));
  const neighbours = useMemo(() => {
    if (!focus) return undefined;
    const s = new Set([focus]);
    for (const e of map.edges) {
      if (e.source === focus) s.add(e.target);
      if (e.target === focus) s.add(e.source);
    }
    return s;
  }, [focus, map.edges]);
  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      tooltip: {
        ...baseTooltip(c),
        formatter: (p: { dataType: string; data: { raw: ServiceMapNode | ServiceMapEdge } }) => {
          if (p.dataType === "edge") {
            const e = p.data.raw as ServiceMapEdge;
            return `<b>${e.source} → ${e.target}</b><br/>${formatRate(e.rate)} · errors ${formatPct(e.error_rate)}<br/>p50 ${formatSec(e.p50)} · p99 ${formatSec(e.p99)}`;
          }
          const n = p.data.raw as ServiceMapNode;
          return n.type === "service"
            ? `<b>${n.name}</b><br/>${formatRate(n.rate)} · errors ${formatPct(n.error_rate)}<br/>p99 ${formatSec(n.p99)}<br/><span style="opacity:.6">click to focus, again to open</span>`
            : `<b>${n.name}</b><br/>${n.type}`;
        },
      },
      series: [
        {
          type: "graph",
          layout,
          roam: true,
          draggable: true,
          force: { repulsion: 420, edgeLength: [120, 220], gravity: 0.08 },
          circular: { rotateLabel: false },
          edgeSymbol: ["none", "arrow"],
          edgeSymbolSize: 8,
          label: { show: true, position: "bottom", color: c.text, fontSize: 11 },
          emphasis: { focus: "adjacency", lineStyle: { width: 4 } },
          data: map.nodes.map((n) => ({
            id: n.id,
            name: n.name,
            raw: n,
            symbol: n.type === "database" ? "roundRect" : n.type === "external" ? "diamond" : "circle",
            symbolSize: n.type === "service" ? Math.min(56, 26 + Math.sqrt(n.rate) * 6) : 26,
            itemStyle: {
              color: nodeColor(n),
              borderColor: n.error_rate >= 0.05 ? "#F2495C" : n.error_rate >= 0.01 ? "#FF9830" : c.panel,
              borderWidth: n.type === "service" ? 3 : 1,
              opacity: !neighbours || neighbours.has(n.name) ? 1 : 0.15,
            },
            label: { opacity: !neighbours || neighbours.has(n.name) ? 1 : 0.2 },
          })),
          links: map.edges.map((e) => ({
            source: e.source,
            target: e.target,
            raw: e,
            lineStyle: {
              color: edgeColor(e),
              width: 1 + (e.rate / maxRate) * 5,
              curveness: 0.12,
              opacity: !neighbours || (neighbours.has(e.source) && neighbours.has(e.target) && (e.source === focus || e.target === focus)) ? 0.9 : 0.08,
            },
            label: { show: !!neighbours && (e.source === focus || e.target === focus), formatter: formatRate(e.rate), color: c.muted, fontSize: 10 },
          })),
        },
      ],
    }),
    [map, layout, neighbours, focus],
    { height: 620, onReady: (chart) => chart.on("click", (p) => p.dataType === "node" && onNode((p.data as { raw: ServiceMapNode }).raw)) },
  );
  return <div ref={ref} style={{ height: 620 }} />;
}

function EdgeList({ map, focus }: { map: Map; focus?: string }) {
  const edges = map.edges.filter((e) => !focus || e.source === focus || e.target === focus).sort((a, b) => b.rate - a.rate);
  return (
    <Panel title={focus ? `Calls of ${focus}` : "Calls"} className="max-h-[680px]" bodyClassName="overflow-y-auto">
      <div className="space-y-1.5">
        {edges.map((e) => (
          <div key={`${e.source}>${e.target}`} className="rounded-md border p-2 text-xs">
            <div className="flex items-center gap-1 font-medium">
              <span className="truncate">{e.source}</span>
              <span className="text-muted-foreground">→</span>
              <span className="truncate">{e.target}</span>
            </div>
            <div className="mt-1 flex flex-wrap gap-1">
              <Badge>{formatRate(e.rate)}</Badge>
              <Badge tone={e.error_rate >= 0.05 ? "danger" : e.error_rate >= 0.01 ? "warning" : "success"}>{formatPct(e.error_rate)} errors</Badge>
              <Badge tone="info">p99 {formatSec(e.p99)}</Badge>
            </div>
          </div>
        ))}
        {edges.length === 0 && <p className="text-xs text-muted-foreground">No calls.</p>}
      </div>
    </Panel>
  );
}
