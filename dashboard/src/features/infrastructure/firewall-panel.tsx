"use client";

import { useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { BookOpen, Plus, Power, PowerOff, RefreshCw, RotateCw, Shield, ShieldAlert, ShieldCheck, ShieldOff, Trash2 } from "lucide-react";
import { useCanOperate, useServerAction, useServerTask } from "@/lib/api/tasks";
import { DataTable } from "@/components/tables/data-table";
import { Panel, StatPanel } from "@/components/panels/panel";
import { SEMANTIC } from "@/components/charts/echarts";
import { Badge, Button, ConfirmDialog, EmptyState, ErrorBox, Input, Modal, Segmented, Select, Skeleton } from "@/components/ui";
import { cn } from "@/lib/utils";
import type { AgentActions, FirewallRule, FirewallRuleParams, FirewallStatus } from "@/types/api";

type ProtoView = "all" | "tcp" | "udp" | "any";

const ACTION_TONE: Record<string, "success" | "danger" | "warning" | "info"> = { allow: "success", deny: "danger", reject: "danger", limit: "warning" };

/** Whether UFW lets a listening port through (incoming, from anywhere). */
export function firewallVerdict(port: number, proto: string, fw?: FirewallStatus): { label: string; tone: "success" | "danger" | "warning" | "neutral" | "info" } {
  if (!fw) return { label: "unknown", tone: "neutral" };
  if (!fw.installed) return { label: "no UFW", tone: "neutral" };
  if (!fw.active) return { label: "open (UFW inactive)", tone: "warning" };
  const p = proto.replace("6", "");
  const matches = (r: FirewallRule) => {
    if (r.direction !== "in") return false;
    if (r.protocol !== "any" && r.protocol !== p) return false;
    const spec = r.port.includes("(") ? r.port.slice(r.port.indexOf("(") + 1, -1) : r.port;
    if (spec === "any") return true;
    return spec.split(",").some((part) => {
      const [lo, hi] = part.split(":").map(Number);
      return hi ? port >= lo && port <= hi : port === lo;
    });
  };
  const rule = fw.rules.find(matches);
  if (rule) {
    if (rule.action === "allow" || rule.action === "limit") return rule.from === "any" ? { label: rule.action === "limit" ? "allowed (rate-limited)" : "allowed from anywhere", tone: "warning" } : { label: `allowed from ${rule.from}`, tone: "info" };
    return { label: "blocked by rule", tone: "success" };
  }
  return fw.defaults.incoming === "allow" ? { label: "open (default allow)", tone: "warning" } : { label: "blocked (default deny)", tone: "success" };
}

export function FirewallPanel({ serverId, hostname }: { serverId: string; hostname: string }) {
  const st = useServerTask<FirewallStatus>(serverId, "firewall.status");
  const acts = useServerTask<AgentActions>(serverId, "agent.actions");
  const action = useServerAction<FirewallStatus>(serverId);
  const canOperate = useCanOperate();
  const [view, setView] = useState<ProtoView>("all");
  const [v6, setV6] = useState(true);
  const [adding, setAdding] = useState(false);
  const [confirm, setConfirm] = useState<{ title: string; body: React.ReactNode; run: (force: boolean) => void; typed?: boolean; label: string } | null>(null);
  const [guard, setGuard] = useState<{ message: string; retry: () => void } | null>(null);

  const fw = st.data;
  const agentWritable = !!fw?.writable && !!acts.data?.allowed?.includes("firewall");
  const writable = agentWritable && canOperate;

  const exec = (kind: string, params: object, onDone?: () => void) =>
    action.mutate(
      { kind, params },
      {
        onSuccess: () => {
          setConfirm(null);
          setGuard(null);
          onDone?.();
          st.refetch();
        },
        onError: (e) => {
          const msg = e instanceof Error ? e.message : String(e);
          if (/lock you out/i.test(msg)) {
            setConfirm(null);
            setGuard({ message: msg, retry: () => exec(kind, { ...params, force: true }, onDone) });
          }
        },
      },
    );

  if (st.isLoading) return <Skeleton className="h-80" />;
  if (st.error) return <ErrorBox error={st.error} />;
  if (!fw) return null;
  if (!fw.installed) {
    return (
      <EmptyState title="UFW is not installed on this server" icon={ShieldOff}>
        Install it with <code className="font-mono text-xs">sudo apt install ufw</code> (Debian / Ubuntu). Other firewalls (firewalld, nftables) are not managed yet.
      </EmptyState>
    );
  }
  const rules = fw.rules.filter((r) => (view === "all" || r.protocol === view) && (v6 || !r.ipv6));
  const count = (p: string) => fw.rules.filter((r) => r.protocol === p && (v6 || !r.ipv6)).length;

  const cols: ColumnDef<FirewallRule, unknown>[] = [
    { header: "#", accessorKey: "number", cell: (c) => <span className="font-mono text-xs text-muted-foreground">{String(c.getValue())}</span> },
    { header: "Action", accessorKey: "action", cell: (c) => <Badge tone={ACTION_TONE[String(c.getValue())] ?? "neutral"}>{String(c.getValue()).toUpperCase()}</Badge> },
    { header: "Dir", accessorKey: "direction", cell: (c) => <span className="text-xs">{c.getValue() === "in" ? "IN" : "OUT"}{c.row.original.interface ? ` on ${c.row.original.interface}` : ""}</span> },
    { header: "Port", accessorKey: "port", cell: (c) => <span className="font-mono text-sm font-medium">{String(c.getValue())}</span> },
    { header: "Proto", accessorKey: "protocol", cell: (c) => <Badge tone={c.getValue() === "tcp" ? "info" : c.getValue() === "udp" ? "accent" : "neutral"}>{String(c.getValue())}</Badge> },
    { header: "From", accessorKey: "from", cell: (c) => <span className={cn("font-mono text-xs", c.getValue() === "any" && "text-warning")}>{String(c.getValue())}{c.row.original.from_port ? `:${c.row.original.from_port}` : ""}</span> },
    { header: "To", accessorKey: "to", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "IP", accessorKey: "ipv6", cell: (c) => <span className="text-xs text-muted-foreground">{c.getValue() ? "v6" : "v4"}</span> },
    { header: "Comment", accessorKey: "comment", cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue() ?? "")}</span> },
  ];
  if (writable) {
    cols.push({
      header: "",
      id: "del",
      enableSorting: false,
      cell: (c) => {
        const r = c.row.original;
        const spec = r.port.includes("(") ? r.port.slice(r.port.indexOf("(") + 1, -1) : r.port;
        return (
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Delete rule"
            onClick={() =>
              setConfirm({
                title: `Delete rule #${r.number}`,
                label: "Delete rule",
                body: (
                  <p>
                    <span className="font-mono">
                      ufw delete {r.action} {r.direction} {r.protocol !== "any" ? `proto ${r.protocol} ` : ""}from {r.from} to {r.to}
                      {spec !== "any" ? ` port ${spec}` : ""}
                    </span>
                  </p>
                ),
                run: (force) =>
                  exec("firewall.rule", { op: "delete", action: r.action, direction: r.direction, protocol: r.protocol, port: spec === "any" ? "" : spec, from: r.from, to: r.to, force } satisfies FirewallRuleParams),
              })
            }
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        );
      },
    });
  }

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel
          title="Firewall"
          icon={fw.active ? ShieldCheck : ShieldAlert}
          display={fw.active ? "Active" : "Inactive"}
          color={fw.active ? SEMANTIC.ok : SEMANTIC.crit}
          sub={`UFW · logging ${fw.logging || "off"}`}
        />
        <StatPanel title="Default incoming" display={fw.defaults.incoming || "—"} color={fw.defaults.incoming === "allow" ? SEMANTIC.crit : SEMANTIC.ok} sub="policy for unmatched traffic" />
        <StatPanel title="Default outgoing" display={fw.defaults.outgoing || "—"} color={SEMANTIC.info} sub={`routed: ${fw.defaults.routed || "—"}`} />
        <StatPanel title="Rules" value={fw.rules.length} unit="count" color={SEMANTIC.info} sub={`${count("tcp")} tcp · ${count("udp")} udp · ${count("any")} any`} />
        <StatPanel title="Open to anywhere" value={fw.rules.filter((r) => r.direction === "in" && r.from === "any" && r.action !== "deny" && r.action !== "reject").length} unit="count" color={SEMANTIC.warn} sub="allow rules from any source" />
        <StatPanel title="Remote control" display={writable ? "Enabled" : "Read-only"} color={writable ? SEMANTIC.warn : SEMANTIC.muted} sub={writable ? "changes are audited" : !canOperate ? "your role: view only" : "disabled on agent"} />
      </div>

      {fw.note && <div className="rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning">{fw.note}</div>}
      {!agentWritable && (
        <div className="flex items-start gap-2 rounded-lg border border-border bg-panel-2 px-3 py-2 text-xs text-muted-foreground">
          <BookOpen className="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span>
            Remote firewall changes are <b className="text-foreground">disabled</b> on this agent (default). To manage UFW from here, enable the <code className="font-mono">firewall-admin</code> capability profile and{" "}
            <code className="font-mono">actions: {"{"} enabled: true, allow: [firewall] {"}"}</code> in the server&apos;s agent.yaml (see docs/agent/remote-actions.md).
          </span>
        </div>
      )}
      {action.error && !guard && <ErrorBox error={action.error} />}

      <Panel
        title="Rules"
        icon={Shield}
        actions={
          <div className="flex flex-wrap items-center gap-1.5">
            <Button size="xs" variant="ghost" onClick={() => st.refetch()}>
              <RefreshCw className={cn("h-3 w-3", st.isFetching && "animate-spin")} /> Refresh
            </Button>
            {writable && (
              <>
                <Button size="xs" variant="outline" onClick={() => exec("firewall.state", { op: "reload" })} disabled={action.isPending}>
                  <RotateCw className="h-3 w-3" /> Reload
                </Button>
                {fw.active ? (
                  <Button
                    size="xs"
                    variant="outline"
                    onClick={() =>
                      setConfirm({ title: "Disable UFW", label: "Disable firewall", typed: true, body: <p>All traffic will be allowed until the firewall is enabled again.</p>, run: () => exec("firewall.state", { op: "disable" }) })
                    }
                  >
                    <PowerOff className="h-3 w-3" /> Disable
                  </Button>
                ) : (
                  <Button
                    size="xs"
                    variant="outline"
                    onClick={() =>
                      setConfirm({ title: "Enable UFW", label: "Enable firewall", typed: true, body: <p>Traffic not matched by an allow rule will be handled by the default policies.</p>, run: (force) => exec("firewall.state", { op: "enable", force }) })
                    }
                  >
                    <Power className="h-3 w-3" /> Enable
                  </Button>
                )}
                <Button size="xs" onClick={() => setAdding(true)}>
                  <Plus className="h-3 w-3" /> Add rule
                </Button>
              </>
            )}
          </div>
        }
      >
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <Segmented
            value={view}
            onChange={setView}
            size="xs"
            options={[
              { id: "all", label: `All ${fw.rules.filter((r) => v6 || !r.ipv6).length}` },
              { id: "tcp", label: `TCP ${count("tcp")}` },
              { id: "udp", label: `UDP ${count("udp")}` },
              { id: "any", label: `Any ${count("any")}` },
            ]}
          />
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <input type="checkbox" checked={v6} onChange={(e) => setV6(e.target.checked)} className="accent-[hsl(var(--primary))]" /> include IPv6
          </label>
        </div>
        <DataTable data={rules} columns={cols} hideSearch={rules.length < 10} pageSize={100} empty={fw.rules.length ? "No rule matches the filter" : "No rules — only the default policies apply"} />
      </Panel>

      <AddRuleModal open={adding} onClose={() => setAdding(false)} busy={action.isPending} onSubmit={(p) => exec("firewall.rule", p, () => setAdding(false))} />

      <ConfirmDialog
        open={!!confirm}
        onClose={() => setConfirm(null)}
        onConfirm={() => confirm?.run(false)}
        title={confirm?.title}
        confirmLabel={confirm?.label}
        confirmText={confirm?.typed ? hostname : undefined}
        busy={action.isPending}
      >
        {confirm?.body}
        <p className="text-xs text-muted-foreground">Runs on {hostname} through the agent and is recorded in the audit log.</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={!!guard}
        onClose={() => setGuard(null)}
        onConfirm={() => guard?.retry()}
        title="SSH lock-out risk"
        confirmLabel="I have other access — continue"
        confirmText={hostname}
        busy={action.isPending}
      >
        <p className="text-danger">{guard?.message}</p>
        <p>Make sure you have console access or another allowed management path before continuing.</p>
      </ConfirmDialog>
    </div>
  );
}

