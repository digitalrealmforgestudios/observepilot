"use client";

// Lens / k9s-style resource browser on the agent connected to the cluster:
// every listable API resource type (grouped, searchable), a table with
// kind-specific columns, label selector, and the detail / actions dialog.

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Lock, RefreshCw, Search, ShipWheel, Tag } from "lucide-react";
import { DataTable } from "@/components/tables/data-table";
import { Button, EmptyState, ErrorBox, Input, Select, Skeleton } from "@/components/ui";
import { useClusterTask } from "@/lib/api/tasks";
import { cn, formatDuration } from "@/lib/utils";
import type { K8sObjectSummary, K8sResourceType } from "@/types/api";
import { ActionsHint, CreateButton } from "./actions";
import { singleNamespace, useK8s } from "./context";
import { ResourceDetail, StatusBadge } from "./resource-detail";
import { CATEGORY_LABEL, CATEGORY_ORDER, FALLBACK_RESOURCES, kindKey } from "./templates";

export function NoK8sAgent() {
  const { access } = useK8s();
  return (
    <EmptyState title="No Kubernetes-connected agent online" icon={ShipWheel}>
      Install the host agent on a node with the Kubernetes profile — it creates read-only RBAC and a kubeconfig for the agent, and collects kubelet stats and pod logs:
      <code className="mt-2 block rounded bg-panel-2 px-2 py-1 font-mono text-[11px]">OBSERVEPILOT_PROFILES=kubernetes … install-agent.sh</code>
      Add <code className="font-mono text-xs">OBSERVEPILOT_K8S_ACTIONS=1</code> to create, edit, delete, scale, evict and drain from this page.
      {access.collectors.length ? ` ${access.collectors.length} Kubernetes agent(s) registered but offline.` : ""}
    </EmptyState>
  );
}

export function ResourceBrowser({ initialKind = "deployment", nodeName }: { initialKind?: string; nodeName?: string }) {
  const { access, vars } = useK8s();
  const [kind, setKind] = useState(initialKind);
  const [filter, setFilter] = useState("");
  const [labelSel, setLabelSel] = useState("");
  const [appliedSel, setAppliedSel] = useState("");
  const [selected, setSelected] = useState<K8sObjectSummary>();
  const enabled = !!access.agent;
  const opts = { agentId: access.agentId, cluster: access.cluster, enabled };

  const resources = useClusterTask<K8sResourceType[]>("k8s.resources", {}, { ...opts, staleTime: 5 * 60_000 });
  // Secrets are listed only when the agent allows them (local opt-in); otherwise
  // the sidebar shows a disabled entry explaining how to enable them.
  const types = (resources.data?.length ? resources.data : FALLBACK_RESOURCES).filter((t) => access.secrets || !isSecretType(t));
  const current = types.find((t) => t.id === kind) ?? FALLBACK_RESOURCES.find((t) => t.id === kind);
  const namespaced = current?.namespaced ?? true;
  const ns = namespaced ? (singleNamespace(vars) ?? "") : "";
  const list = useClusterTask<K8sObjectSummary[]>("k8s.list", { kind, namespace: ns, label_selector: appliedSel || undefined }, { ...opts, refetchInterval: 30_000 });

  const rows = useMemo(() => {
    let r = list.data ?? [];
    if (namespaced && vars.namespaces.length > 1) r = r.filter((o) => !o.namespace || vars.namespaces.includes(o.namespace));
    const nodeFilter = nodeName ? [nodeName] : vars.nodes;
    if (kindKey(kind) === "pod" && nodeFilter.length) r = r.filter((o) => !o.node || nodeFilter.includes(o.node));
    if (kindKey(kind) === "node" && vars.nodes.length) r = r.filter((o) => vars.nodes.includes(o.name));
    return r;
  }, [list.data, namespaced, vars.namespaces, vars.nodes, nodeName, kind]);

  if (access.loading) return <Skeleton className="h-80" />;
  if (access.error) return <ErrorBox error={access.error} />;
  if (!access.agent) return <NoK8sAgent />;

  return (
    <div className="space-y-3">
      <ActionsHint />
      <div className="grid gap-3 lg:grid-cols-[230px_1fr]">
        <KindSidebar types={types} kind={kind} onKind={(k) => (setKind(k), setSelected(undefined))} filter={filter} setFilter={setFilter} error={!!resources.error} secretsOff={!access.secrets} />
        <div className="min-w-0 space-y-3">
          <div className="panel flex flex-wrap items-center gap-2 p-2.5">
            <div className="mr-2 text-sm font-semibold">{current?.kind ?? kind}</div>
            {namespaced ? (
              <span className="text-xs text-muted-foreground">{vars.namespaces.length ? `namespace ${vars.namespaces.join(", ")}` : "all namespaces"}</span>
            ) : (
              <span className="text-xs text-muted-foreground">cluster-scoped</span>
            )}
            <form
              className="flex items-center gap-1"
              onSubmit={(e) => {
                e.preventDefault();
                setAppliedSel(labelSel.trim());
              }}
            >
              <Tag className="h-3.5 w-3.5 text-muted-foreground" />
              <Input value={labelSel} onChange={(e) => setLabelSel(e.target.value)} placeholder="label selector, e.g. app=web,tier!=db" className="h-8 w-64 font-mono text-xs" />
            </form>
            {access.online.length > 1 && (
              <Select value={access.agentId ?? ""} onChange={(e) => access.setAgentOverride(e.target.value || undefined)} className="h-8 text-xs" title="Agent serving Kubernetes requests">
                {access.online.map((c) => (
                  <option key={c.agent_id} value={c.agent_id}>
                    {c.hostname}
                    {c.cluster_name ? ` · ${c.cluster_name}` : ""}
                  </option>
                ))}
              </Select>
            )}
            <div className="ml-auto flex items-center gap-2">
              <Button size="sm" variant="outline" onClick={() => list.refetch()} aria-label="Refresh">
                <RefreshCw className={cn("h-3.5 w-3.5", list.isFetching && "animate-spin")} />
              </Button>
              <CreateButton />
            </div>
          </div>
          {list.error ? (
            <ErrorBox error={list.error} />
          ) : list.isLoading ? (
            <Skeleton className="h-64" />
          ) : (
            <DataTable data={rows} columns={columnsFor(kind, rows, namespaced)} onRowClick={setSelected} searchPlaceholder={`Filter ${current?.resource ?? kind}…`} pageSize={50} empty={`No ${current?.resource ?? kind}${ns ? ` in ${ns}` : ""}`} />
          )}
          {nodeName && kindKey(kind) === "pod" && <p className="text-[11px] text-muted-foreground">Showing pods scheduled on node {nodeName}.</p>}
        </div>
      </div>
      {selected && <ResourceDetail obj={{ ...selected, kind: selected.kind || kind }} onClose={() => setSelected(undefined)} />}
    </div>
  );
}

