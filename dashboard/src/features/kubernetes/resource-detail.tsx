"use client";

// Detail of one Kubernetes object: overview, YAML, edit (diff → server-side
// dry-run → replace), ConfigMap / Secret key-value data editor, pod logs and related events,
// plus the write actions for its kind.

import { useEffect, useMemo, useState } from "react";
import { Box, CalendarClock, FileCode2, FileDiff, Info, KeyRound, Layers, Play, ScrollText, Upload } from "lucide-react";
import { CodeEditor, CodeView, DiffView } from "@/components/code/code-view";
import { Badge, Button, ConfirmDialog, DefinitionList, EmptyState, ErrorBox, Modal, Skeleton, Tabs } from "@/components/ui";
import { useClusterAction, useClusterTask } from "@/lib/api/tasks";
import { formatDuration, timeAgo } from "@/lib/utils";
import type { K8sApplyResult, K8sObject, K8sObjectSummary } from "@/types/api";
import { ActionsHint, ApplyResultView, ObjectActions, REDACTED } from "./actions";
import { useK8s } from "./context";
import { DataEditor } from "./data-editor";
import { PodLogs } from "./logs";
import { kindKey } from "./templates";

type DetailTab = "overview" | "yaml" | "edit" | "data" | "logs" | "events";

export function ResourceDetail({ obj, onClose, initialTab }: { obj: K8sObjectSummary; onClose: () => void; initialTab?: DetailTab }) {
  const { access } = useK8s();
  const k = kindKey(obj.kind);
  const ref = { kind: obj.kind, namespace: obj.namespace, name: obj.name };
  const q = useClusterTask<K8sObject>("k8s.get", ref, { agentId: access.agentId, cluster: access.cluster, enabled: !!access.agent });
  const hasData = (k === "configmap" || k === "secret") && !!obj.namespace;
  const [tab, setTab] = useState<DetailTab>(initialTab ?? (k === "pod" ? "logs" : hasData ? "data" : "overview"));
  const [done, setDone] = useState<string>();

  const tabs: { id: DetailTab; label: string; icon: React.ComponentType<{ className?: string }> }[] = [
    { id: "overview", label: "Overview", icon: Info },
    { id: "yaml", label: "YAML", icon: FileCode2 },
  ];
  if (hasData) tabs.splice(1, 0, { id: "data", label: "Data", icon: KeyRound });
  if (access.writable) tabs.push({ id: "edit", label: "Edit YAML", icon: FileDiff });
  if (k === "pod") tabs.push({ id: "logs", label: "Logs", icon: ScrollText });
  tabs.push({ id: "events", label: "Events", icon: CalendarClock });

  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      icon={k === "pod" ? Box : Layers}
      title={
        <span className="flex flex-wrap items-center gap-2">
          {obj.name} <Badge>{obj.kind}</Badge>
          {obj.namespace && <span className="text-sm font-normal text-muted-foreground">{obj.namespace}</span>}
          {obj.status && <StatusBadge status={obj.status} />}
        </span>
      }
      description={obj.owner ? `controlled by ${obj.owner}` : undefined}
      footer={
        access.writable ? (
          <>
            {done && <span className="mr-auto text-xs text-success">{done}</span>}
            <ObjectActions
              obj={obj}
              onDone={(m, deleted) => {
                setDone(m);
                if (deleted) onClose();
                else q.refetch();
              }}
            />
          </>
        ) : undefined
      }
    >
      <Tabs tabs={tabs} value={tab} onChange={setTab} className="mb-3" />
      {!access.writable && (
        <div className="mb-3">
          <ActionsHint compact />
        </div>
      )}
      {tab === "logs" && obj.namespace ? (
        <PodLogs namespace={obj.namespace} pod={obj.name} />
      ) : tab === "events" ? (
        <ObjectEvents obj={obj} />
      ) : tab === "data" && hasData ? (
        <DataEditor kind={k as "configmap" | "secret"} namespace={obj.namespace!} name={obj.name} />
      ) : tab === "overview" ? (
        <Overview obj={obj} yaml={q.data?.yaml} />
      ) : q.isLoading ? (
        <Skeleton className="h-96" />
      ) : q.error ? (
        <ErrorBox error={q.error} />
      ) : (
        <>
          {!!q.data?.redacted && (
            <div className="mb-2 flex items-center gap-1.5 text-xs text-warning">
              <KeyRound className="h-3.5 w-3.5" /> {q.data.redacted} sensitive value(s) redacted by the agent. Left untouched, they keep their live value when you apply. Use the Data tab to view and edit values key by key.
            </div>
          )}
          {tab === "yaml" && <CodeView code={q.data?.yaml ?? ""} filename={`${k}-${obj.name}.yaml`} height={560} />}
          {tab === "edit" && q.data && <EditYaml original={q.data.yaml} namespace={obj.namespace} onApplied={() => q.refetch()} />}
        </>
      )}
    </Modal>
  );
}