const PRESETS: { label: string; p: Partial<FirewallRuleParams> }[] = [
  { label: "SSH", p: { action: "limit", protocol: "tcp", port: "22", comment: "ssh" } },
  { label: "HTTP", p: { action: "allow", protocol: "tcp", port: "80", comment: "http" } },
  { label: "HTTPS", p: { action: "allow", protocol: "tcp", port: "443", comment: "https" } },
  { label: "PostgreSQL (private)", p: { action: "allow", protocol: "tcp", port: "5432", from: "10.0.0.0/8", comment: "postgres private" } },
  { label: "WireGuard", p: { action: "allow", protocol: "udp", port: "51820", comment: "wireguard" } },
];

function AddRuleModal({ open, onClose, onSubmit, busy }: { open: boolean; onClose: () => void; onSubmit: (p: FirewallRuleParams) => void; busy: boolean }) {
  const blank: FirewallRuleParams = { op: "add", action: "allow", direction: "in", protocol: "tcp", port: "", from: "any", to: "any", comment: "" };
  const [f, setF] = useState<FirewallRuleParams>(blank);
  const set = (k: keyof FirewallRuleParams) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value });
  const portOk = !f.port || /^\d{1,5}(:\d{1,5})?(,\d{1,5}(:\d{1,5})?)*$/.test(f.port);
  const cmd = `ufw ${f.action} ${f.direction}${f.protocol !== "any" ? ` proto ${f.protocol}` : ""} from ${f.from || "any"} to ${f.to || "any"}${f.port ? ` port ${f.port}` : ""}${f.comment ? ` comment '${f.comment}'` : ""}`;
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Add firewall rule"
      icon={Shield}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => onSubmit({ ...f, op: "add" })} disabled={busy || !portOk || (!f.port && f.protocol !== "any" && f.from === "any")}>
            {busy ? "Applying…" : "Add rule"}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap gap-1.5">
          {PRESETS.map((x) => (
            <button key={x.label} onClick={() => setF({ ...blank, ...x.p })} className="rounded-md border border-border bg-panel-2 px-2 py-1 text-xs hover:border-primary/60">
              {x.label}
            </button>
          ))}
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label="Action">
            <Select value={f.action} onChange={set("action")} className="w-full">
              <option value="allow">allow</option>
              <option value="limit">limit (rate-limit)</option>
              <option value="deny">deny (drop)</option>
              <option value="reject">reject</option>
            </Select>
          </Field>
          <Field label="Direction">
            <Select value={f.direction} onChange={set("direction")} className="w-full">
              <option value="in">incoming</option>
              <option value="out">outgoing</option>
            </Select>
          </Field>
          <Field label="Protocol">
            <Select value={f.protocol} onChange={set("protocol")} className="w-full">
              <option value="tcp">tcp</option>
              <option value="udp">udp</option>
              <option value="any">any</option>
            </Select>
          </Field>
          <Field label="Port(s)" hint="22 · 8000:8100 · 80,443">
            <Input value={f.port} onChange={set("port")} placeholder="443" className={cn("font-mono", !portOk && "border-danger/60")} />
          </Field>
          <Field label="From" hint="any · IP · CIDR">
            <Input value={f.from} onChange={set("from")} className="font-mono" />
          </Field>
          <Field label="To" hint="any · IP · CIDR">
            <Input value={f.to} onChange={set("to")} className="font-mono" />
          </Field>
        </div>
        <Field label="Comment">
          <Input value={f.comment} onChange={set("comment")} maxLength={64} placeholder="why this rule exists" />
        </Field>
        <div className="rounded-md bg-[#0b0d12] px-3 py-2 font-mono text-[12px] text-[#c9d1d9]">{cmd}</div>
      </div>
    </Modal>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 flex items-baseline justify-between text-xs font-medium">
        {label}
        {hint && <span className="text-[10px] font-normal text-muted-foreground">{hint}</span>}
      </span>
      {children}
    </label>
  );
}
