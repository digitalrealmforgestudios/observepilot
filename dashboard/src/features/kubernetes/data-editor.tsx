"use client";

// Key-value editor for ConfigMap and Secret data. Values are read with
// k8s.data.get (ConfigMap values redacted by key name, Secret values hidden);
// Secret values are revealed on demand with k8s.secret.get (admin / owner,
// audited, Secrets enabled on the agent). Changes are sent as a key diff
// (k8s.data: set / set_binary / delete) with the loaded resourceVersion, so
// a concurrent change is refused instead of overwritten, and untouched hidden
// or redacted values keep their live value.

import { useEffect, useMemo, useState } from "react";
import { Binary, Copy, Eye, EyeOff, KeyRound, Lock, Minus, Play, Plus, RotateCcw, Search, Undo2, Upload } from "lucide-react";
import { Badge, Button, ConfirmDialog, EmptyState, ErrorBox, Input, Skeleton, Textarea } from "@/components/ui";
import { useClusterAction, useClusterTask } from "@/lib/api/tasks";
import { cn, formatBytes } from "@/lib/utils";
import type { K8sData, K8sDataEntry } from "@/types/api";
import { useK8s } from "./context";

const KEY_RE = /^[-._a-zA-Z0-9]+$/;

interface Row {
  id: number;
  /** Key as loaded (undefined for a new key). */
  orig?: string;
  key: string;
  /** Current value (text, or base64 when binary). */
  value: string;
  binary: boolean;
  size: number;
  /** Loaded value unknown here (hidden Secret value / redacted ConfigMap value); typing replaces it. */
  unknown: boolean;
  redacted: boolean;
  /** Value typed by the user (sent as set). */
  edited: boolean;
  deleted: boolean;
}

let nextId = 1;

function toRows(entries: K8sDataEntry[], revealed?: Map<string, K8sDataEntry>): Row[] {
  return entries.map((e) => {
    const r = revealed?.get(e.key);
    const known = r ? !r.hidden : !e.hidden && !e.redacted;
    return {
      id: nextId++,
      orig: e.key,
      key: e.key,
      value: known ? ((r ?? e).value ?? "") : "",
      binary: !!(r ?? e).binary,
      size: e.size,
      unknown: !known,
      redacted: !!e.redacted,
      edited: false,
      deleted: false,
    };
  });
}

const isBase64 = (s: string) => /^[A-Za-z0-9+/]*={0,2}$/.test(s.replace(/\s+/g, "")) && s.replace(/\s+/g, "").length % 4 === 0;

/** The k8s.data parameters for the edits (undefined when nothing changed). */
function diff(rows: Row[]) {
  const set: Record<string, string> = {};
  const setBinary: Record<string, string> = {};
  const del = new Set<string>();
  for (const r of rows) {
    if (r.deleted) {
      if (r.orig) del.add(r.orig);
      continue;
    }
    const renamed = r.orig !== undefined && r.key !== r.orig;
    if (renamed) del.add(r.orig!);
    if (r.orig === undefined || renamed || r.edited) {
      if (r.binary) setBinary[r.key] = r.value.replace(/\s+/g, "");
      else set[r.key] = r.value;
    }
  }
  for (const k of [...Object.keys(set), ...Object.keys(setBinary)]) del.delete(k);
  const n = Object.keys(set).length + Object.keys(setBinary).length + del.size;
  return n ? { set, set_binary: setBinary, delete: Array.from(del), count: n } : undefined;
}

function problems(rows: Row[]): string[] {
  const out: string[] = [];
  const live = rows.filter((r) => !r.deleted);
  const seen = new Set<string>();
  for (const r of live) {
    if (!r.key.trim()) out.push("A key is empty.");
    else if (!KEY_RE.test(r.key)) out.push(`Key "${r.key}": letters, digits, '-', '_' and '.' only.`);
    else if (seen.has(r.key)) out.push(`Key "${r.key}" is duplicated.`);
    seen.add(r.key);
    if (r.orig !== undefined && r.key !== r.orig && r.unknown && !r.edited) out.push(`Key "${r.orig}": reveal or retype the value to rename it.`);
    if (r.binary && (r.orig === undefined || r.edited) && !isBase64(r.value)) out.push(`Key "${r.key}": binary values must be base64.`);
  }
  return Array.from(new Set(out));
}

