"use client";

import { useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { BellOff, Trash2 } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { Button, Card, CardContent, CardHeader, CardTitle, ErrorBox, Input, Select, Tabs } from "@/components/ui";
import { labelsToString, timeAgo } from "@/lib/utils";
import type { Alert, AlertEvent, AlertRule, Silence } from "@/types/api";

type Tab = "alerts" | "rules" | "silences" | "incidents" | "channels";

interface Channel {
  id: string;
  name: string;
  type: string;
  url: string;
  min_severity: string;
  enabled: boolean;
}

export function AlertsView() {
  const [tab, setTab] = useState<Tab>("alerts");
  return (
    <div>
      <PageHeader title="Alerts" description="Threshold rules evaluated against metrics, with silences, routing and incident history." />
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "alerts", label: "Active alerts" },
          { id: "rules", label: "Rules" },
          { id: "silences", label: "Silences" },
          { id: "incidents", label: "Incident history" },
          { id: "channels", label: "Notification channels" },
        ]}
      />
      <div className="mt-4">
        {tab === "alerts" && <ActiveAlerts />}
        {tab === "rules" && <Rules />}
        {tab === "silences" && <Silences />}
        {tab === "incidents" && <Incidents />}
        {tab === "channels" && <Channels />}
      </div>
    </div>
  );
}

function ActiveAlerts() {
  const qc = useQueryClient();
  const { params } = useScope();
  const q = useApi<Alert[]>("/alerts", {}, { refetchInterval: 30_000 });
  const silence = useMutation({
    mutationFn: (id: string) => api(`/alerts/${id}/silence`, { method: "POST", query: params, body: { duration: "2h", comment: "silenced from dashboard" } }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["/alerts"] }),
  });
  const cols: ColumnDef<Alert, unknown>[] = [
    { header: "Rule", accessorKey: "rule_name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "State", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Value", accessorKey: "value", cell: (c) => Number(c.getValue()).toPrecision(4) },
    { header: "Labels", accessorFn: (a) => labelsToString(a.labels), cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue())}</span> },
    { header: "Since", accessorKey: "starts_at", cell: (c) => timeAgo(String(c.getValue())) },
    {
      header: "",
      id: "actions",
      cell: (c) =>
        c.row.original.silenced ? (
          <span className="text-xs text-muted-foreground">silenced</span>
        ) : (
          <Button size="sm" variant="outline" onClick={() => silence.mutate(c.row.original.id)}>
            <BellOff className="h-3.5 w-3.5" /> Silence 2h
          </Button>
        ),
    },
  ];
  return (
    <>
      {q.error && <ErrorBox error={q.error} />}
      {silence.error && <ErrorBox error={silence.error} />}
      <DataTable data={q.data ?? []} columns={cols} />
    </>
  );
}

