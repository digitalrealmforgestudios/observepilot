"use client";

// Dashboard viewer / editor: template variables, a 24-column panel grid,
// drag to reorder, drag the corner to resize, panel editor, JSON editor,
// export (dashboard-as-code) and optimistic-concurrency save.

import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useQueries, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Braces, Copy, Download, GripVertical, LayoutDashboard, Maximize2, Pencil, Plus, Save, Settings2, Trash2, X } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Badge, Button, EmptyState, ErrorBox, Input, Modal, Skeleton, Textarea } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { cn } from "@/lib/utils";
import type { Dashboard, DashboardDefinition, Panel, Variable } from "@/types/dashboards";
import { PanelBody, ROW_PX } from "./panel-renderer";
import { PanelEditor, newPanel } from "./panel-editor";
import { ALL, initialValues, interpolate, parseLabelValues, type VarValues } from "./variables";

const GAP = 12;

function sortPanels(ps: Panel[]): Panel[] {
  return [...ps].sort((a, b) => a.grid.y - b.grid.y || a.grid.x - b.grid.x);
}

export function DashboardView({ id }: { id: string }) {
  const router = useRouter();
  const qc = useQueryClient();
  const { params } = useScope();
  const dash = useApi<Dashboard>(`/dashboards/${encodeURIComponent(id)}`, {}, { retry: false });
  const [def, setDef] = useState<DashboardDefinition>();
  const [meta, setMeta] = useState<{ title: string; description: string; tags: string }>({ title: "", description: "", tags: "" });
  const [editing, setEditing] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [editPanel, setEditPanel] = useState<Panel>();
  const [expanded, setExpanded] = useState<Panel>();
  const [settings, setSettings] = useState(false);
  const [jsonOpen, setJsonOpen] = useState(false);
  const [saveErr, setSaveErr] = useState<string>();
  const [values, setValues] = useState<VarValues>({});

  useEffect(() => {
    if (dash.data && !dirty) {
      setDef(dash.data.definition ?? { panels: [] });
      setMeta({ title: dash.data.title, description: dash.data.description ?? "", tags: (dash.data.tags ?? []).join(", ") });
      setValues((v) => ({ ...initialValues(dash.data.definition?.variables ?? []), ...v }));
    }
  }, [dash.data, dirty]);

  const variables = useMemo(() => def?.variables ?? [], [def]);
  const time = useTimeRange();
  const options = useVariableOptions(variables, values);
  const resolve = (q: string) => interpolate(q, variables, values, options, time.rangeSeconds, time.rateWindow);

  const update = (next: DashboardDefinition) => {
    setDef(next);
    setDirty(true);
  };
  const panels = useMemo(() => sortPanels(def?.panels ?? []), [def]);

  const save = async () => {
    if (!dash.data || !def) return;
    setSaveErr(undefined);
    try {
      const out = await api<Dashboard>(`/dashboards/${dash.data.id}`, {
        method: "PUT",
        query: params,
        body: { ...dash.data, title: meta.title, description: meta.description, tags: meta.tags.split(",").map((t) => t.trim()).filter(Boolean), definition: def, version: dash.data.version },
      });
      qc.setQueryData([`/dashboards/${encodeURIComponent(id)}`, { ...params }], out);
      setDirty(false);
      setEditing(false);
      qc.invalidateQueries({ queryKey: [`/dashboards/${encodeURIComponent(id)}`] });
      qc.invalidateQueries({ queryKey: ["/dashboards"] });
    } catch (e) {
      setSaveErr((e as Error).message);
    }
  };

  const exportDoc = () => {
    if (!dash.data || !def) return;
    const doc = { apiVersion: "observepilot.io/v1", kind: "Dashboard", uid: dash.data.uid, title: meta.title, description: meta.description, tags: meta.tags.split(",").map((t) => t.trim()).filter(Boolean), definition: def };
    const blob = new Blob([JSON.stringify(doc, null, 2)], { type: "application/json" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${dash.data.uid}.json`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  const remove = async () => {
    if (!dash.data || !window.confirm(`Delete dashboard "${dash.data.title}"?`)) return;
    try {
      await api(`/dashboards/${dash.data.id}`, { method: "DELETE", query: params });
      qc.invalidateQueries({ queryKey: ["/dashboards"] });
      router.push("/dashboards");
    } catch (e) {
      setSaveErr((e as Error).message);
    }
  };

  if (dash.isLoading || (!def && !dash.error)) return <Skeleton className="h-96" />;
  if (dash.error || !dash.data || !def) {
    return (
      <>
        <PageHeader title="Dashboard" icon={LayoutDashboard} />
        <ErrorBox error={dash.error ?? "Dashboard not found"} />
      </>
    );
  }

  return (
    <>
      <PageHeader
        title={meta.title}
        icon={LayoutDashboard}
        description={meta.description || undefined}
        meta={
          <>
            {(meta.tags ? meta.tags.split(",").map((t) => t.trim()).filter(Boolean) : []).map((t) => (
              <Badge key={t}>{t}</Badge>
            ))}
            <span className="text-[11px] text-muted-foreground">
              v{dash.data.version} · uid {dash.data.uid}
              {dash.data.updated_by ? ` · updated by ${dash.data.updated_by}` : ""}
            </span>
            {dirty && <Badge tone="warning">unsaved changes</Badge>}
          </>
        }
        actions={
          editing ? (
            <>
              <Button size="sm" variant="outline" onClick={() => update({ ...def, panels: [...def.panels, { ...newPanel(), grid: { x: 0, y: 1e6, w: 12, h: 8 } }] })}>
                <Plus className="h-4 w-4" /> Panel
              </Button>
              <Button size="sm" variant="outline" onClick={() => setSettings(true)}>
                <Settings2 className="h-4 w-4" /> Settings
              </Button>
              <Button size="sm" variant="outline" onClick={() => setJsonOpen(true)}>
                <Braces className="h-4 w-4" /> JSON
              </Button>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setDirty(false);
                  setEditing(false);
                  setDef(dash.data!.definition);
                }}
              >
                Discard
              </Button>
              <Button size="sm" onClick={save} disabled={!dirty}>
                <Save className="h-4 w-4" /> Save
              </Button>
            </>
          ) : (
            <>
              <Link href="/dashboards">
                <Button size="sm" variant="outline">
                  <ArrowLeft className="h-4 w-4" /> Dashboards
                </Button>
              </Link>
              <Button size="sm" variant="outline" onClick={exportDoc} title="Export as dashboard-as-code JSON">
                <Download className="h-4 w-4" /> Export
              </Button>
              <Button size="sm" variant="outline" onClick={remove}>
                <Trash2 className="h-4 w-4" />
              </Button>
              <Button size="sm" onClick={() => setEditing(true)}>
                <Pencil className="h-4 w-4" /> Edit
              </Button>
            </>
          )
        }
      />
      {saveErr && <ErrorBox error={saveErr} className="mb-3" />}
      {variables.length > 0 && <VariableBar variables={variables} values={values} options={options} onChange={(n, v) => setValues((x) => ({ ...x, [n]: v }))} />}
      {panels.length === 0 ? (
        <EmptyState
          title="This dashboard has no panels"
          icon={LayoutDashboard}
          action={
            <Button
              size="sm"
              onClick={() => {
                setEditing(true);
                setEditPanel(newPanel());
              }}
            >
              <Plus className="h-4 w-4" /> Add a panel
            </Button>
          }
        />
      ) : (
        <PanelGrid
          panels={panels}
          editing={editing}
          resolve={resolve}
          onChange={(ps) => update({ ...def, panels: ps })}
          onEdit={setEditPanel}
          onExpand={setExpanded}
        />
      )}
      {editPanel && (
        <PanelEditor
          panel={editPanel}
          resolve={resolve}
          onClose={() => setEditPanel(undefined)}
          onSave={(p) => {
            const exists = def.panels.some((x) => x.id === p.id);
            update({ ...def, panels: exists ? def.panels.map((x) => (x.id === p.id ? p : x)) : [...def.panels, { ...p, grid: { ...p.grid, y: 1e6 } }] });
            setEditPanel(undefined);
          }}
        />
      )}
      {expanded && (
        <Modal open onClose={() => setExpanded(undefined)} size="xl" title={expanded.title} description={expanded.description}>
          <div style={{ height: 520 }}>
            <PanelBody panel={expanded} resolve={resolve} height={540} />
          </div>
        </Modal>
      )}
      <SettingsDialog
        open={settings}
        onClose={() => setSettings(false)}
        meta={meta}
        variables={variables}
        onSave={(m, vars) => {
          setMeta(m);
          update({ ...def, variables: vars });
          setValues((v) => ({ ...initialValues(vars), ...v }));
          setSettings(false);
        }}
      />
      <JsonDialog
        open={jsonOpen}
        onClose={() => setJsonOpen(false)}
        value={def}
        onSave={(d) => {
          update(d);
          setJsonOpen(false);
        }}
      />
    </>
  );
}

/** Resolves the options of query / custom / interval variables. */
function useVariableOptions(vars: Variable[], values: VarValues): Record<string, string[]> {
  const { params } = useScope();
  const time = useTimeRange();
  const queryVars = vars.filter((v) => v.type === "query" && v.query && parseLabelValues(v.query));
  const results = useQueries({
    queries: queryVars.map((v) => {
      const lv = parseLabelValues(v.query!)!;
      // Other variables may be referenced in the selector (chained variables).
      const match = lv.match ? interpolate(lv.match, vars.filter((x) => x.name !== v.name), values, {}, time.rangeSeconds, time.rateWindow) : undefined;
      return {
        queryKey: ["dash-var", params, lv.label, match ?? "", time.rangeSeconds],
        queryFn: () => api<string[]>(`/metrics/labels/${lv.label}/values`, { query: { ...params, since: `${Math.max(time.rangeSeconds, 3600)}s`, match } }),
        enabled: !!params.org,
        staleTime: 60_000,
        retry: false,
      };
    }),
  });
  const out: Record<string, string[]> = {};
  queryVars.forEach((v, i) => (out[v.name] = results[i]?.data ?? []));
  for (const v of vars) if (v.type === "custom" || v.type === "interval") out[v.name] = v.values ?? [];
  return out;
}

function VariableBar({ variables, values, options, onChange }: { variables: Variable[]; values: VarValues; options: Record<string, string[]>; onChange: (name: string, v: string[]) => void }) {
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2">
      {variables
        .filter((v) => v.type !== "constant")
        .map((v) => (
          <div key={v.name} className="flex items-center overflow-hidden rounded-md border text-xs">
            <span className="border-r bg-panel-2 px-2 py-1.5 font-medium text-muted-foreground">{v.label || v.name}</span>
            {v.type === "textbox" ? (
              <input className="h-8 bg-panel px-2 outline-none" defaultValue={values[v.name]?.[0] ?? ""} onBlur={(e) => onChange(v.name, [e.target.value])} />
            ) : (
              <VariableSelect v={v} value={values[v.name] ?? []} options={options[v.name] ?? []} onChange={(x) => onChange(v.name, x)} />
            )}
          </div>
        ))}
    </div>
  );
}

function VariableSelect({ v, value, options, onChange }: { v: Variable; value: string[]; options: string[]; onChange: (v: string[]) => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", h);
    return () => document.removeEventListener("mousedown", h);
  }, [open]);
  const label = value.includes(ALL) ? "All" : value.length === 0 ? "—" : value.length > 2 ? `${value.slice(0, 2).join(", ")} +${value.length - 2}` : value.join(", ");
  if (!v.multi) {
    return (
      <select className="h-8 max-w-[260px] bg-panel px-2 outline-none" value={value[0] ?? ""} onChange={(e) => onChange([e.target.value])}>
        {v.include_all && <option value={ALL}>All</option>}
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    );
  }
  const toggle = (o: string) => {
    if (o === ALL) return onChange([ALL]);
    const cur = value.filter((x) => x !== ALL);
    onChange(cur.includes(o) ? cur.filter((x) => x !== o) : [...cur, o]);
  };
  return (
    <div className="relative" ref={ref}>
      <button className="h-8 max-w-[260px] truncate bg-panel px-2 text-left" onClick={() => setOpen((x) => !x)}>
        {label}
      </button>
      {open && (
        <div className="panel absolute left-0 top-full z-50 mt-1 max-h-72 w-64 overflow-y-auto p-1 shadow-xl">
          {v.include_all && (
            <label className="flex items-center gap-2 rounded px-2 py-1 hover:bg-muted">
              <input type="checkbox" checked={value.includes(ALL)} onChange={() => toggle(ALL)} /> All
            </label>
          )}
          {options.map((o) => (
            <label key={o} className="flex items-center gap-2 truncate rounded px-2 py-1 hover:bg-muted">
              <input type="checkbox" checked={value.includes(o)} onChange={() => toggle(o)} /> {o}
            </label>
          ))}
          {options.length === 0 && <div className="px-2 py-1 text-muted-foreground">No values</div>}
        </div>
      )}
    </div>
  );
}

function PanelGrid({
  panels,
  editing,
  resolve,
  onChange,
  onEdit,
  onExpand,
}: {
  panels: Panel[];
  editing: boolean;
  resolve: (q: string) => string;
  onChange: (ps: Panel[]) => void;
  onEdit: (p: Panel) => void;
  onExpand: (p: Panel) => void;
}) {
  const gridRef = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<string>();
  const [over, setOver] = useState<string>();

  const reorder = (from: string, to: string) => {
    if (from === to) return;
    const list = [...panels];
    const i = list.findIndex((p) => p.id === from);
    const [moved] = list.splice(i, 1);
    const j = list.findIndex((p) => p.id === to);
    list.splice(j, 0, moved);
    onChange(list.map((p, k) => ({ ...p, grid: { ...p.grid, x: 0, y: k } })));
  };

  const startResize = (e: React.PointerEvent, p: Panel) => {
    e.preventDefault();
    e.stopPropagation();
    const colW = (gridRef.current?.clientWidth ?? 1200) / 24;
    const sx = e.clientX;
    const sy = e.clientY;
    const { w, h } = p.grid;
    const move = (ev: PointerEvent) => {
      const nw = Math.min(24, Math.max(2, Math.round(w + (ev.clientX - sx) / colW)));
      const nh = Math.min(40, Math.max(2, Math.round(h + (ev.clientY - sy) / (ROW_PX + GAP))));
      if (nw !== p.grid.w || nh !== p.grid.h) {
        p = { ...p, grid: { ...p.grid, w: nw, h: nh } };
        onChange(panels.map((x) => (x.id === p.id ? p : x)));
      }
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  return (
    <div ref={gridRef} className="grid" style={{ gridTemplateColumns: "repeat(24, minmax(0, 1fr))", gridAutoRows: `${ROW_PX}px`, gap: GAP, gridAutoFlow: "row dense" }}>
      {panels.map((p) => {
        const height = p.grid.h * ROW_PX + (p.grid.h - 1) * GAP;
        const isRow = p.type === "text" && !!p.options?.row;
        return (
          <section
            key={p.id}
            className={cn("panel group/panel relative flex min-w-0 flex-col overflow-hidden", isRow && "border-0 bg-transparent shadow-none", over === p.id && drag && drag !== p.id && "ring-2 ring-primary")}
            style={{ gridColumn: `span ${Math.min(24, p.grid.w)}`, gridRow: `span ${p.grid.h}` }}
            onDragOver={(e) => {
              if (!editing || !drag) return;
              e.preventDefault();
              setOver(p.id);
            }}
            onDrop={(e) => {
              e.preventDefault();
              if (drag) reorder(drag, p.id);
              setDrag(undefined);
              setOver(undefined);
            }}
          >
            <header
              className={cn("flex min-h-9 items-center gap-1.5 px-3 pt-2", editing && "cursor-move")}
              draggable={editing}
              onDragStart={() => setDrag(p.id)}
              onDragEnd={() => {
                setDrag(undefined);
                setOver(undefined);
              }}
            >
              {editing && <GripVertical className="h-3.5 w-3.5 text-muted-foreground" />}
              <h3 className={cn("min-w-0 flex-1 truncate font-medium", isRow ? "text-base" : "text-[13px]")} title={p.description}>
                {p.title}
              </h3>
              <div className={cn("flex items-center gap-0.5", !editing && "opacity-0 group-hover/panel:opacity-100")}>
                {!isRow && (
                  <button className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground" onClick={() => onExpand(p)} aria-label="Expand panel">
                    <Maximize2 className="h-3.5 w-3.5" />
                  </button>
                )}
                {editing && (
                  <>
                    <button className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground" onClick={() => onEdit(p)} aria-label="Edit panel">
                      <Pencil className="h-3.5 w-3.5" />
                    </button>
                    <button
                      className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
                      onClick={() => onChange([...panels, { ...JSON.parse(JSON.stringify(p)), id: `p${Date.now().toString(36)}`, title: `${p.title} (copy)` }])}
                      aria-label="Duplicate panel"
                    >
                      <Copy className="h-3.5 w-3.5" />
                    </button>
                    <button className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-danger" onClick={() => onChange(panels.filter((x) => x.id !== p.id))} aria-label="Remove panel">
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </>
                )}
              </div>
            </header>
            {!isRow && (
              <div className="min-h-0 flex-1 px-3 pb-2 pt-1">
                <PanelBody panel={p} resolve={resolve} height={height} />
              </div>
            )}
            {editing && (
              <div
                className="absolute bottom-0 right-0 h-4 w-4 cursor-se-resize"
                onPointerDown={(e) => startResize(e, p)}
                style={{ background: "linear-gradient(135deg, transparent 50%, hsl(var(--border-strong)) 50%)" }}
                aria-label="Resize panel"
                role="separator"
              />
            )}
          </section>
        );
      })}
    </div>
  );
}

function SettingsDialog({
  open,
  onClose,
  meta,
  variables,
  onSave,
}: {
  open: boolean;
  onClose: () => void;
  meta: { title: string; description: string; tags: string };
  variables: Variable[];
  onSave: (m: { title: string; description: string; tags: string }, vars: Variable[]) => void;
}) {
  const [m, setM] = useState(meta);
  const [vars, setVars] = useState(JSON.stringify(variables, null, 2));
  const [err, setErr] = useState<string>();
  useEffect(() => {
    if (open) {
      setM(meta);
      setVars(JSON.stringify(variables, null, 2));
      setErr(undefined);
    }
  }, [open, meta, variables]);
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      title="Dashboard settings"
      footer={
        <>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            onClick={() => {
              try {
                const parsed = JSON.parse(vars || "[]");
                if (!Array.isArray(parsed)) throw new Error("variables must be a JSON array");
                onSave(m, parsed);
              } catch (e) {
                setErr((e as Error).message);
              }
            }}
          >
            Apply
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <label className="block text-xs font-medium">
          Title
          <Input className="mt-1" value={m.title} onChange={(e) => setM({ ...m, title: e.target.value })} />
        </label>
        <label className="block text-xs font-medium">
          Description
          <Input className="mt-1" value={m.description} onChange={(e) => setM({ ...m, description: e.target.value })} />
        </label>
        <label className="block text-xs font-medium">
          Tags (comma separated)
          <Input className="mt-1" value={m.tags} onChange={(e) => setM({ ...m, tags: e.target.value })} />
        </label>
        <label className="block text-xs font-medium">
          Variables (JSON)
          <Textarea className="mt-1" rows={10} value={vars} onChange={(e) => setVars(e.target.value)} spellCheck={false} />
        </label>
        <p className="text-[11px] text-muted-foreground">
          Example: <span className="font-mono">{'[{"name":"host","type":"query","query":"label_values(system_cpu_busy, host_name)","multi":true,"include_all":true}]'}</span>. Types: query (label_values), custom
          (values), interval, textbox, constant.
        </p>
        {err && <ErrorBox error={err} />}
      </div>
    </Modal>
  );
}

function JsonDialog({ open, onClose, value, onSave }: { open: boolean; onClose: () => void; value: DashboardDefinition; onSave: (d: DashboardDefinition) => void }) {
  const [text, setText] = useState("");
  const [err, setErr] = useState<string>();
  useEffect(() => {
    if (open) {
      setText(JSON.stringify(value, null, 2));
      setErr(undefined);
    }
  }, [open, value]);
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="xl"
      title="Dashboard JSON"
      description="The dashboard definition (variables and panels). The platform validates it on save."
      footer={
        <>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            onClick={() => {
              try {
                const d = JSON.parse(text);
                if (!d || !Array.isArray(d.panels)) throw new Error('"panels" must be an array');
                onSave(d);
              } catch (e) {
                setErr((e as Error).message);
              }
            }}
          >
            Apply
          </Button>
        </>
      }
    >
      <Textarea rows={24} value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} />
      {err && <ErrorBox error={err} className="mt-2" />}
    </Modal>
  );
}
