"use client";

import { useEffect, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy, KeyRound, Plus, RotateCw } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { AgentPanel } from "@/features/infrastructure/server-detail";
import { Button, Card, CardContent, CardHeader, CardTitle, ErrorBox, Tabs, Textarea } from "@/components/ui";
import { formatBytes, timeAgo } from "@/lib/utils";
import type { Agent, EnrollmentToken } from "@/types/api";

type Tab = "agents" | "install" | "config";

export function AgentsView() {
  const [tab, setTab] = useState<Tab>("agents");
  const [selected, setSelected] = useState<Agent>();
  return (
    <div>
      <PageHeader title="Agent management" description="Agent inventory, health, versions, remote configuration and installation." />
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "agents", label: "Agents" },
          { id: "install", label: "Install an agent" },
          { id: "config", label: "Remote configuration" },
        ]}
      />
      <div className="mt-4">
        {tab === "agents" && (selected ? <AgentDetail agent={selected} onBack={() => setSelected(undefined)} /> : <AgentList onSelect={setSelected} />)}
        {tab === "install" && <Install />}
        {tab === "config" && <RemoteConfig />}
      </div>
    </div>
  );
}

function AgentList({ onSelect }: { onSelect: (a: Agent) => void }) {
  const q = useApi<Agent[]>("/agents", {}, { refetchInterval: 15_000 });
  const cols: ColumnDef<Agent, unknown>[] = [
    { header: "Host", accessorKey: "hostname", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Status", accessorKey: "status", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Mode", accessorKey: "mode" },
    { header: "Version", accessorKey: "version" },
    { header: "Heartbeat", accessorKey: "last_heartbeat", cell: (c) => timeAgo(c.getValue() as string) },
    { header: "Config", accessorFn: (a) => `v${a.applied_config_version}/v${a.config_version}` },
    { header: "Queue", accessorFn: (a) => (a.stats ? formatBytes(a.stats.queue_bytes) : "—") },
    { header: "Dropped", accessorFn: (a) => a.stats?.dropped ?? 0 },
    { header: "ID", accessorKey: "id", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
  ];
  return (
    <>
      {q.error && <ErrorBox error={q.error} />}
      <DataTable data={q.data ?? []} columns={cols} onRowClick={onSelect} />
    </>
  );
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
      <div className="flex items-center gap-2">
        <Button variant="outline" size="sm" onClick={onBack}>
          ← All agents
        </Button>
        <Button variant="outline" size="sm" onClick={() => rotate.mutate()}>
          <RotateCw className="h-3.5 w-3.5" /> Rotate credential
        </Button>
        {rotate.isSuccess && <span className="text-xs text-success">Rotation requested</span>}
      </div>
      <AgentPanel agentId={agent.id} serverId={agent.server_id} />
    </div>
  );
}

function Install() {
  const { params, project, projects } = useScope();
  const [token, setToken] = useState<EnrollmentToken>();
  const create = useMutation({
    mutationFn: () =>
      api<EnrollmentToken>("/enrollment-tokens", { method: "POST", query: params, body: { project_id: project ?? projects[0]?.id, description: "dashboard", ttl_seconds: 3600 } }),
    onSuccess: setToken,
  });
  const copy = (s: string) => navigator.clipboard?.writeText(s);
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <KeyRound className="h-4 w-4" /> 1. Create an enrollment token
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          <p className="text-muted-foreground">Tokens are single-use, expire after one hour, are stored hashed and can be revoked.</p>
          <Button onClick={() => create.mutate()}>
            <Plus className="h-4 w-4" /> Generate token
          </Button>
          {create.error && <ErrorBox error={create.error} />}
          {token && (
            <div className="space-y-2">
              <div className="rounded-md bg-muted p-3 font-mono text-xs break-all">{token.token}</div>
              <p className="text-xs text-muted-foreground">Expires {new Date(token.expires_at).toLocaleString()}. It will not be shown again.</p>
            </div>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>2. Install</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4 text-sm">
          {[
            ["Linux (systemd)", token?.install_command ?? "curl -fsSL <platform>/install-agent.sh | sudo OBSERVEPILOT_URL=<platform> OBSERVEPILOT_ENROLLMENT_TOKEN=<token> sh"],
            ["With the CLI on the server", `observe agent install --token ${token?.token ?? "<token>"}`],
            ["Kubernetes", "kubectl apply -k deployments/kubernetes/agent   # node DaemonSet + cluster collector"],
            ["macOS (launchd)", "sudo observe-agent service install --config /usr/local/etc/observepilot/agent.yaml"],
            ["Windows", "powershell -ExecutionPolicy Bypass -File install.ps1 -Url <platform> -Token <token>"],
          ].map(([title, cmd]) => (
            <div key={title}>
              <div className="mb-1 font-medium">{title}</div>
              <div className="flex items-start gap-2">
                <pre className="flex-1 overflow-x-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap break-all">{cmd}</pre>
                <Button size="icon" variant="ghost" onClick={() => copy(cmd)} aria-label="Copy">
                  <Copy className="h-4 w-4" />
                </Button>
              </div>
            </div>
          ))}
          <p className="text-xs text-muted-foreground">The agent only makes outbound connections; the server needs no inbound ports.</p>
        </CardContent>
      </Card>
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
  const save = useMutation({
    mutationFn: () => api<{ version: number }>(`/projects/${pid}/agent-config`, { method: "PUT", query: params, body: JSON.parse(text || "{}") }),
    onSuccess: (r) => setSaved(`Saved as version ${r.version}. Connected agents are notified over the control stream.`),
  });
  return (
    <Card>
      <CardHeader>
        <CardTitle>Project-wide agent configuration</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          Override collector enablement / intervals, labels, environment and metric filters, e.g.{" "}
          <code className="font-mono text-xs">{`{"collectors":{"process":{"enabled":false},"host":{"interval":"30s"}}}`}</code>
        </p>
        <Textarea rows={14} value={text} onChange={(e) => setText(e.target.value)} />
        <Button onClick={() => save.mutate()}>Save configuration</Button>
        {save.error && <ErrorBox error={save.error} />}
        {saved && <p className="text-sm text-success">{saved}</p>}
      </CardContent>
    </Card>
  );
}
