"use client";

// Panel editor: queries (with saved queries), visualisation, display
// options, thresholds and size, with a live preview.

import { useState } from "react";
import { Eye, EyeOff, Plus, Trash2 } from "lucide-react";
import { Button, Input, Modal, Select, Tabs, Textarea } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import type { Panel, PanelType, SavedQuery, Target, TargetKind } from "@/types/dashboards";
import { PanelBody } from "./panel-renderer";
import { UNIT_OPTIONS } from "./units";

const TYPES: { id: PanelType; label: string }[] = [
  { id: "timeseries", label: "Time series" },
  { id: "stat", label: "Stat" },
  { id: "gauge", label: "Gauge" },
  { id: "bar", label: "Bar gauge" },
  { id: "table", label: "Table" },
  { id: "pie", label: "Pie" },
  { id: "logs", label: "Logs" },
  { id: "traces", label: "Traces" },
  { id: "text", label: "Text" },
];

const KINDS: { id: TargetKind; label: string; placeholder: string }[] = [
  { id: "metrics", label: "Metrics (MetricsQL)", placeholder: 'avg by (host_name) (system_cpu_busy{host_name=~"$host"})' },
  { id: "logs_metric", label: "Metric from logs (LogQL)", placeholder: 'sum by (service_name) (count_over_time({log_source="docker"} |= "error" [$__rate_interval]))' },
  { id: "logs", label: "Logs (LogQL)", placeholder: '{service_name="api"} |= "error"' },
  { id: "traces", label: "Traces (TraceQL)", placeholder: '{ resource.service.name = "checkout" && status = error }' },
];

function defaultKind(t: PanelType): TargetKind {
  return t === "logs" ? "logs" : t === "traces" ? "traces" : "metrics";
}

export function newPanel(type: PanelType = "timeseries"): Panel {
  return { id: `p${Date.now().toString(36)}`, title: "New panel", type, grid: { x: 0, y: 0, w: 12, h: 8 }, targets: type === "text" ? [] : [{ kind: defaultKind(type), query: "" }] };
}

