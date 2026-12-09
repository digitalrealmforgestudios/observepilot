"use client";

// Kubernetes write actions: delete, scale, rollout restart, evict,
// cordon / uncordon / drain, CronJob trigger / suspend / resume, and the
// "Create" (server-side apply) dialog. Every action runs on the agent
// selected by the page (k8s.* write tasks): it needs the admin / owner role
// and Kubernetes actions enabled on that agent, and it is audited.

import { useEffect, useState } from "react";
import { BookOpen, Pause, Play, PlusCircle, RotateCw, Scaling, ShieldOff, Trash2, Upload, Wrench } from "lucide-react";
import { Panel } from "@/components/panels/panel";
import { CodeEditor } from "@/components/code/code-view";
import { Badge, Button, ConfirmDialog, ErrorBox, Input, Modal, Select } from "@/components/ui";
import { useClusterAction } from "@/lib/api/tasks";
import type { K8sApplyResult, K8sNodeResult, K8sObject, K8sObjectSummary } from "@/types/api";
import { singleNamespace, useK8s } from "./context";
import { kindKey, RESTARTABLE, SCALABLE, TEMPLATES } from "./templates";

export const REDACTED = "••••••••";

/** Explains how to enable write actions when they are off. */
export function ActionsHint({ compact }: { compact?: boolean }) {
  const { access } = useK8s();
  if (access.writable || !access.agent) return null;
  if (!access.canOperate) {
    return compact ? null : (
      <Hint>
        Read-only: changing cluster objects needs the <b>admin</b> or <b>owner</b> role in this organization.
      </Hint>
    );
  }
  return (
    <Hint>
      Write actions (create / edit / delete / scale / evict / drain) are disabled on agent <span className="font-mono">{access.agent.hostname}</span>. Re-run the installer with{" "}
      <code className="font-mono">OBSERVEPILOT_PROFILES=kubernetes OBSERVEPILOT_K8S_ACTIONS=1</code>, or set <code className="font-mono">OBSERVEPILOT_ACTIONS_ENABLED=true</code> and{" "}
      <code className="font-mono">OBSERVEPILOT_ACTIONS_ALLOW=kubernetes</code> on the agent and grant the operate RBAC. Add{" "}
      <code className="font-mono">OBSERVEPILOT_K8S_SECRETS=1</code> to read and edit Secrets.
    </Hint>
  );
}

function Hint({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex items-start gap-2 rounded-lg border border-border bg-panel-2 px-3 py-2 text-xs text-muted-foreground">
      <BookOpen className="mt-0.5 h-3.5 w-3.5 shrink-0" />
      <div>{children}</div>
    </div>
  );
}

function useAction<T>() {
  const { access } = useK8s();
  return useClusterAction<T>(access.agentId, access.cluster);
}

export type ActionId = "delete" | "scale" | "restart" | "evict" | "cordon" | "uncordon" | "drain" | "trigger" | "suspend" | "resume";

/** Actions available for an object kind. */
export function actionsFor(obj: K8sObjectSummary): ActionId[] {
  const k = kindKey(obj.kind);
  const out: ActionId[] = [];
  if (SCALABLE.has(k)) out.push("scale");
  if (RESTARTABLE.has(k)) out.push("restart");
  if (k === "pod") out.push("evict");
  if (k === "node") out.push(obj.extra?.unschedulable === "true" || /SchedulingDisabled/i.test(obj.status ?? "") ? "uncordon" : "cordon", "drain");
  if (k === "cronjob") out.push("trigger", obj.extra?.suspend === "true" ? "resume" : "suspend");
  out.push("delete");
  return out;
}

const META: Record<ActionId, { label: string; icon: React.ComponentType<{ className?: string }>; danger?: boolean }> = {
  delete: { label: "Delete", icon: Trash2, danger: true },
  scale: { label: "Scale", icon: Scaling },
  restart: { label: "Rollout restart", icon: RotateCw },
  evict: { label: "Evict", icon: ShieldOff, danger: true },
  cordon: { label: "Cordon", icon: Pause },
  uncordon: { label: "Uncordon", icon: Play },
  drain: { label: "Drain", icon: Wrench, danger: true },
  trigger: { label: "Run now", icon: Play },
  suspend: { label: "Suspend", icon: Pause },
  resume: { label: "Resume", icon: Play },
};

/** Row of action buttons for one object (renders nothing when read-only). */
export function ObjectActions({ obj, onDone, size = "sm" }: { obj: K8sObjectSummary; onDone?: (msg: string, deleted?: boolean) => void; size?: "xs" | "sm" }) {
  const { access } = useK8s();
  const [open, setOpen] = useState<ActionId | null>(null);
  if (!access.writable) return null;
  return (
    <>
      {actionsFor(obj).map((a) => {
        const M = META[a];
        return (
          <Button key={a} size={size} variant="outline" className={M.danger ? "text-danger hover:text-danger" : undefined} onClick={() => setOpen(a)}>
            <M.icon className="h-3.5 w-3.5" /> {M.label}
          </Button>
        );
      })}
      {open && <ActionDialog action={open} obj={obj} onClose={() => setOpen(null)} onDone={(m, d) => (setOpen(null), onDone?.(m, d))} />}
    </>
  );
}