const isSecretType = (t: K8sResourceType) => !t.group && t.resource === "secrets";

function KindSidebar({
  types,
  kind,
  onKind,
  filter,
  setFilter,
  error,
  secretsOff,
}: {
  types: K8sResourceType[];
  kind: string;
  onKind: (k: string) => void;
  filter: string;
  setFilter: (v: string) => void;
  error: boolean;
  secretsOff: boolean;
}) {
  const [secretHelp, setSecretHelp] = useState(false);
  const groups = useMemo(() => {
    const f = filter.toLowerCase();
    const shown = types.filter((t) => t.verbs.includes("list") && (!f || t.kind.toLowerCase().includes(f) || t.resource.includes(f) || t.short_names?.some((s) => s === f) || (t.group ?? "").includes(f)));
    const m = new Map<string, K8sResourceType[]>();
    for (const t of shown) {
      const c = CATEGORY_ORDER.includes(t.category) ? t.category : "custom";
      m.set(c, [...(m.get(c) ?? []), t]);
    }
    return CATEGORY_ORDER.filter((c) => m.has(c)).map((c) => [c, m.get(c)!.sort((a, b) => a.kind.localeCompare(b.kind))] as const);
  }, [types, filter]);
  return (
    <aside className="panel flex max-h-[calc(100vh-220px)] min-h-80 flex-col p-2">
      <div className="relative mb-2">
        <Search className="pointer-events-none absolute left-2 top-2 h-3.5 w-3.5 text-muted-foreground" />
        <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Resource types…" className="h-7 pl-7 text-xs" />
      </div>
      {error && <p className="mb-2 px-1 text-[11px] text-muted-foreground">This agent does not list API resources; showing common kinds.</p>}
      <nav className="min-h-0 flex-1 overflow-y-auto">
        {groups.map(([cat, items]) => (
          <div key={cat} className="mb-2">
            <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground/70">{CATEGORY_LABEL[cat] ?? cat}</div>
            {items.map((t) => (
              <button
                key={t.id}
                onClick={() => onKind(t.id)}
                title={`${t.group ? `${t.group}/` : ""}${t.version} · ${t.resource}`}
                className={cn("flex w-full items-center gap-1.5 truncate rounded px-2 py-1 text-left text-xs hover:bg-muted", kind === t.id ? "bg-primary/10 font-medium text-primary" : "text-foreground/85")}
              >
                <span className="truncate">{t.kind}</span>
                {cat === "custom" && t.group && <span className="ml-auto truncate text-[10px] text-muted-foreground">{t.group}</span>}
              </button>
            ))}
            {cat === "config" && secretsOff && (!filter || "secrets".includes(filter.toLowerCase())) && (
              <>
                <button
                  onClick={() => setSecretHelp((v) => !v)}
                  title="Secrets are disabled on this agent"
                  className="flex w-full items-center gap-1.5 truncate rounded px-2 py-1 text-left text-xs text-muted-foreground/70 hover:bg-muted"
                >
                  <Lock className="h-3 w-3" />
                  <span className="truncate">Secret</span>
                  <span className="ml-auto text-[10px]">disabled</span>
                </button>
                {secretHelp && (
                  <p className="mx-2 mb-1 rounded bg-panel-2 px-2 py-1.5 text-[11px] leading-snug text-muted-foreground">
                    Secrets are off on this agent (local opt-in). Re-run the installer with <code className="font-mono">OBSERVEPILOT_K8S_ACTIONS=1 OBSERVEPILOT_K8S_SECRETS=1</code> to list, view and edit them here.
                  </p>
                )}
              </>
            )}
          </div>
        ))}
      </nav>
    </aside>
  );
}

