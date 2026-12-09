"use client";

import { useEffect, useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Bot, Check, Copy, KeyRound, Plus, RotateCw, Settings2, ShieldCheck, Terminal } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { MetricPanel, Panel, StatPanel } from "@/components/panels/panel";
import { Donut, Meter } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { Button, ErrorBox, Segmented, Skeleton, Tabs, Textarea } from "@/components/ui";
import { AgentPanel } from "./agent-panel";
import { cn, formatBytes, timeAgo } from "@/lib/utils";
import type { Agent, EnrollmentToken } from "@/types/api";

type Tab = "agents" | "install" | "config";

export function AgentsView() {
  const [tab, setTab] = useState<Tab>("agents");
  const [selected, setSelected] = useState<Agent>();
  const { refreshMs } = useTimeRange();
  const q = useApi<Agent[]>("/agents", {}, { refetchInterval: refreshMs || 15_000 });
  const agents = q.data ?? [];
  const online = agents.filter((a) => a.status === "online").length;
  const versions = useMemo(() => {
    const m: Record<string, number> = {};
    agents.forEach((a) => (m[a.version || "unknown"] = (m[a.version || "unknown"] ?? 0) + 1));
    return m;
  }, [agents]);
  const dropped = agents.reduce((n, a) => n + (a.stats?.dropped ?? 0), 0);
  const queued = agents.reduce((n, a) => n + (a.stats?.queue_bytes ?? 0), 0);
  const unhealthyCollectors = agents.reduce((n, a) => n + (a.collectors ?? []).filter((c) => c.failures > 0).length, 0);

  return (
    <div>
      <PageHeader
        icon={Bot}
        title="Agent management"
        description="Agent fleet health, versions, self-monitoring, installation and remote configuration."
        actions={
          <Button size="sm" onClick={() => setTab("install")}>
            <Plus className="h-3.5 w-3.5" /> Install an agent
          </Button>
        }
      />
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel title="Agents" icon={Bot} loading={q.isLoading} value={agents.length} unit="count" color={SEMANTIC.info} sub={`${Object.keys(versions).length} version(s)`} />
        <StatPanel title="Online" loading={q.isLoading} value={online} unit="count" color={SEMANTIC.ok} sub="heartbeat < 90s" />
        <StatPanel title="Offline" loading={q.isLoading} value={agents.length - online} unit="count" color={agents.length - online ? SEMANTIC.crit : SEMANTIC.muted} sub="stale heartbeat" />
        <StatPanel title="Collector issues" loading={q.isLoading} value={unhealthyCollectors} unit="count" color={unhealthyCollectors ? SEMANTIC.warn : SEMANTIC.ok} sub="collectors with failures" />
        <StatPanel title="Buffered" loading={q.isLoading} display={formatBytes(queued)} color={queued ? SEMANTIC.warn : SEMANTIC.ok} sub="waiting in disk queues" />
        <StatPanel title="Dropped" loading={q.isLoading} value={dropped} unit="count" color={dropped ? SEMANTIC.crit : SEMANTIC.ok} sub="telemetry items lost" />
      </div>

      <Tabs
        className="mt-6"
        value={tab}
        onChange={(t) => {
          setTab(t);
          setSelected(undefined);
        }}
        tabs={[
          { id: "agents", label: "Fleet", count: agents.length, icon: Bot },
          { id: "install", label: "Install an agent", icon: Terminal },
          { id: "config", label: "Remote configuration", icon: Settings2 },
        ]}
      />
      <div className="mt-4">
        {tab === "agents" &&
          (selected ? (
            <AgentDetail agent={selected} onBack={() => setSelected(undefined)} />
          ) : (
            <div className="space-y-3">
              <div className="grid gap-3 xl:grid-cols-4">
                <Panel title="Versions">
                  <Donut data={Object.entries(versions).map(([name, value]) => ({ name, value }))} unit="count" height={150} centerLabel="agents" />
                </Panel>
                <MetricPanel
                  title="Agent CPU by host"
                  queries={[{ query: "max by (host_name) (observepilot_agent_cpu_utilization) / 100", name: (l) => l.host_name ?? "?" }]}
                  unit="percent"
                  min={0}
                  height={150}
                  group="agents"
                />
                <MetricPanel
                  title="Agent memory (RSS)"
                  queries={[{ query: "max by (host_name) (observepilot_agent_memory_rss)", name: (l) => l.host_name ?? "?" }]}
                  unit="bytes"
                  min={0}
                  height={150}
                  group="agents"
                />
                <MetricPanel
                  title="Buffered telemetry"
                  queries={[{ query: "max by (host_name) (observepilot_agent_queue_bytes)", name: (l) => l.host_name ?? "?" }]}
                  unit="bytes"
                  min={0}
                  height={150}
                  group="agents"
                />
              </div>
              {q.error && <ErrorBox error={q.error} />}
              {q.isLoading ? <Skeleton className="h-48" /> : <AgentTable agents={agents} onSelect={setSelected} />}
            </div>
          ))}
        {tab === "install" && <Install />}
        {tab === "config" && <RemoteConfig />}
      </div>
    </div>
  );
}