function Rules() {
  const qc = useQueryClient();
  const { params, project, projects } = useScope();
  const q = useApi<AlertRule[]>("/alert-rules");
  const [form, setForm] = useState({ name: "", expr: "", operator: ">", threshold: "0.9", for: "5m", severity: "warning" });
  const create = useMutation({
    mutationFn: () =>
      api("/alert-rules", {
        method: "POST",
        query: params,
        body: { ...form, threshold: Number(form.threshold), enabled: true, project_id: project ?? projects[0]?.id },
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["/alert-rules"] });
      setForm((f) => ({ ...f, name: "", expr: "" }));
    },
  });
  const del = useMutation({
    mutationFn: (id: string) => api(`/alert-rules/${id}`, { method: "DELETE", query: params }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["/alert-rules"] }),
  });
  const cols: ColumnDef<AlertRule, unknown>[] = [
    { header: "Rule", accessorKey: "name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Condition", accessorFn: (r) => `${r.expr} ${r.operator} ${r.threshold}`, cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "For", accessorKey: "for" },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Enabled", accessorKey: "enabled", cell: (c) => (c.getValue() ? "yes" : "no") },
    {
      header: "",
      id: "del",
      cell: (c) => (
        <Button size="icon" variant="ghost" onClick={() => del.mutate(c.row.original.id)} aria-label="Delete rule">
          <Trash2 className="h-4 w-4" />
        </Button>
      ),
    },
  ];
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle>New rule</CardTitle>
        </CardHeader>
        <CardContent className="grid gap-2 md:grid-cols-6">
          <Input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <Input className="md:col-span-2 font-mono" placeholder="MetricsQL expression" value={form.expr} onChange={(e) => setForm({ ...form, expr: e.target.value })} />
          <div className="flex gap-2">
            <Select value={form.operator} onChange={(e) => setForm({ ...form, operator: e.target.value })}>
              {[">", ">=", "<", "<=", "==", "!="].map((o) => (
                <option key={o}>{o}</option>
              ))}
            </Select>
            <Input value={form.threshold} onChange={(e) => setForm({ ...form, threshold: e.target.value })} />
          </div>
          <div className="flex gap-2">
            <Input value={form.for} onChange={(e) => setForm({ ...form, for: e.target.value })} aria-label="For" />
            <Select value={form.severity} onChange={(e) => setForm({ ...form, severity: e.target.value })}>
              {["info", "warning", "critical"].map((s) => (
                <option key={s}>{s}</option>
              ))}
            </Select>
          </div>
          <Button onClick={() => create.mutate()} disabled={!form.name || !form.expr}>
            Create rule
          </Button>
        </CardContent>
      </Card>
      {create.error && <ErrorBox error={create.error} />}
      {q.error && <ErrorBox error={q.error} />}
      <DataTable data={q.data ?? []} columns={cols} />
    </div>
  );
}

function Silences() {
  const q = useApi<Silence[]>("/silences");
  const cols: ColumnDef<Silence, unknown>[] = [
    { header: "Matchers", accessorFn: (s) => labelsToString(s.matchers), cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "Comment", accessorKey: "comment" },
    { header: "Created by", accessorKey: "created_by" },
    { header: "Ends", accessorKey: "ends_at", cell: (c) => new Date(String(c.getValue())).toLocaleString() },
  ];
  return <DataTable data={q.data ?? []} columns={cols} />;
}

function Incidents() {
  const q = useApi<AlertEvent[]>("/incidents", { limit: 500 }, { refetchInterval: 30_000 });
  const cols: ColumnDef<AlertEvent, unknown>[] = [
    { header: "Time", accessorKey: "created_at", cell: (c) => new Date(String(c.getValue())).toLocaleString() },
    { header: "Rule", accessorKey: "rule_name" },
    { header: "Transition", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Labels", accessorFn: (e) => labelsToString(e.labels), cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue())}</span> },
  ];
  return <DataTable data={q.data ?? []} columns={cols} />;
}

function Channels() {
  const qc = useQueryClient();
  const { params, project, projects } = useScope();
  const q = useApi<Channel[]>("/channels");
  const [form, setForm] = useState({ name: "", type: "webhook", url: "", min_severity: "warning" });
  const create = useMutation({
    mutationFn: () => api("/channels", { method: "POST", query: params, body: { ...form, project_id: project ?? projects[0]?.id } }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["/channels"] }),
  });
  const cols: ColumnDef<Channel, unknown>[] = [
    { header: "Name", accessorKey: "name" },
    { header: "Type", accessorKey: "type" },
    { header: "Min severity", accessorKey: "min_severity" },
    { header: "URL", accessorKey: "url", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
  ];
  return (
    <div className="space-y-4">
      <Card>
        <CardContent className="grid gap-2 md:grid-cols-5">
          <Input placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <Select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })}>
            <option value="webhook">Webhook</option>
            <option value="slack">Slack</option>
          </Select>
          <Input className="md:col-span-2" placeholder="https://hooks.example.com/…" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} />
          <Button onClick={() => create.mutate()} disabled={!form.url}>
            Add channel
          </Button>
        </CardContent>
      </Card>
      {create.error && <ErrorBox error={create.error} />}
      <DataTable data={q.data ?? []} columns={cols} />
    </div>
  );
}