export function StatusBadge({ status }: { status: string }) {
  const tone = /^(Running|Bound|Active|Ready|Complete|True|Available)$|^(\d+)\/\2( ready)?$/.test(status)
    ? "success"
    : /Pending|Progressing|ContainerCreating|0\/|Terminating|SchedulingDisabled/.test(status)
      ? "warning"
      : /Failed|Error|CrashLoop|BackOff|NotReady|Lost|OOM/i.test(status)
        ? "danger"
        : "neutral";
  return <Badge tone={tone}>{status}</Badge>;
}

function Overview({ obj, yaml }: { obj: K8sObjectSummary; yaml?: string }) {
  const items: [React.ReactNode, React.ReactNode][] = [
    ["Kind", obj.kind],
    ["API version", obj.api_version ?? "—"],
    ["Namespace", obj.namespace ?? "— (cluster-scoped)"],
    ["Status", obj.status ? <StatusBadge status={obj.status} /> : "—"],
    ["Created", obj.created ? `${timeAgo(obj.created)} (${new Date(obj.created).toLocaleString()})` : "—"],
    ["Age", obj.created ? formatDuration((Date.now() - new Date(obj.created).getTime()) / 1000) : "—"],
  ];
  if (obj.ready) items.push(["Ready", obj.ready]);
  if (obj.restarts !== undefined) items.push(["Restarts", String(obj.restarts)]);
  if (obj.owner) items.push(["Controlled by", obj.owner]);
  if (obj.node) items.push(["Node", obj.node]);
  if (obj.keys !== undefined) items.push(["Data keys", String(obj.keys)]);
  for (const [key, v] of Object.entries(obj.extra ?? {})) items.push([key.replace(/_/g, " "), <span key={key} className="break-all font-mono text-xs">{v}</span>]);
  const annotations = useMemo(() => extractMap(yaml ?? "", "annotations"), [yaml]);
  return (
    <div className="space-y-4">
      <DefinitionList items={items} columns={2} />
      <LabelBlock title="Labels" map={obj.labels ?? extractMap(yaml ?? "", "labels")} />
      <LabelBlock title="Annotations" map={annotations} />
    </div>
  );
}

function LabelBlock({ title, map }: { title: string; map: Record<string, string> }) {
  const e = Object.entries(map);
  if (!e.length) return null;
  return (
    <div>
      <div className="mb-1.5 text-xs font-medium text-muted-foreground">{title}</div>
      <div className="flex flex-wrap gap-1.5">
        {e.map(([k, v]) => (
          <span key={k} className="max-w-full truncate rounded-md border border-border bg-panel-2 px-2 py-0.5 font-mono text-[11px]" title={`${k}=${v}`}>
            <span className="text-[#8AB8FF]">{k}</span>={v}
          </span>
        ))}
      </div>
    </div>
  );
}

