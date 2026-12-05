"use client";

import { useEffect, useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { BookOpen, Box, FileCode2, FileDiff, KeyRound, Layers, Play, RefreshCw, RotateCw, ShipWheel, Trash2, Upload } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useCanOperate, useClusterAction, useClusterTask } from "@/lib/api/tasks";
import { DataTable } from "@/components/tables/data-table";
import { Panel } from "@/components/panels/panel";
import { CodeEditor, CodeView, DiffView } from "@/components/code/code-view";
import { Badge, Button, ConfirmDialog, EmptyState, ErrorBox, Input, Modal, Select, Skeleton, Tabs } from "@/components/ui";
import { cn, formatDuration } from "@/lib/utils";
import type { AgentActions, ClusterCollector, K8sApplyResult, K8sObject, K8sObjectSummary } from "@/types/api";

const KINDS = [
  { id: "deployment", label: "Deployments" },
  { id: "statefulset", label: "StatefulSets" },
  { id: "daemonset", label: "DaemonSets" },
  { id: "pod", label: "Pods" },
  { id: "service", label: "Services" },
  { id: "ingress", label: "Ingresses" },
  { id: "configmap", label: "ConfigMaps" },
  { id: "job", label: "Jobs" },
  { id: "cronjob", label: "CronJobs" },
  { id: "horizontalpodautoscaler", label: "HPAs" },
  { id: "persistentvolumeclaim", label: "PVCs" },
  { id: "serviceaccount", label: "ServiceAccounts" },
  { id: "replicaset", label: "ReplicaSets" },
  { id: "namespace", label: "Namespaces" },
  { id: "node", label: "Nodes" },
] as const;

const RESTARTABLE = new Set(["deployment", "statefulset", "daemonset"]);
const REDACTED = "••••••••";

/**
 * Live Kubernetes object browser on the cluster collector: list, YAML,
 * ConfigMap data, and (opt-in) evict / rollout restart / server-side apply.
 */