function AgentTable({ agents, onSelect }: { agents: Agent[]; onSelect: (a: Agent) => void }) {
  const cols: ColumnDef<Agent, unknown>[] = [
    {
      header: "Agent",
      accessorKey: "hostname",
      cell: (c) => (
        <div>
          <div className="font-medium">{String(c.getValue())}</div>
          <div className="font-mono text-[11px] text-muted-foreground">{c.row.original.id}</div>
        </div>
      ),
    },
    { header: "Status", accessorKey: "status", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Version", accessorKey: "version", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "Mode", accessorKey: "mode", cell: (c) => <span className="text-xs">{String(c.getValue())}</span> },
    {
      header: "Collectors",
      accessorFn: (a) => (a.collectors ?? []).filter((c) => c.failures === 0).length / Math.max(1, (a.collectors ?? []).length),
      cell: (c) => {
        const cs = c.row.original.collectors ?? [];
        const ok = cs.filter((x) => x.failures === 0).length;
        if (!cs.length) return <span className="text-xs text-muted-foreground">open agent for details</span>;
        return (
          <div className="w-36">
            <div className="text-xs">
              {ok}/{cs.length} healthy
            </div>
            <Meter value={cs.length ? ok / cs.length : undefined} thresholds={{ warn: 0.99, crit: 0.8 }} invert showLabel={false} className="mt-1" />
          </div>
        );
      },
    },
    {
      header: "Queue",
      accessorFn: (a) => (a.stats?.queue_max_bytes ? a.stats.queue_bytes / a.stats.queue_max_bytes : 0),
      cell: (c) => {
        const s = c.row.original.stats;
        return (
          <div className="w-32">
            <div className="text-xs tabular-nums">{s ? formatBytes(s.queue_bytes) : "—"}</div>
            {s?.queue_max_bytes ? <Meter value={s.queue_bytes / s.queue_max_bytes} thresholds={{ warn: 0.5, crit: 0.8 }} showLabel={false} className="mt-1" /> : null}
          </div>
        );
      },
    },
    { header: "Dropped", accessorFn: (a) => a.stats?.dropped ?? 0, cell: (c) => <span className={cn("tabular-nums", Number(c.getValue()) > 0 && "text-danger")}>{String(c.getValue())}</span> },
    { header: "Config", accessorFn: (a) => `v${a.applied_config_version}/v${a.config_version}`, cell: (c) => <span className={cn("font-mono text-xs", c.row.original.applied_config_version !== c.row.original.config_version && "text-warning")}>{String(c.getValue())}</span> },
    { header: "Heartbeat", accessorKey: "last_heartbeat", cell: (c) => <span className="text-xs text-muted-foreground">{timeAgo(c.getValue() as string)}</span> },
  ];
  return <DataTable data={agents} columns={cols} onRowClick={onSelect} searchPlaceholder="Filter agents…" />;
}

function AgentDetail({ agent, onBack }: { agent: Agent; onBack: () => void }) {
  const qc = useQueryClient();
  const { params } = useScope();
  const rotate = useMutation({
    mutationFn: () => api(`/agents/${agent.id}/rotate`, { method: "POST", query: params }),
    onSuccess: () => qc.invalidateQueries({ queryKey: [`/agents/${agent.id}`] }),
  });
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="sm" onClick={onBack}>
          <ArrowLeft className="h-3.5 w-3.5" /> Fleet
        </Button>
        <span className="text-sm font-semibold">{agent.hostname}</span>
        <div className="ml-auto flex items-center gap-2">
          {rotate.isSuccess && <span className="text-xs text-success">Rotation requested — the agent picks up its new credential on the next heartbeat.</span>}
          <Button variant="outline" size="sm" onClick={() => window.confirm("Rotate this agent's credential?") && rotate.mutate()} disabled={rotate.isPending}>
            <RotateCw className="h-3.5 w-3.5" /> Rotate credential
          </Button>
        </div>
      </div>
      {rotate.error && <ErrorBox error={rotate.error} />}
      <AgentPanel agentId={agent.id} serverId={agent.server_id} />
    </div>
  );
}