export function PanelEditor({ panel, onSave, onClose, resolve }: { panel: Panel; onSave: (p: Panel) => void; onClose: () => void; resolve: (q: string) => string }) {
  const [p, setP] = useState<Panel>(() => JSON.parse(JSON.stringify(panel)));
  const [tab, setTab] = useState<"query" | "display">("query");
  const [preview, setPreview] = useState<Panel>(p);
  const saved = useApi<SavedQuery[]>("/saved-queries", {}, { retry: false });
  const set = <K extends keyof Panel>(k: K, v: Panel[K]) => setP((x) => ({ ...x, [k]: v }));
  const targets = p.targets ?? [];
  const setTarget = (i: number, patch: Partial<Target>) => set("targets", targets.map((t, j) => (j === i ? { ...t, ...patch } : t)));
  const numOrUndef = (v: string) => (v.trim() === "" || Number.isNaN(Number(v)) ? undefined : Number(v));

  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      title="Edit panel"
      footer={
        <>
          <Button variant="outline" size="sm" onClick={() => setPreview(p)}>
            Refresh preview
          </Button>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button size="sm" onClick={() => onSave(p)}>
            Apply
          </Button>
        </>
      }
    >
      <div className="panel mb-3 p-3" style={{ height: 300 }}>
        <div className="mb-1 truncate text-[13px] font-medium">{preview.title}</div>
        <div style={{ height: 260 }}>
          <PanelBody panel={preview} resolve={resolve} height={270} />
        </div>
      </div>
      <div className="grid gap-3 md:grid-cols-3">
        <label className="text-xs font-medium md:col-span-2">
          Title
          <Input className="mt-1" value={p.title} onChange={(e) => set("title", e.target.value)} />
        </label>
        <label className="text-xs font-medium">
          Visualisation
          <Select
            className="mt-1 w-full"
            value={p.type}
            onChange={(e) => {
              const type = e.target.value as PanelType;
              setP((x) => ({ ...x, type, targets: type === "text" ? [] : x.targets?.length ? x.targets : [{ kind: defaultKind(type), query: "" }] }));
            }}
          >
            {TYPES.map((t) => (
              <option key={t.id} value={t.id}>
                {t.label}
              </option>
            ))}
          </Select>
        </label>
      </div>
      <Tabs
        className="mt-3"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "query", label: p.type === "text" ? "Content" : "Queries", count: p.type === "text" ? undefined : targets.length },
          { id: "display", label: "Display" },
        ]}
      />
      {tab === "query" && p.type === "text" && (
        <Textarea className="mt-3" rows={10} value={p.content ?? ""} onChange={(e) => set("content", e.target.value)} placeholder={"# Heading\nMarkdown-like text: **bold**, [links](https://…), - lists"} />
      )}
      {tab === "query" && p.type !== "text" && (
        <div className="mt-3 space-y-3">
          {targets.map((t, i) => {
            const kind = KINDS.find((k) => k.id === t.kind) ?? KINDS[0];
            return (
              <div key={i} className="rounded-md border p-2.5">
                <div className="mb-2 flex flex-wrap items-center gap-2">
                  <span className="flex h-6 w-6 items-center justify-center rounded bg-primary/15 text-xs font-semibold text-primary">{String.fromCharCode(65 + i)}</span>
                  <Select className="h-8 text-xs" value={t.kind} onChange={(e) => setTarget(i, { kind: e.target.value as TargetKind })}>
                    {KINDS.map((k) => (
                      <option key={k.id} value={k.id}>
                        {k.label}
                      </option>
                    ))}
                  </Select>
                  {(saved.data ?? []).length > 0 && (
                    <Select
                      className="h-8 text-xs"
                      value=""
                      onChange={(e) => {
                        const q = saved.data?.find((s) => s.id === e.target.value);
                        if (q) setTarget(i, { query: q.query, kind: q.kind === "logs" ? (t.kind === "logs" ? "logs" : "logs_metric") : q.kind === "traces" ? "traces" : "metrics" });
                      }}
                    >
                      <option value="">Insert saved query…</option>
                      {(saved.data ?? []).map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.name} ({s.kind})
                        </option>
                      ))}
                    </Select>
                  )}
                  <button className="ml-auto rounded p-1 text-muted-foreground hover:text-foreground" onClick={() => setTarget(i, { hidden: !t.hidden })} aria-label="Toggle query">
                    {t.hidden ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                  <button className="rounded p-1 text-muted-foreground hover:text-danger" onClick={() => set("targets", targets.filter((_, j) => j !== i))} aria-label="Remove query">
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
                <Textarea rows={3} value={t.query} onChange={(e) => setTarget(i, { query: e.target.value })} placeholder={kind.placeholder} spellCheck={false} />
                {(t.kind === "metrics" || t.kind === "logs_metric") && (
                  <Input className="mt-2 h-8 text-xs" value={t.legend ?? ""} onChange={(e) => setTarget(i, { legend: e.target.value })} placeholder="Legend, e.g. {{host_name}} {{mountpoint}}" />
                )}
              </div>
            );
          })}
          {targets.length < 10 && (
            <Button variant="outline" size="sm" onClick={() => set("targets", [...targets, { kind: defaultKind(p.type), query: "" }])}>
              <Plus className="h-4 w-4" /> Add query
            </Button>
          )}
          <p className="text-[11px] text-muted-foreground">
            Variables: <span className="font-mono">$name</span>, <span className="font-mono">{"${name}"}</span>, <span className="font-mono">$__rate_interval</span>,{" "}
            <span className="font-mono">$__interval</span>, <span className="font-mono">$__range</span>. Queries are scoped to your organization / project by the platform.
          </p>
        </div>
      )}
      {tab === "display" && (
        <div className="mt-3 grid gap-3 md:grid-cols-4">
          <label className="text-xs font-medium">
            Unit
            <Select className="mt-1 w-full" value={p.unit ?? "number"} onChange={(e) => set("unit", e.target.value)}>
              {UNIT_OPTIONS.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.label}
                </option>
              ))}
            </Select>
          </label>
          <label className="text-xs font-medium">
            Decimals
            <Input className="mt-1" value={p.decimals ?? ""} onChange={(e) => set("decimals", numOrUndef(e.target.value))} placeholder="auto" />
          </label>
          <label className="text-xs font-medium">
            Min
            <Input className="mt-1" value={p.min ?? ""} onChange={(e) => set("min", numOrUndef(e.target.value))} placeholder="auto" />
          </label>
          <label className="text-xs font-medium">
            Max
            <Input className="mt-1" value={p.max ?? ""} onChange={(e) => set("max", numOrUndef(e.target.value))} placeholder="auto" />
          </label>
          <label className="text-xs font-medium">
            Width (of 24)
            <Input className="mt-1" type="number" min={2} max={24} value={p.grid.w} onChange={(e) => set("grid", { ...p.grid, w: Math.min(24, Math.max(2, Number(e.target.value) || 12)) })} />
          </label>
          <label className="text-xs font-medium">
            Height (rows of 30 px)
            <Input className="mt-1" type="number" min={2} max={40} value={p.grid.h} onChange={(e) => set("grid", { ...p.grid, h: Math.min(40, Math.max(2, Number(e.target.value) || 8)) })} />
          </label>
          <label className="flex items-end gap-2 text-xs font-medium">
            <input type="checkbox" checked={!!p.stacked} onChange={(e) => set("stacked", e.target.checked)} /> Stacked series
          </label>
          <label className="text-xs font-medium md:col-span-4">
            Description
            <Input className="mt-1" value={p.description ?? ""} onChange={(e) => set("description", e.target.value)} />
          </label>
          <div className="md:col-span-4">
            <div className="mb-1 text-xs font-medium">Thresholds</div>
            {(p.thresholds ?? []).map((t, i) => (
              <div key={i} className="mb-1 flex items-center gap-2">
                <input type="color" value={t.color.startsWith("#") ? t.color : "#F2495C"} onChange={(e) => set("thresholds", (p.thresholds ?? []).map((x, j) => (j === i ? { ...x, color: e.target.value } : x)))} />
                <Input className="h-8 w-32 text-xs" value={t.value} onChange={(e) => set("thresholds", (p.thresholds ?? []).map((x, j) => (j === i ? { ...x, value: Number(e.target.value) || 0 } : x)))} />
                <button className="text-muted-foreground hover:text-danger" onClick={() => set("thresholds", (p.thresholds ?? []).filter((_, j) => j !== i))} aria-label="Remove threshold">
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            ))}
            <Button variant="ghost" size="xs" onClick={() => set("thresholds", [...(p.thresholds ?? []), { value: 0.9, color: "#F2495C" }])}>
              <Plus className="h-3.5 w-3.5" /> Add threshold
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}