export function K8sExplorer({ nodeName, initialKind = "deployment" }: { nodeName?: string; initialKind?: string }) {
  const collectors = useApi<ClusterCollector[]>("/kubernetes/collectors", {}, { retry: false });
  const [agentId, setAgentId] = useState<string>();
  const [kind, setKind] = useState(initialKind);
  const [ns, setNs] = useState("");
  const [selected, setSelected] = useState<K8sObjectSummary>();
  const [applyOpen, setApplyOpen] = useState(false);
  const canOperate = useCanOperate();
  const online = (collectors.data ?? []).filter((c) => c.status === "online");
  const enabled = !!collectors.data && online.length > 0;

  const acts = useClusterTask<AgentActions>("agent.actions", {}, { enabled, agentId });
  const nsList = useClusterTask<K8sObjectSummary[]>("k8s.list", { kind: "namespace" }, { enabled, agentId });
  const list = useClusterTask<K8sObjectSummary[]>("k8s.list", { kind, namespace: ns }, { enabled, agentId });
  const writable = canOperate && !!acts.data?.allowed?.includes("kubernetes");

  const rows = useMemo(() => (list.data ?? []).filter((o) => !nodeName || kind !== "pod" || o.node === nodeName), [list.data, nodeName, kind]);

  if (collectors.isLoading) return <Skeleton className="h-80" />;
  if (collectors.error) return <ErrorBox error={collectors.error} />;
  if (!online.length) {
    return (
      <EmptyState title="No online cluster collector" icon={ShipWheel}>
        Browsing YAML, ConfigMaps and running actions needs the cluster collector (Deployment) from <code className="font-mono text-xs">deployments/kubernetes/agent</code>.
        {collectors.data?.length ? ` ${collectors.data.length} collector(s) registered but offline.` : ""}
      </EmptyState>
    );
  }

  const cols: ColumnDef<K8sObjectSummary, unknown>[] = [
    {
      header: "Name",
      accessorKey: "name",
      cell: (c) => (
        <div className="min-w-0">
          <div className="truncate font-medium">{String(c.getValue())}</div>
          {c.row.original.namespace && <div className="text-[11px] text-muted-foreground">{c.row.original.namespace}</div>}
        </div>
      ),
    },
    { header: "Status", accessorKey: "status", cell: (c) => (c.getValue() ? <Badge tone={/Running|Bound|Active|^(\d+)\/\1 ready/.test(String(c.getValue())) ? "success" : /Pending|0\//.test(String(c.getValue())) ? "warning" : "neutral"}>{String(c.getValue())}</Badge> : <span className="text-muted-foreground">—</span>) },
    ...(kind === "configmap" ? [{ header: "Keys", accessorKey: "keys" } as ColumnDef<K8sObjectSummary, unknown>] : []),
    ...(kind === "pod" ? [{ header: "Node", accessorKey: "node", cell: (c) => <span className="text-xs">{String(c.getValue() ?? "—")}</span> } as ColumnDef<K8sObjectSummary, unknown>] : []),
    {
      header: "Age",
      accessorKey: "created",
      cell: (c) => <span className="text-xs text-muted-foreground">{c.getValue() ? formatDuration((Date.now() - new Date(String(c.getValue())).getTime()) / 1000) : "—"}</span>,
    },
  ];

  return (
    <div className="space-y-3">
      <div className="panel flex flex-wrap items-end gap-2 p-3">
        {online.length > 1 && (
          <Field label="Cluster collector">
            <Select value={agentId ?? ""} onChange={(e) => setAgentId(e.target.value || undefined)} className="h-8 text-xs">
              <option value="">auto</option>
              {online.map((c) => (
                <option key={c.agent_id} value={c.agent_id}>
                  {c.hostname}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Field label="Kind">
          <Select
            value={kind}
            onChange={(e) => {
              setKind(e.target.value);
              setSelected(undefined);
            }}
            className="h-8 text-xs"
          >
            {KINDS.map((k) => (
              <option key={k.id} value={k.id}>
                {k.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Namespace">
          <Select value={ns} onChange={(e) => setNs(e.target.value)} className="h-8 text-xs" disabled={kind === "namespace" || kind === "node"}>
            <option value="">All namespaces</option>
            {(nsList.data ?? []).map((n) => (
              <option key={n.name} value={n.name}>
                {n.name}
              </option>
            ))}
          </Select>
        </Field>
        <div className="ml-auto flex items-center gap-2">
          <Badge tone={writable ? "warning" : "neutral"}>{writable ? "actions enabled" : canOperate ? "read-only (actions disabled on collector)" : "read-only (your role)"}</Badge>
          <Button size="sm" variant="outline" onClick={() => list.refetch()}>
            <RefreshCw className={cn("h-3.5 w-3.5", list.isFetching && "animate-spin")} />
          </Button>
          {writable && (
            <Button size="sm" onClick={() => setApplyOpen(true)}>
              <Upload className="h-3.5 w-3.5" /> Apply YAML
            </Button>
          )}
        </div>
      </div>
      {!writable && canOperate && acts.data && (
        <div className="flex items-start gap-2 rounded-lg border border-border bg-panel-2 px-3 py-2 text-xs text-muted-foreground">
          <BookOpen className="mt-0.5 h-3.5 w-3.5 shrink-0" /> Evict / apply / rollout restart are disabled on the cluster collector (default). Apply <code className="font-mono">deployments/kubernetes/agent/rbac-actions.yaml</code> and set{" "}
          <code className="font-mono">actions: {"{"} enabled: true, allow: [kubernetes] {"}"}</code> in its config.
        </div>
      )}
      {list.error ? <ErrorBox error={list.error} /> : list.isLoading ? <Skeleton className="h-64" /> : <DataTable data={rows} columns={cols} onRowClick={setSelected} searchPlaceholder={`Filter ${kind}s…`} pageSize={50} empty={`No ${kind}s${ns ? ` in ${ns}` : ""}`} />}
      {nodeName && kind === "pod" && <p className="text-[11px] text-muted-foreground">Showing pods scheduled on node {nodeName}.</p>}
      {selected && <ObjectModal obj={selected} agentId={agentId} writable={writable} onClose={() => setSelected(undefined)} />}
      <ApplyModal open={applyOpen} onClose={() => setApplyOpen(false)} agentId={agentId} defaultNamespace={ns} />
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 block text-[11px] text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

type ObjTab = "yaml" | "data" | "edit";

function ObjectModal({ obj, agentId, writable, onClose }: { obj: K8sObjectSummary; agentId?: string; writable: boolean; onClose: () => void }) {
  const ref = { kind: obj.kind, namespace: obj.namespace, name: obj.name };
  const q = useClusterTask<K8sObject>("k8s.get", ref, { agentId });
  const act = useClusterAction<K8sObject>(agentId);
  const [tab, setTab] = useState<ObjTab>("yaml");
  const [confirm, setConfirm] = useState<"evict" | "restart" | null>(null);
  const [done, setDone] = useState<string>();
  const data = useMemo(() => parseConfigMapData(q.data?.yaml ?? ""), [q.data]);

  const run = (kind: "k8s.evict" | "k8s.restart") =>
    act.mutate(
      { kind, params: ref },
      {
        onSuccess: (r) => {
          setConfirm(null);
          setDone(r.message ?? "done");
        },
      },
    );

  const tabs: { id: ObjTab; label: string; icon: React.ComponentType<{ className?: string }> }[] = [{ id: "yaml", label: "YAML", icon: FileCode2 }];
  if (obj.kind === "configmap") tabs.push({ id: "data", label: `Data (${data.length})`, icon: KeyRound });
  if (writable) tabs.push({ id: "edit", label: "Edit & apply", icon: FileDiff });

  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      icon={obj.kind === "pod" ? Box : Layers}
      title={
        <span className="flex items-center gap-2">
          {obj.name} <Badge>{obj.kind}</Badge>
          {obj.namespace && <span className="text-sm font-normal text-muted-foreground">{obj.namespace}</span>}
        </span>
      }
      description={obj.status}
      footer={
        writable && (obj.kind === "pod" || RESTARTABLE.has(obj.kind)) ? (
          <>
            {done && <span className="mr-auto text-xs text-success">{done}</span>}
            {act.error && <span className="mr-auto text-xs text-danger">{act.error instanceof Error ? act.error.message : String(act.error)}</span>}
            {obj.kind === "pod" && (
              <Button variant="outline" onClick={() => setConfirm("evict")}>
                <Trash2 className="h-4 w-4" /> Evict pod
              </Button>
            )}
            {RESTARTABLE.has(obj.kind) && (
              <Button variant="outline" onClick={() => setConfirm("restart")}>
                <RotateCw className="h-4 w-4" /> Rollout restart
              </Button>
            )}
          </>
        ) : undefined
      }
    >
      <Tabs tabs={tabs} value={tab} onChange={setTab} className="mb-3" />
      {q.isLoading ? (
        <Skeleton className="h-96" />
      ) : q.error ? (
        <ErrorBox error={q.error} />
      ) : (
        <>
          {!!q.data?.redacted && (
            <div className="mb-2 flex items-center gap-1.5 text-xs text-warning">
              <KeyRound className="h-3.5 w-3.5" /> {q.data.redacted} sensitive value(s) redacted by the agent. Secrets are never shown.
            </div>
          )}
          {tab === "yaml" && <CodeView code={q.data?.yaml ?? ""} filename={`${obj.kind}-${obj.name}.yaml`} height={560} />}
          {tab === "data" && (
            <div className="space-y-2">
              {data.length === 0 && <p className="text-sm text-muted-foreground">No data keys.</p>}
              {data.map(([k, v]) => (
                <div key={k} className="overflow-hidden rounded-lg border border-border">
                  <div className="border-b bg-panel-2 px-3 py-1.5 font-mono text-xs text-[#8AB8FF]">{k}</div>
                  <pre className={cn("max-h-64 overflow-auto whitespace-pre-wrap break-all bg-[#0b0d12] px-3 py-2 font-mono text-[12px] text-[#c9d1d9]", v.includes(REDACTED) && "text-warning")}>{v}</pre>
                </div>
              ))}
            </div>
          )}
          {tab === "edit" && q.data && <EditApply original={q.data.yaml} namespace={obj.namespace} agentId={agentId} />}
        </>
      )}
      <ConfirmDialog
        open={!!confirm}
        onClose={() => setConfirm(null)}
        onConfirm={() => run(confirm === "evict" ? "k8s.evict" : "k8s.restart")}
        title={confirm === "evict" ? `Evict pod ${obj.name}` : `Rollout restart ${obj.kind} ${obj.name}`}
        confirmLabel={confirm === "evict" ? "Evict" : "Restart"}
        confirmText={obj.name}
        busy={act.isPending}
      >
        {confirm === "evict" ? (
          <p>The pod is evicted through the Eviction API (PodDisruptionBudgets are respected). Its controller creates a replacement; standalone pods are not recreated.</p>
        ) : (
          <p>All pods are replaced gradually according to the update strategy (same as kubectl rollout restart).</p>
        )}
      </ConfirmDialog>
    </Modal>
  );
}

/** Edit → server-side dry-run (diff) → apply. */
function EditApply({ original, namespace, agentId }: { original: string; namespace?: string; agentId?: string }) {
  const [text, setText] = useState(original);
  const [result, setResult] = useState<K8sApplyResult>();
  const [confirm, setConfirm] = useState(false);
  const act = useClusterAction<K8sApplyResult>(agentId);
  useEffect(() => setText(original), [original]);
  const hasRedacted = text.includes(REDACTED);
  const send = (dryRun: boolean) =>
    act.mutate(
      { kind: "k8s.apply", params: { yaml: text, namespace, dry_run: dryRun } },
      {
        onSuccess: (r) => {
          setResult(r);
          setConfirm(false);
        },
      },
    );
  return (
    <div className="space-y-3">
      {hasRedacted && (
        <div className="rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning">
          The YAML contains redacted values ({REDACTED}). Replace them with real values or delete those keys — the agent refuses to apply redacted placeholders.
        </div>
      )}
      <div className="grid gap-3 xl:grid-cols-2">
        <div>
          <div className="mb-1 text-xs font-medium">Manifest</div>
          <CodeEditor value={text} onChange={setText} height={460} invalid={hasRedacted} />
        </div>
        <div>
          <div className="mb-1 text-xs font-medium">Changes vs. live object</div>
          <DiffView before={original} after={text} height={460} />
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" onClick={() => send(true)} disabled={act.isPending || hasRedacted}>
          <Play className="h-4 w-4" /> Dry-run (server-side)
        </Button>
        <Button onClick={() => setConfirm(true)} disabled={act.isPending || hasRedacted || !result?.dry_run}>
          <Upload className="h-4 w-4" /> Apply
        </Button>
        {!result?.dry_run && <span className="text-xs text-muted-foreground">Run a dry-run first; Apply unlocks when it passes.</span>}
        {act.error && <ErrorBox error={act.error} className="w-full" />}
      </div>
      {result && <ApplyResult result={result} />}
      <ConfirmDialog open={confirm} onClose={() => setConfirm(false)} onConfirm={() => send(false)} title="Apply manifest" confirmLabel="Apply to cluster" busy={act.isPending}>
        <p>Server-side apply as field manager <span className="font-mono">observepilot</span>. The change is recorded in the audit log.</p>
      </ConfirmDialog>
    </div>
  );
}

function ApplyResult({ result }: { result: K8sApplyResult }) {
  return (
    <Panel title={result.dry_run ? "Dry-run result" : "Applied"}>
      <div className="space-y-1.5">
        {result.objects.map((o) => (
          <div key={`${o.kind}/${o.namespace}/${o.name}`} className="flex flex-wrap items-center gap-2 text-xs">
            <Badge tone={o.dry_run ? "info" : "success"}>{o.dry_run ? "dry-run" : "applied"}</Badge>
            <span className="font-mono">
              {o.kind}/{o.namespace ? `${o.namespace}/` : ""}
              {o.name}
            </span>
            <span className="text-muted-foreground">{o.message}</span>
          </div>
        ))}
      </div>
    </Panel>
  );
}

function ApplyModal({ open, onClose, agentId, defaultNamespace }: { open: boolean; onClose: () => void; agentId?: string; defaultNamespace: string }) {
  const [text, setText] = useState("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example\ndata:\n  key: value\n");
  const [nsName, setNsName] = useState(defaultNamespace);
  const [result, setResult] = useState<K8sApplyResult>();
  const [confirm, setConfirm] = useState(false);
  const act = useClusterAction<K8sApplyResult>(agentId);
  useEffect(() => {
    if (open) {
      setResult(undefined);
      setNsName(defaultNamespace);
    }
  }, [open, defaultNamespace]);
  const send = (dryRun: boolean) => act.mutate({ kind: "k8s.apply", params: { yaml: text, namespace: nsName || undefined, dry_run: dryRun } }, { onSuccess: (r) => { setResult(r); setConfirm(false); } });
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      icon={Upload}
      title="Apply YAML"
      description="Server-side apply of one or more documents (--- separated). Secrets are refused."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button variant="outline" onClick={() => send(true)} disabled={act.isPending}>
            <Play className="h-4 w-4" /> Dry-run
          </Button>
          <Button onClick={() => setConfirm(true)} disabled={act.isPending || !result?.dry_run}>
            <Upload className="h-4 w-4" /> Apply
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <label className="block">
          <span className="mb-1 block text-xs font-medium">Default namespace (for objects without metadata.namespace)</span>
          <Input value={nsName} onChange={(e) => setNsName(e.target.value)} placeholder="default" className="h-8 max-w-xs font-mono text-xs" />
        </label>
        <CodeEditor value={text} onChange={(v) => { setText(v); setResult(undefined); }} height={380} />
        {act.error && <ErrorBox error={act.error} />}
        {result && <ApplyResult result={result} />}
      </div>
      <ConfirmDialog open={confirm} onClose={() => setConfirm(false)} onConfirm={() => send(false)} title="Apply to cluster" confirmLabel="Apply" busy={act.isPending}>
        <p>The dry-run passed. Apply {result?.objects.length ?? 0} object(s)? The change is audited.</p>
      </ConfirmDialog>
    </Modal>
  );
}

/** Extracts ConfigMap `data` entries from YAML (block scalars supported). */
export function parseConfigMapData(yaml: string): [string, string][] {
  const lines = yaml.split("\n");
  const start = lines.findIndex((l) => /^data:\s*$/.test(l));
  if (start < 0) return [];
  const out: [string, string][] = [];
  let i = start + 1;
  while (i < lines.length && (/^\s/.test(lines[i]) || lines[i] === "")) {
    const m = /^ {2}([^:\s][^:]*):\s?(.*)$/.exec(lines[i]);
    if (!m) {
      i++;
      continue;
    }
    const key = m[1].replace(/^["']|["']$/g, "");
    let val = m[2];
    if (/^[|>][-+]?$/.test(val)) {
      const body: string[] = [];
      i++;
      while (i < lines.length && (lines[i].startsWith("    ") || lines[i] === "")) {
        body.push(lines[i].slice(4));
        i++;
      }
      out.push([key, body.join("\n").replace(/\n+$/, "")]);
      continue;
    }
    val = val.replace(/^["']|["']$/g, "");
    out.push([key, val]);
    i++;
  }
  return out;
}