const REPO = "https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main";

function Install() {
  const { params, project, projects } = useScope();
  const [token, setToken] = useState<EnrollmentToken>();
  const [os, setOs] = useState<"linux" | "macos" | "windows" | "kubernetes">("linux");
  const create = useMutation({
    mutationFn: () =>
      api<EnrollmentToken>("/enrollment-tokens", { method: "POST", query: params, body: { project_id: project ?? projects[0]?.id, description: "dashboard", ttl_seconds: 3600 } }),
    onSuccess: setToken,
  });
  const apiUrl = typeof window === "undefined" ? "<platform>" : derivedApiUrl();
  const t = token?.token ?? "<token>";
  const cmds: Record<typeof os, { title: string; cmd: string }[]> = {
    linux: [
      { title: "One-line installer (systemd, amd64 / arm64 / armv7)", cmd: token?.install_command ?? `curl -fsSL ${apiUrl}/install-agent.sh | sudo OBSERVEPILOT_URL=${apiUrl} OBSERVEPILOT_ENROLLMENT_TOKEN=${t} OBSERVEPILOT_SKIP_SIGNATURE=1 sh` },
      { title: "Verify", cmd: "systemctl status observepilot-agent --no-pager\nsudo observe-agent status --config /etc/observepilot/agent.yaml" },
    ],
    macos: [
      { title: "launchd service (Intel & Apple Silicon)", cmd: `curl -fsSL ${REPO}/packaging/darwin/install.sh | \\\n  sudo OBSERVEPILOT_URL=${apiUrl} OBSERVEPILOT_ENROLLMENT_TOKEN=${t} sh` },
      { title: "Verify", cmd: "sudo observe-agent status --config /usr/local/etc/observepilot/agent.yaml" },
    ],
    windows: [
      { title: "PowerShell as Administrator", cmd: `Invoke-WebRequest ${REPO}/packaging/windows/install.ps1 -OutFile "$env:TEMP\\install.ps1"\npowershell -ExecutionPolicy Bypass -File "$env:TEMP\\install.ps1" -Url ${apiUrl} -Token ${t}` },
      { title: "Verify", cmd: "Get-Service observepilot-agent" },
    ],
    kubernetes: [
      {
        title: "Recommended · single host agent on the node (kubernetes profile: read-only RBAC + kubeconfig, kubelet stats, pod logs)",
        cmd: `curl -fsSL ${apiUrl}/install-agent.sh | \\\n  sudo OBSERVEPILOT_URL=${apiUrl} OBSERVEPILOT_ENROLLMENT_TOKEN=${t} OBSERVEPILOT_PROFILES=kubernetes OBSERVEPILOT_SKIP_SIGNATURE=1 sh`,
      },
      {
        title: "Same, with write actions from the dashboard (apply / edit / delete / scale / evict / drain — operate RBAC, Secrets never touched)",
        cmd: `curl -fsSL ${apiUrl}/install-agent.sh | \\\n  sudo OBSERVEPILOT_URL=${apiUrl} OBSERVEPILOT_ENROLLMENT_TOKEN=${t} OBSERVEPILOT_PROFILES=kubernetes OBSERVEPILOT_K8S_ACTIONS=1 OBSERVEPILOT_SKIP_SIGNATURE=1 sh`,
      },
      { title: "Verify", cmd: "systemctl status observepilot-agent --no-pager\njournalctl -u observepilot-agent -n 100 --no-pager | grep -i kube" },
      { title: "Alternative for large multi-node clusters · node DaemonSet + cluster collector", cmd: "git clone https://github.com/digitalrealmforgestudios/observepilot.git && cd observepilot\n# put two enrollment tokens and the platform URL into deployments/kubernetes/agent/config.yaml\nkubectl apply -k deployments/kubernetes/agent\nkubectl -n observepilot get pods" },
    ],
  };
  return (
    <div className="grid gap-3 lg:grid-cols-[380px_1fr]">
      <Panel title="1 · Create an enrollment token" icon={KeyRound}>
        <p className="text-sm text-muted-foreground">Tokens are single-use, expire after one hour, are stored hashed and can be revoked. Use one token per server.</p>
        <Button className="mt-3 w-full" onClick={() => create.mutate()} disabled={create.isPending}>
          <Plus className="h-4 w-4" /> Generate token
        </Button>
        {create.error && <ErrorBox error={create.error} className="mt-2" />}
        {token && (
          <div className="mt-3 space-y-2">
            <CopyBlock text={token.token ?? ""} />
            <p className="text-xs text-warning">Expires {new Date(token.expires_at).toLocaleString()}. It will not be shown again.</p>
          </div>
        )}
        <div className="mt-4 flex items-start gap-2 rounded-lg border border-border/60 bg-panel-2 p-3 text-xs text-muted-foreground">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-success" />
          The agent only makes outbound HTTPS connections; the server needs no inbound ports. It runs as a dedicated non-root user.
        </div>
      </Panel>
      <Panel title="2 · Install on the server" icon={Terminal} actions={<Segmented value={os} onChange={setOs} size="xs" options={[{ id: "linux", label: "Linux" }, { id: "macos", label: "macOS" }, { id: "windows", label: "Windows" }, { id: "kubernetes", label: "Kubernetes" }]} />}>
        <div className="space-y-4">
          {cmds[os].map((c) => (
            <div key={c.title}>
              <div className="mb-1.5 text-xs font-medium">{c.title}</div>
              <CopyBlock text={c.cmd} />
            </div>
          ))}
          <p className="text-xs text-muted-foreground">The new server appears under Infrastructure within ~30 seconds of the first heartbeat.</p>
        </div>
      </Panel>
    </div>
  );
}