function ActionDialog({ action, obj, onClose, onDone }: { action: ActionId; obj: K8sObjectSummary; onClose: () => void; onDone: (msg: string, deleted?: boolean) => void }) {
  const act = useAction<K8sObject & K8sNodeResult>();
  const [propagation, setPropagation] = useState("background");
  const [grace, setGrace] = useState("");
  const [force, setForce] = useState(false);
  const desired = Number((obj.ready ?? "").split("/")[1] ?? obj.extra?.replicas ?? 1) || 0;
  const [replicas, setReplicas] = useState(String(desired));
  const [nodeResult, setNodeResult] = useState<K8sNodeResult>();
  const ref = { kind: obj.kind, namespace: obj.namespace, name: obj.name };
  const id = `${obj.namespace ? `${obj.namespace}/` : ""}${obj.name}`;

  const run = () => {
    let kind = "";
    let params: unknown = ref;
    switch (action) {
      case "delete":
        kind = "k8s.delete";
        params = { ...ref, propagation, grace_seconds: grace === "" ? undefined : Number(grace) };
        break;
      case "scale":
        kind = "k8s.scale";
        params = { ...ref, replicas: Number(replicas) };
        break;
      case "restart":
        kind = "k8s.restart";
        break;
      case "evict":
        kind = "k8s.evict";
        break;
      case "cordon":
      case "uncordon":
      case "drain":
        kind = "k8s.node";
        params = { name: obj.name, op: action, force };
        break;
      case "trigger":
      case "suspend":
      case "resume":
        kind = "k8s.cronjob";
        params = { namespace: obj.namespace, name: obj.name, op: action };
        break;
    }
    act.mutate(
      { kind, params },
      {
        onSuccess: (r) => {
          if (action === "drain") {
            setNodeResult(r);
            return;
          }
          onDone(r?.message ?? `${META[action].label} done`, action === "delete");
        },
      },
    );
  };

  if (nodeResult) {
    return (
      <Modal open onClose={() => onDone(nodeResult.message)} title={`Drain ${obj.name}`} icon={Wrench} size="md" footer={<Button onClick={() => onDone(nodeResult.message)}>Close</Button>}>
        <NodeResultView r={nodeResult} />
      </Modal>
    );
  }

  const danger = !!META[action].danger || action === "scale";
  const typed = action === "delete" || action === "drain" || action === "evict" ? obj.name : undefined;
  return (
    <ConfirmDialog open onClose={onClose} onConfirm={run} title={`${META[action].label} ${obj.kind} ${id}`} confirmLabel={META[action].label} confirmText={typed} danger={danger} busy={act.isPending}>
      {action === "delete" && (
        <>
          <p>The object is deleted from the cluster. Owned objects follow the propagation policy.</p>
          <div className="grid grid-cols-2 gap-2">
            <label className="text-xs">
              <span className="mb-1 block text-muted-foreground">Propagation</span>
              <Select value={propagation} onChange={(e) => setPropagation(e.target.value)} className="h-8 w-full text-xs">
                <option value="background">Background (default)</option>
                <option value="foreground">Foreground (wait for dependents)</option>
                <option value="orphan">Orphan dependents</option>
              </Select>
            </label>
            <label className="text-xs">
              <span className="mb-1 block text-muted-foreground">Grace period (s, optional)</span>
              <Input type="number" min={0} value={grace} onChange={(e) => setGrace(e.target.value)} placeholder="default" className="h-8 text-xs" />
            </label>
          </div>
        </>
      )}
      {action === "scale" && (
        <label className="block text-xs">
          <span className="mb-1 block text-muted-foreground">Replicas (currently {desired})</span>
          <Input type="number" min={0} value={replicas} onChange={(e) => setReplicas(e.target.value)} className="h-9 w-32" autoFocus />
          {obj.extra?.hpa && <span className="mt-1 block text-warning">An HPA manages this workload; it may override the value.</span>}
        </label>
      )}
      {action === "restart" && <p>All pods are replaced gradually according to the update strategy (same as kubectl rollout restart).</p>}
      {action === "evict" && <p>The pod is evicted through the Eviction API (PodDisruptionBudgets are respected). Its controller creates a replacement; standalone pods are not recreated.</p>}
      {action === "cordon" && <p>The node is marked unschedulable. Running pods stay; new pods are not scheduled here.</p>}
      {action === "uncordon" && <p>The node accepts new pods again.</p>}
      {action === "drain" && (
        <>
          <p>The node is cordoned and every pod is evicted (DaemonSet and mirror pods are skipped; PodDisruptionBudgets are respected).</p>
          <label className="flex items-center gap-2 text-xs">
            <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} /> Also evict pods without a controller (they are not recreated)
          </label>
        </>
      )}
      {action === "trigger" && <p>A Job is created now from the CronJob&apos;s job template.</p>}
      {action === "suspend" && <p>No new Jobs are scheduled until the CronJob is resumed. Running Jobs continue.</p>}
      {action === "resume" && <p>The CronJob schedules Jobs again.</p>}
      {act.error && <ErrorBox error={act.error} />}
    </ConfirmDialog>
  );
}