const EXTRA_HIDDEN = new Set(["unschedulable", "suspend"]);

/** Base columns + the kind-specific `extra` columns present in the rows. */
function columnsFor(kind: string, rows: K8sObjectSummary[], namespaced: boolean): ColumnDef<K8sObjectSummary, unknown>[] {
  const k = kindKey(kind);
  const extraKeys = Array.from(new Set(rows.slice(0, 200).flatMap((r) => Object.keys(r.extra ?? {}))))
    .filter((x) => !EXTRA_HIDDEN.has(x))
    .slice(0, 7);
  const has = (f: keyof K8sObjectSummary) => rows.some((r) => r[f] !== undefined && r[f] !== "" && r[f] !== null);
  const cols: ColumnDef<K8sObjectSummary, unknown>[] = [
    {
      header: "Name",
      accessorKey: "name",
      cell: (c) => (
        <div className="min-w-0">
          <div className="truncate font-medium">{String(c.getValue())}</div>
          {namespaced && c.row.original.namespace && <div className="text-[11px] text-muted-foreground">{c.row.original.namespace}</div>}
        </div>
      ),
    },
    { header: "Status", accessorKey: "status", cell: (c) => (c.getValue() ? <StatusBadge status={String(c.getValue())} /> : <span className="text-muted-foreground">—</span>) },
  ];
  if (has("ready")) cols.push({ header: "Ready", accessorKey: "ready", cell: (c) => <span className="tabular-nums">{String(c.getValue() ?? "—")}</span> });
  if (k === "pod" || has("restarts"))
    cols.push({
      header: "Restarts",
      accessorKey: "restarts",
      cell: (c) => {
        const v = Number(c.getValue() ?? 0);
        return <span className={cn("tabular-nums", v > 0 && "text-warning", v > 5 && "text-danger")}>{v}</span>;
      },
    });
  if (k === "configmap" || k === "secret" || has("keys")) cols.push({ header: "Keys", accessorKey: "keys" });
  if (k === "pod" || has("node")) cols.push({ header: "Node", accessorKey: "node", cell: (c) => <span className="text-xs">{String(c.getValue() ?? "—")}</span> });
  if (has("owner")) cols.push({ header: "Controlled by", accessorKey: "owner", cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue() ?? "—")}</span> });
  for (const x of extraKeys) {
    cols.push({
      id: `extra.${x}`,
      header: x.replace(/_/g, " ").replace(/^\w/, (s) => s.toUpperCase()),
      accessorFn: (r) => r.extra?.[x] ?? "",
      cell: (c) => <span className="block max-w-[260px] truncate font-mono text-[11px]" title={String(c.getValue())}>{String(c.getValue() || "—")}</span>,
    });
  }
  cols.push({
    header: "Age",
    accessorKey: "created",
    sortingFn: (a, b) => new Date(a.original.created ?? 0).getTime() - new Date(b.original.created ?? 0).getTime(),
    cell: (c) => <span className="text-xs text-muted-foreground">{c.getValue() ? formatDuration((Date.now() - new Date(String(c.getValue())).getTime()) / 1000) : "—"}</span>,
  });
  return cols;
}