/** metadata.labels / metadata.annotations from sigs.k8s.io/yaml output (2-space indent). */
function extractMap(yaml: string, key: string): Record<string, string> {
  const lines = yaml.split("\n");
  const i = lines.findIndex((l) => l === `  ${key}:`);
  if (i < 0) return {};
  const out: Record<string, string> = {};
  for (let j = i + 1; j < lines.length && lines[j].startsWith("    "); j++) {
    const m = /^ {4}([^:\s][^:]*|"[^"]+"):\s?(.*)$/.exec(lines[j]);
    if (m) out[m[1].replace(/^"|"$/g, "")] = m[2].replace(/^["']|["']$/g, "");
  }
  return out;
}

function ObjectEvents({ obj }: { obj: K8sObjectSummary }) {
  const { access } = useK8s();
  const q = useClusterTask<K8sObjectSummary[]>(
    "k8s.list",
    { kind: "event", namespace: obj.namespace ?? "", field_selector: `involvedObject.name=${obj.name}` },
    { agentId: access.agentId, cluster: access.cluster, enabled: !!access.agent, refetchInterval: 15_000 },
  );
  if (q.isLoading) return <Skeleton className="h-40" />;
  if (q.error) return <ErrorBox error={q.error} />;
  const rows = [...(q.data ?? [])].sort((a, b) => (b.extra?.last_seen ?? b.created ?? "").localeCompare(a.extra?.last_seen ?? a.created ?? ""));
  if (!rows.length) return <EmptyState title="No events" icon={CalendarClock}>Kubernetes keeps events for about an hour.</EmptyState>;
  return <EventList rows={rows} />;
}

export function EventList({ rows }: { rows: K8sObjectSummary[] }) {
  return (
    <div className="divide-y divide-border rounded-lg border border-border">
      {rows.map((e, i) => {
        const x = e.extra ?? {};
        const type = x.type ?? e.status ?? "Normal";
        return (
          <div key={`${e.name}-${i}`} className="flex flex-wrap items-start gap-2 px-3 py-2 text-xs">
            <Badge tone={type === "Warning" ? "warning" : "info"}>{type}</Badge>
            <span className="font-medium">{x.reason ?? e.name}</span>
            {x.object && <span className="font-mono text-muted-foreground">{x.object}</span>}
            {x.count && x.count !== "1" && <span className="text-muted-foreground">×{x.count}</span>}
            <span className="ml-auto text-muted-foreground">{timeAgo(x.last_seen ?? e.created)}</span>
            {x.message && <div className="basis-full text-muted-foreground">{x.message}</div>}
          </div>
        );
      })}
    </div>
  );
}

/** Edit → diff → server-side dry-run → replace (kubectl edit semantics). */
function EditYaml({ original, namespace, onApplied }: { original: string; namespace?: string; onApplied: () => void }) {
  const { access } = useK8s();
  const [text, setText] = useState(original);
  const [result, setResult] = useState<K8sApplyResult>();
  const [confirm, setConfirm] = useState(false);
  const act = useClusterAction<K8sApplyResult>(access.agentId, access.cluster);
  useEffect(() => {
    setText(original);
  }, [original]);
  const changed = text !== original;
  const send = (dryRun: boolean) =>
    act.mutate(
      { kind: "k8s.apply", params: { yaml: text, namespace, dry_run: dryRun, strategy: "replace" } },
      {
        onSuccess: (r) => {
          setResult(r);
          setConfirm(false);
          if (!dryRun) onApplied();
        },
      },
    );
  return (
    <div className="space-y-3">
      {text.includes(REDACTED) && (
        <div className="rounded-lg border border-border bg-panel-2 px-3 py-2 text-xs text-muted-foreground">
          Redacted values ({REDACTED}) left as they are keep their current value in the cluster. Replace a placeholder to set a new value.
        </div>
      )}
      <div className="grid gap-3 xl:grid-cols-2">
        <div>
          <div className="mb-1 text-xs font-medium">Manifest</div>
          <CodeEditor
            value={text}
            onChange={(v) => {
              setText(v);
              setResult(undefined);
            }}
            height={460}
          />
        </div>
        <div>
          <div className="mb-1 text-xs font-medium">Changes vs. live object</div>
          <DiffView before={original} after={text} height={460} />
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" onClick={() => send(true)} disabled={act.isPending || !changed}>
          <Play className="h-4 w-4" /> Dry-run (server-side)
        </Button>
        <Button onClick={() => setConfirm(true)} disabled={act.isPending || !result?.dry_run}>
          <Upload className="h-4 w-4" /> Apply changes
        </Button>
        <Button variant="ghost" onClick={() => (setText(original), setResult(undefined))} disabled={!changed}>
          Reset
        </Button>
        {!result?.dry_run && <span className="text-xs text-muted-foreground">{changed ? "Run a dry-run first; Apply unlocks when it passes." : "Edit the manifest to enable dry-run."}</span>}
        {act.error && <ErrorBox error={act.error} className="w-full" />}
      </div>
      {result && <ApplyResultView result={result} />}
      <ConfirmDialog open={confirm} onClose={() => setConfirm(false)} onConfirm={() => send(false)} title="Apply changes" confirmLabel="Apply to cluster" danger={false} busy={act.isPending}>
        <p>
          The object is replaced with this manifest (fields you removed are removed). If someone changed it meanwhile, the apply fails instead of overwriting their change. The change is
          recorded in the audit log.
        </p>
      </ConfirmDialog>
    </div>
  );
}