function NodeResultView({ r }: { r: K8sNodeResult }) {
  const list = (title: string, items: string[] | undefined, tone: "success" | "neutral" | "danger") =>
    items?.length ? (
      <div>
        <div className="mb-1 text-xs font-medium">
          {title} <Badge tone={tone}>{items.length}</Badge>
        </div>
        <div className="max-h-40 overflow-auto rounded border border-border bg-panel-2 p-2 font-mono text-[11px]">
          {items.map((i) => (
            <div key={i}>{i}</div>
          ))}
        </div>
      </div>
    ) : null;
  return (
    <div className="space-y-3 text-sm">
      <p>{r.message}</p>
      {list("Evicted", r.evicted, "success")}
      {list("Skipped", r.skipped, "neutral")}
      {list("Failed", r.failed, "danger")}
    </div>
  );
}

// ── Create / apply ───────────────────────────────────────────────────────

export function ApplyResultView({ result }: { result: K8sApplyResult }) {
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

/** "Create" button + dialog: templates → edit → server-side dry-run → apply. */
export function CreateButton() {
  const { access } = useK8s();
  const [open, setOpen] = useState(false);
  if (!access.writable) return null;
  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        <PlusCircle className="h-3.5 w-3.5" /> Create
      </Button>
      <ApplyModal open={open} onClose={() => setOpen(false)} />
    </>
  );
}

export function ApplyModal({ open, onClose, initialYaml }: { open: boolean; onClose: () => void; initialYaml?: string }) {
  const { vars, access } = useK8s();
  const defNs = singleNamespace(vars) ?? "default";
  const [tpl, setTpl] = useState("deployment");
  const [text, setText] = useState(initialYaml ?? TEMPLATES[0].yaml(defNs));
  const [nsName, setNsName] = useState(defNs);
  const [force, setForce] = useState(false);
  const [result, setResult] = useState<K8sApplyResult>();
  const [confirm, setConfirm] = useState(false);
  const act = useAction<K8sApplyResult>();
  useEffect(() => {
    if (open) {
      setResult(undefined);
      setNsName(defNs);
      if (initialYaml) setText(initialYaml);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const pick = (id: string) => {
    setTpl(id);
    setText(TEMPLATES.find((t) => t.id === id)?.yaml(nsName || "default") ?? "");
    setResult(undefined);
  };
  const send = (dryRun: boolean) =>
    act.mutate(
      { kind: "k8s.apply", params: { yaml: text, namespace: nsName || undefined, dry_run: dryRun, force, strategy: "apply" } },
      {
        onSuccess: (r) => {
          setResult(r);
          setConfirm(false);
        },
      },
    );
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      icon={Upload}
      title="Create / apply YAML"
      description={`Server-side apply of one or more documents (--- separated). Creates missing objects and updates existing ones.${access.secrets ? "" : " Secrets are refused by this agent."}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button variant="outline" onClick={() => send(true)} disabled={act.isPending || !text.trim()}>
            <Play className="h-4 w-4" /> Dry-run
          </Button>
          <Button onClick={() => setConfirm(true)} disabled={act.isPending || !result?.dry_run}>
            <Upload className="h-4 w-4" /> Apply
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap items-end gap-3">
          {!initialYaml && (
            <label className="block">
              <span className="mb-1 block text-xs font-medium">Template</span>
              <Select value={tpl} onChange={(e) => pick(e.target.value)} className="h-8 text-xs">
                {TEMPLATES.filter((t) => t.id !== "secret" || access.secrets).map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.label}
                  </option>
                ))}
              </Select>
            </label>
          )}
          <label className="block">
            <span className="mb-1 block text-xs font-medium">Default namespace</span>
            <Input value={nsName} onChange={(e) => setNsName(e.target.value)} placeholder="default" className="h-8 w-44 font-mono text-xs" />
          </label>
          <label className="flex items-center gap-2 pb-1.5 text-xs" title="Take ownership of fields managed by another tool (kubectl, Helm, …)">
            <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} /> Force conflicts
          </label>
        </div>
        <CodeEditor
          value={text}
          onChange={(v) => {
            setText(v);
            setResult(undefined);
          }}
          height={400}
        />
        {act.error && <ErrorBox error={act.error} />}
        {result && <ApplyResultView result={result} />}
        {!result?.dry_run && <p className="text-xs text-muted-foreground">Run a dry-run first — Apply unlocks once the API server has validated the manifest.</p>}
      </div>
      <ConfirmDialog open={confirm} onClose={() => setConfirm(false)} onConfirm={() => send(false)} title="Apply to cluster" confirmLabel="Apply" danger={false} busy={act.isPending}>
        <p>The dry-run passed. Apply {result?.objects.length ?? 0} object(s)? The change is recorded in the audit log.</p>
      </ConfirmDialog>
    </Modal>
  );
}