export function DataEditor({ kind, namespace, name }: { kind: "configmap" | "secret"; namespace: string; name: string }) {
  const { access } = useK8s();
  const isSecret = kind === "secret";
  const ref = { kind, namespace, name };
  const q = useClusterTask<K8sData>("k8s.data.get", ref, { agentId: access.agentId, cluster: access.cluster, enabled: !!access.agent, staleTime: 0 });
  const reveal = useClusterAction<K8sData>(access.agentId, access.cluster);
  const act = useClusterAction<K8sData>(access.agentId, access.cluster);
  const [revealed, setRevealed] = useState<Map<string, K8sDataEntry>>();
  const [rows, setRows] = useState<Row[]>([]);
  const [shown, setShown] = useState<Set<number>>(new Set());
  const [filter, setFilter] = useState("");
  const [result, setResult] = useState<K8sData>();
  const [confirm, setConfirm] = useState(false);

  const data = q.data;
  const rv = data?.resource_version;
  // Reload the rows when the object changes (new resourceVersion) or values are revealed.
  useEffect(() => {
    if (!data) return;
    setRows(toRows(data.entries ?? [], revealed));
    setResult(undefined);
  }, [rv, revealed]); // eslint-disable-line react-hooks/exhaustive-deps

  const writable = access.writable && !data?.immutable;
  const changes = useMemo(() => diff(rows), [rows]);
  const issues = useMemo(() => problems(rows), [rows]);
  const update = (id: number, patch: Partial<Row>) => {
    setRows((rs) => rs.map((r) => (r.id === id ? { ...r, ...patch } : r)));
    setResult(undefined);
  };
  const hiddenCount = rows.filter((r) => r.unknown && !r.redacted).length;

  const doReveal = () =>
    reveal.mutate(
      { kind: "k8s.secret.get", params: ref },
      {
        onSuccess: (d) => {
          if (d.resource_version !== rv) q.refetch();
          setRevealed(new Map((d.entries ?? []).map((e) => [e.key, e])));
        },
      },
    );
  const send = (dryRun: boolean) => {
    if (!changes) return;
    act.mutate(
      {
        kind: "k8s.data",
        params: { kind, namespace, name, set: changes.set, set_binary: changes.set_binary, delete: changes.delete, resource_version: rv, dry_run: dryRun },
      },
      {
        onSuccess: (r) => {
          setResult(r);
          setConfirm(false);
          if (!dryRun) {
            setRevealed(undefined);
            setShown(new Set());
            q.refetch();
          }
        },
      },
    );
  };

  if (q.isLoading) return <Skeleton className="h-72" />;
  if (q.error) return <ErrorBox error={q.error} />;
  if (!data) return null;

  const f = filter.toLowerCase();
  const visible = rows.filter((r) => !f || r.key.toLowerCase().includes(f) || r.orig?.toLowerCase().includes(f));
  const masked = (r: Row) => isSecret && !r.unknown && !shown.has(r.id) && r.orig !== undefined && !r.edited;

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2 top-2 h-3.5 w-3.5 text-muted-foreground" />
          <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filter keys…" className="h-8 w-56 pl-7 text-xs" />
        </div>
        <span className="text-xs text-muted-foreground">
          {rows.filter((r) => !r.deleted).length} key(s)
          {data.type && (
            <>
              {" · "}
              <span className="font-mono">{data.type}</span>
            </>
          )}
        </span>
        {data.immutable && (
          <Badge tone="warning">
            <Lock className="h-3 w-3" /> immutable
          </Badge>
        )}
        <div className="ml-auto flex items-center gap-2">
          {isSecret && hiddenCount > 0 && (
            <Button
              size="sm"
              variant="outline"
              onClick={doReveal}
              disabled={!access.canRevealSecrets || reveal.isPending}
              title={access.canRevealSecrets ? "Decode the values on the agent (audited)" : "Needs the admin / owner role and Secrets enabled on the agent"}
            >
              <Eye className="h-3.5 w-3.5" /> {reveal.isPending ? "Revealing…" : "Reveal values"}
            </Button>
          )}
          {isSecret && revealed && (
            <Button size="sm" variant="ghost" onClick={() => (setRevealed(undefined), setShown(new Set()))} disabled={!!changes}>
              <EyeOff className="h-3.5 w-3.5" /> Hide values
            </Button>
          )}
        </div>
      </div>
      {reveal.error && <ErrorBox error={reveal.error} />}
      {isSecret && hiddenCount > 0 && (
        <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <KeyRound className="h-3.5 w-3.5" /> Values are hidden. {writable ? "You can replace a value without revealing it; untouched values are kept. " : ""}Revealing is recorded in the audit log.
        </p>
      )}

      {!visible.length ? (
        <EmptyState title={rows.length ? "No key matches the filter" : "No data keys"} icon={KeyRound} />
      ) : (
        <div className="space-y-2">
          {visible.map((r) => (
            <div key={r.id} className={cn("overflow-hidden rounded-lg border", r.deleted ? "border-danger/40 opacity-60" : r.orig === undefined || r.edited || r.key !== r.orig ? "border-primary/50" : "border-border")}>
              <div className="flex flex-wrap items-center gap-2 border-b bg-panel-2 px-2 py-1.5">
                {writable && !r.deleted ? (
                  <Input value={r.key} onChange={(e) => update(r.id, { key: e.target.value })} className="h-7 w-72 max-w-full font-mono text-xs" placeholder="KEY" aria-label="Key" />
                ) : (
                  <span className={cn("px-1 font-mono text-xs text-[#8AB8FF]", r.deleted && "line-through")}>{r.key}</span>
                )}
                {r.binary && (
                  <Badge tone="accent" title="Shown and edited as base64">
                    <Binary className="h-3 w-3" /> base64
                  </Badge>
                )}
                {r.redacted && !r.edited && <Badge tone="warning">redacted by agent</Badge>}
                {r.unknown && !r.redacted && !r.edited && <Badge>hidden</Badge>}
                {r.orig === undefined && <Badge tone="info">new</Badge>}
                {r.orig !== undefined && r.key !== r.orig && !r.deleted && <Badge tone="info">renamed from {r.orig}</Badge>}
                {r.edited && r.orig !== undefined && <Badge tone="info">modified</Badge>}
                <span className="ml-auto text-[10px] tabular-nums text-muted-foreground">{formatBytes(r.edited || r.orig === undefined ? new TextEncoder().encode(r.value).length : r.size)}</span>
                {isSecret && !r.unknown && (
                  <IconBtn label={shown.has(r.id) ? "Mask value" : "Show value"} onClick={() => setShown((s) => toggle(s, r.id))}>
                    {shown.has(r.id) ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                  </IconBtn>
                )}
                {(!r.unknown || r.edited) && (
                  <IconBtn label="Copy value" onClick={() => navigator.clipboard?.writeText(r.value)}>
                    <Copy className="h-3.5 w-3.5" />
                  </IconBtn>
                )}
                {writable && (r.deleted || r.edited || r.key !== r.orig) && r.orig !== undefined && (
                  <IconBtn label="Undo changes to this key" onClick={() => undoRow(r)}>
                    <Undo2 className="h-3.5 w-3.5" />
                  </IconBtn>
                )}
                {writable && !r.deleted && (
                  <IconBtn label="Remove key" danger onClick={() => (r.orig === undefined ? setRows((rs) => rs.filter((x) => x.id !== r.id)) : update(r.id, { deleted: true }))}>
                    <Minus className="h-3.5 w-3.5" />
                  </IconBtn>
                )}
              </div>
              {r.deleted ? (
                <div className="bg-[#0b0d12] px-3 py-2 text-[11px] text-danger">Will be removed.</div>
              ) : masked(r) ? (
                <button onClick={() => setShown((s) => toggle(s, r.id))} className="block w-full bg-[#0b0d12] px-3 py-2 text-left font-mono text-[12px] tracking-widest text-[#c9d1d9]/60 hover:text-[#c9d1d9]">
                  ••••••••••••
                </button>
              ) : writable ? (
                <Textarea
                  value={r.value}
                  onChange={(e) => update(r.id, { value: e.target.value, edited: !(r.unknown && e.target.value === "") })}
                  placeholder={r.unknown ? (r.redacted ? "Redacted by the agent — type a new value to replace it, or leave empty to keep it" : "Hidden — type a new value to replace it, or leave empty to keep it") : "value"}
                  rows={Math.min(14, Math.max(r.unknown ? 1 : 2, r.value.split("\n").length))}
                  spellCheck={false}
                  className="rounded-none border-0 bg-[#0b0d12] font-mono text-[12px] text-[#c9d1d9]"
                />
              ) : (
                <pre className={cn("max-h-64 overflow-auto whitespace-pre-wrap break-all bg-[#0b0d12] px-3 py-2 font-mono text-[12px] text-[#c9d1d9]", r.unknown && "italic text-muted-foreground")}>
                  {r.unknown ? (r.redacted ? "redacted by the agent" : "hidden") : r.value || " "}
                </pre>
              )}
            </div>
          ))}
        </div>
      )}

      {writable && (
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => addRow(false)}>
            <Plus className="h-3.5 w-3.5" /> Add key
          </Button>
          <Button variant="ghost" size="sm" onClick={() => addRow(true)} title="Value entered as base64 (binary data)">
            <Binary className="h-3.5 w-3.5" /> Add binary key
          </Button>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {changes && <span className="text-xs text-muted-foreground">{changes.count} change(s)</span>}
            <Button variant="ghost" size="sm" onClick={() => (setRows(toRows(data.entries ?? [], revealed)), setResult(undefined))} disabled={!changes}>
              <RotateCcw className="h-3.5 w-3.5" /> Reset
            </Button>
            <Button variant="outline" size="sm" onClick={() => send(true)} disabled={act.isPending || !changes || issues.length > 0}>
              <Play className="h-3.5 w-3.5" /> Dry-run
            </Button>
            <Button size="sm" onClick={() => setConfirm(true)} disabled={act.isPending || !changes || issues.length > 0 || !result?.dry_run}>
              <Upload className="h-3.5 w-3.5" /> Save {isSecret ? "Secret" : "ConfigMap"}
            </Button>
          </div>
        </div>
      )}
      {!writable && data.immutable && access.writable && <p className="text-xs text-muted-foreground">This object is immutable: delete and recreate it to change its data.</p>}
      {issues.length > 0 && (
        <ul className="space-y-0.5 text-xs text-danger">
          {issues.map((i) => (
            <li key={i}>{i}</li>
          ))}
        </ul>
      )}
      {act.error && <ErrorBox error={act.error} />}
      {result && <p className={cn("text-xs", result.dry_run ? "text-muted-foreground" : "text-success")}>{result.message ?? (result.dry_run ? "Dry-run OK" : "Saved")}{result.dry_run ? " — review the changes, then Save." : ""}</p>}
      {changes && (
        <div className="rounded-lg border border-border bg-panel-2 px-3 py-2 text-xs">
          <div className="mb-1 font-medium">Pending changes</div>
          <ul className="space-y-0.5 font-mono text-[11px]">
            {Object.keys(changes.set)
              .concat(Object.keys(changes.set_binary))
              .map((k) => (
                <li key={`s-${k}`} className="text-success">
                  ~ {k}
                </li>
              ))}
            {changes.delete.map((k) => (
              <li key={`d-${k}`} className="text-danger">
                - {k}
              </li>
            ))}
          </ul>
        </div>
      )}
      <ConfirmDialog
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={() => send(false)}
        title={`Save ${isSecret ? "Secret" : "ConfigMap"} ${name}`}
        confirmLabel="Save"
        danger={!!changes?.delete.length}
        busy={act.isPending}
      >
        <p>
          {changes?.count} key change(s) are written to {namespace}/{name}. Pods read the new data only after a restart (environment variables) or after the kubelet sync period
          (mounted files): consider a rollout restart of the workloads that use it. The audit log records the key names, never the values.
        </p>
      </ConfirmDialog>
    </div>
  );

  function addRow(binary: boolean) {
    setRows((rs) => [...rs, { id: nextId++, key: "", value: "", binary, size: 0, unknown: false, redacted: false, edited: true, deleted: false }]);
    setFilter("");
    setResult(undefined);
  }

  function undoRow(r: Row) {
    const fresh = toRows((data?.entries ?? []).filter((e) => e.key === r.orig), revealed)[0];
    if (fresh) setRows((rs) => rs.map((x) => (x.id === r.id ? { ...fresh, id: r.id } : x)));
    setResult(undefined);
  }
}

function toggle(s: Set<number>, id: number): Set<number> {
  const n = new Set(s);
  if (n.has(id)) n.delete(id);
  else n.add(id);
  return n;
}

function IconBtn({ label, onClick, danger, children }: { label: string; onClick: () => void; danger?: boolean; children: React.ReactNode }) {
  return (
    <button onClick={onClick} title={label} aria-label={label} className={cn("rounded p-1 text-muted-foreground hover:bg-muted", danger ? "hover:text-danger" : "hover:text-foreground")}>
      {children}
    </button>
  );
}