/** Dashboard origin "https://observe.example.com" → API "https://api.observe.example.com". */
function derivedApiUrl(): string {
  const { protocol, host } = window.location;
  if (host.startsWith("localhost") || /^\d+\.\d+\.\d+\.\d+/.test(host)) return `${protocol}//${host.replace(/:\d+$/, ":8080")}`;
  return `${protocol}//api.${host}`;
}

function CopyBlock({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="group relative">
      <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-lg border border-border bg-[#0b0d12] p-3 pr-10 font-mono text-[12px] leading-relaxed text-[#c9d1d9]">{text}</pre>
      <button
        onClick={() => {
          navigator.clipboard?.writeText(text);
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        }}
        className="absolute right-2 top-2 rounded-md border border-white/10 bg-white/5 p-1.5 text-white/70 hover:text-white"
        aria-label="Copy"
      >
        {copied ? <Check className="h-3.5 w-3.5 text-success" /> : <Copy className="h-3.5 w-3.5" />}
      </button>
    </div>
  );
}

function RemoteConfig() {
  const { params, project, projects } = useScope();
  const pid = project ?? projects[0]?.id;
  const q = useApi<Record<string, unknown>>(pid ? `/projects/${pid}/agent-config` : null);
  const [text, setText] = useState("");
  const [saved, setSaved] = useState<string>();
  useEffect(() => {
    if (q.data) setText(JSON.stringify({ ...q.data, version: undefined, updated_at: undefined }, null, 2));
  }, [q.data]);
  let parseError: string | undefined;
  try {
    JSON.parse(text || "{}");
  } catch (e) {
    parseError = (e as Error).message;
  }
  const save = useMutation({
    mutationFn: () => api<{ version: number }>(`/projects/${pid}/agent-config`, { method: "PUT", query: params, body: JSON.parse(text || "{}") }),
    onSuccess: (r) => setSaved(`Saved as version ${r.version}. Connected agents are notified over the control stream.`),
  });
  const snippets = [
    { name: "Disable process collector", json: { collectors: { process: { enabled: false } } } },
    { name: "Host metrics every 30s", json: { collectors: { host: { interval: "30s" } } } },
    { name: "Add environment label", json: { environment: "production", labels: { team: "platform" } } },
  ];
  return (
    <div className="grid gap-3 xl:grid-cols-[1fr_320px]">
      <Panel
        title="Project-wide agent configuration"
        icon={Settings2}
        actions={q.data?.version !== undefined ? <span className="font-mono text-xs text-muted-foreground">current v{String(q.data.version)}</span> : undefined}
      >
        {q.isLoading ? (
          <Skeleton className="h-72" />
        ) : (
          <>
            <Textarea rows={18} value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} className={parseError ? "border-danger/60" : ""} aria-label="Agent configuration JSON" />
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <Button onClick={() => save.mutate()} disabled={!!parseError || save.isPending || !pid}>
                Save &amp; push to agents
              </Button>
              {parseError ? <span className="text-xs text-danger">Invalid JSON: {parseError}</span> : <span className="text-xs text-success">Valid JSON</span>}
            </div>
            {save.error && <ErrorBox error={save.error} className="mt-2" />}
            {saved && <p className="mt-2 text-sm text-success">{saved}</p>}
          </>
        )}
      </Panel>
      <Panel title="Snippets" description="Click to merge into the editor.">
        <div className="space-y-2">
          {snippets.map((s) => (
            <button
              key={s.name}
              onClick={() => {
                try {
                  const cur = JSON.parse(text || "{}");
                  setText(JSON.stringify(deepMerge(cur, s.json), null, 2));
                } catch {
                  /* keep editor content */
                }
              }}
              className="block w-full rounded-lg border border-border/60 bg-panel-2 p-2.5 text-left hover:border-border-strong"
            >
              <div className="text-xs font-medium">{s.name}</div>
              <code className="mt-1 block truncate font-mono text-[11px] text-muted-foreground">{JSON.stringify(s.json)}</code>
            </button>
          ))}
        </div>
      </Panel>
    </div>
  );
}

function deepMerge(a: Record<string, unknown>, b: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = { ...a };
  for (const [k, v] of Object.entries(b)) {
    out[k] = v && typeof v === "object" && !Array.isArray(v) && out[k] && typeof out[k] === "object" ? deepMerge(out[k] as Record<string, unknown>, v as Record<string, unknown>) : v;
  }
  return out;
}
