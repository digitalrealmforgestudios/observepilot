"use client";

import { useSearchParams } from "next/navigation";
import { AnalyzeButton } from "@/features/assistant/assistant-panel";
import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Bell, BellOff, BellRing, History, ListChecks, Megaphone, Plus, ShieldCheck, Trash2, VolumeX } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { StatusBadge } from "@/components/infrastructure/status";
import { Panel, StatPanel } from "@/components/panels/panel";
import { BarGauge, Donut } from "@/components/charts/viz";
import { SEMANTIC, baseTooltip, useEChart } from "@/components/charts/echarts";
import { Button, EmptyState, ErrorBox, Input, Select, Skeleton, StatusDot, Tabs } from "@/components/ui";
import { cn, labelsToString, timeAgo } from "@/lib/utils";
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

const SEV_COLOR: Record<string, string> = { critical: SEMANTIC.crit, warning: SEMANTIC.warn, info: SEMANTIC.info };

export function AlertsView() {
  const initialTab = useSearchParams().get("tab") as Tab | null;
  const [tab, setTab] = useState<Tab>(initialTab ?? "alerts");
  const { refreshMs } = useTimeRange();
  const refetch = refreshMs || 30_000;
  const alerts = useApi<Alert[]>("/alerts", {}, { refetchInterval: refetch });
  const rules = useApi<AlertRule[]>("/alert-rules");
  const silences = useApi<Silence[]>("/silences");
  const incidents = useApi<AlertEvent[]>("/incidents", { limit: 1000 }, { refetchInterval: refetch });

  const all = alerts.data ?? [];
  const firing = all.filter((a) => a.state === "firing" && !a.silenced);
  const bySev = (s: string) => firing.filter((a) => a.severity === s).length;
  const activeSilences = (silences.data ?? []).filter((s) => new Date(s.ends_at).getTime() > Date.now()).length;
  const enabledRules = (rules.data ?? []).filter((r) => r.enabled).length;
  const dayAgo = Date.now() - 86400_000;
  const inc24 = (incidents.data ?? []).filter((e) => new Date(e.created_at).getTime() > dayAgo && e.state === "firing").length;

  return (
    <div>
      <PageHeader icon={Bell} title="Alerts" description="Threshold rules evaluated against metrics or logs, with silences, notification routing and full incident history." />
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        <StatPanel title="Firing" icon={BellRing} loading={alerts.isLoading} value={firing.length} unit="count" color={firing.length ? SEMANTIC.crit : SEMANTIC.ok} sub={firing.length ? "needs attention" : "all clear"} />
        <StatPanel title="Critical" loading={alerts.isLoading} value={bySev("critical")} unit="count" color={bySev("critical") ? SEMANTIC.crit : SEMANTIC.muted} sub="severity critical" />
        <StatPanel title="Warning" loading={alerts.isLoading} value={bySev("warning")} unit="count" color={bySev("warning") ? SEMANTIC.warn : SEMANTIC.muted} sub="severity warning" />
        <StatPanel title="Silenced" icon={VolumeX} loading={alerts.isLoading} value={all.filter((a) => a.silenced).length} unit="count" color={SEMANTIC.info} sub={`${activeSilences} active silences`} />
        <StatPanel title="Rules" icon={ListChecks} loading={rules.isLoading} display={rules.data ? `${enabledRules}/${rules.data.length}` : undefined} color={SEMANTIC.info} sub="enabled / total" />
        <StatPanel title="Incidents (24h)" icon={History} loading={incidents.isLoading} value={inc24} unit="count" color={inc24 ? SEMANTIC.warn : SEMANTIC.ok} sub="new firing events" />
      </div>

      <div className="mt-3 grid gap-3 xl:grid-cols-3">
        <Panel title="Firing by severity">
          <Donut
            data={["critical", "warning", "info"].map((s) => ({ name: s, value: bySev(s), color: SEV_COLOR[s] }))}
            unit="count"
            height={160}
            center={String(firing.length)}
            centerLabel="firing"
          />
        </Panel>
        <Panel title="Incident timeline" description="Firing and resolved transitions per hour (last 24 h)." className="xl:col-span-2">
          {incidents.isLoading ? <Skeleton className="h-40" /> : <IncidentTimeline events={incidents.data ?? []} />}
        </Panel>
      </div>

      <Tabs
        className="mt-6"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "alerts", label: "Active alerts", count: firing.length, icon: BellRing },
          { id: "rules", label: "Rules", count: rules.data?.length, icon: ListChecks },
          { id: "silences", label: "Silences", count: activeSilences, icon: BellOff },
          { id: "incidents", label: "Incident history", icon: History },
          { id: "channels", label: "Notification channels", icon: Megaphone },
        ]}
      />
      <div className="mt-4">
        {tab === "alerts" && <ActiveAlerts alerts={all} loading={alerts.isLoading} error={alerts.error} incidents={incidents.data ?? []} />}
        {tab === "rules" && <Rules rules={rules.data ?? []} error={rules.error} />}
        {tab === "silences" && <Silences rows={silences.data ?? []} />}
        {tab === "incidents" && <Incidents rows={incidents.data ?? []} />}
        {tab === "channels" && <Channels />}
      </div>
    </div>
  );
}

function IncidentTimeline({ events }: { events: AlertEvent[] }) {
  const data = useMemo(() => {
    const hours = 24;
    const now = Date.now();
    const start = now - hours * 3600_000;
    const firing = new Array(hours).fill(0);
    const resolved = new Array(hours).fill(0);
    for (const e of events) {
      const t = new Date(e.created_at).getTime();
      if (t < start) continue;
      const i = Math.min(hours - 1, Math.floor((t - start) / 3600_000));
      if (e.state === "firing") firing[i]++;
      else resolved[i]++;
    }
    const xs = Array.from({ length: hours }, (_, i) => start + i * 3600_000 + 1800_000);
    return { xs, firing, resolved };
  }, [events]);
  const ref = useEChart(
    (c) => ({
      backgroundColor: "transparent",
      animation: false,
      grid: { left: 4, right: 8, top: 10, bottom: 4, containLabel: true },
      tooltip: { ...baseTooltip(c), trigger: "axis", axisPointer: { type: "shadow" } },
      legend: { top: 0, right: 0, textStyle: { color: c.muted, fontSize: 11 }, itemWidth: 10, itemHeight: 8 },
      xAxis: { type: "time", axisLabel: { color: c.muted, fontSize: 10, hideOverlap: true }, axisLine: { lineStyle: { color: c.border } }, axisTick: { show: false } },
      yAxis: { type: "value", minInterval: 1, splitNumber: 3, axisLabel: { color: c.muted, fontSize: 10 }, splitLine: { lineStyle: { color: c.grid } } },
      series: [
        { name: "firing", type: "bar", stack: "x", barCategoryGap: "20%", itemStyle: { color: SEMANTIC.crit, borderRadius: [2, 2, 0, 0] }, data: data.xs.map((x, i) => [x, data.firing[i]]) },
        { name: "resolved", type: "bar", stack: "x", itemStyle: { color: SEMANTIC.ok }, data: data.xs.map((x, i) => [x, data.resolved[i]]) },
      ],
    }),
    [data],
    { height: 170 },
  );
  return <div ref={ref} style={{ height: 170, width: "100%" }} />;
}

function ActiveAlerts({ alerts, loading, error, incidents }: { alerts: Alert[]; loading: boolean; error: unknown; incidents: AlertEvent[] }) {
  const qc = useQueryClient();
  const { params } = useScope();
  const [duration, setDuration] = useState("2h");
  const silence = useMutation({
    mutationFn: (id: string) => api(`/alerts/${id}/silence`, { method: "POST", query: params, body: { duration, comment: "silenced from dashboard" } }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["/alerts"] });
      qc.invalidateQueries({ queryKey: ["/silences"] });
    },
  });
  const noisy = useMemo(() => {
    const m: Record<string, number> = {};
    incidents.filter((e) => e.state === "firing").forEach((e) => (m[e.rule_name] = (m[e.rule_name] ?? 0) + 1));
    return Object.entries(m)
      .map(([name, value]) => ({ name, value }))
      .sort((a, b) => b.value - a.value)
      .slice(0, 8);
  }, [incidents]);

  if (error) return <ErrorBox error={error} />;
  if (loading) return <Skeleton className="h-48" />;
  const sorted = [...alerts].sort((a, b) => Number(a.silenced) - Number(b.silenced) || sevRank(b.severity) - sevRank(a.severity) || +new Date(b.starts_at) - +new Date(a.starts_at));

  return (
    <div className="grid gap-3 xl:grid-cols-[1fr_320px]">
      <div className="space-y-2">
        {silence.error && <ErrorBox error={silence.error} />}
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          Silence for
          <Select value={duration} onChange={(e) => setDuration(e.target.value)} className="h-7 text-xs" aria-label="Silence duration">
            {["30m", "1h", "2h", "6h", "24h", "7d"].map((d) => (
              <option key={d}>{d}</option>
            ))}
          </Select>
        </div>
        {sorted.length === 0 && (
          <EmptyState title="No active alerts" icon={ShieldCheck}>
            Every rule is within its threshold.
          </EmptyState>
        )}
        {sorted.map((a) => {
          const tone = a.silenced ? "neutral" : a.severity === "critical" ? "danger" : a.severity === "warning" ? "warning" : "info";
          return (
            <div key={a.id} className={cn("panel flex items-start gap-3 p-3.5", a.silenced && "opacity-60")}>
              <span className="w-1 shrink-0 self-stretch rounded-full" style={{ background: a.silenced ? SEMANTIC.muted : SEV_COLOR[a.severity] ?? SEMANTIC.info }} />
              <StatusDot tone={tone} pulse={!a.silenced && a.state === "firing"} className="mt-1.5" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{a.rule_name}</span>
                  <StatusBadge status={a.severity} />
                  <StatusBadge status={a.state} />
                  {a.silenced && <span className="text-xs text-muted-foreground">silenced</span>}
                </div>
                <div className="mt-1 flex flex-wrap gap-1">
                  {Object.entries(a.labels)
                    .filter(([k]) => k !== "alertname")
                    .map(([k, v]) => (
                      <span key={k} className="rounded border border-border bg-panel-2 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                        {k}={v}
                      </span>
                    ))}
                </div>
                <div className="mt-1.5 text-xs text-muted-foreground">
                  value <span className="font-medium tabular-nums text-foreground">{Number(a.value).toPrecision(4)}</span> · since {timeAgo(a.starts_at)} ({new Date(a.starts_at).toLocaleString()})
                </div>
              </div>
              <AnalyzeButton target={{ kind: "alert", id: a.id, label: a.rule_name }} label="Analyze" />
              {!a.silenced && a.state === "firing" && (
                <Button size="sm" variant="outline" onClick={() => silence.mutate(a.id)} disabled={silence.isPending}>
                  <BellOff className="h-3.5 w-3.5" /> Silence
                </Button>
              )}
            </div>
          );
        })}
      </div>
      <Panel title="Noisiest rules" description="Rules that fired most often (incident history).">
        <BarGauge items={noisy} unit="count" color={SEMANTIC.warn} empty="No incidents yet" />
      </Panel>
    </div>
  );
}

const sevRank = (s: string) => ({ critical: 3, warning: 2, info: 1 })[s] ?? 0;

function Rules({ rules, error }: { rules: AlertRule[]; error: unknown }) {
  const qc = useQueryClient();
  const { params, project, projects } = useScope();
  const sp = useSearchParams();
  const [form, setForm] = useState({
    name: "",
    source: sp.get("source") === "logs" ? "logs" : "metrics",
    expr: sp.get("expr") ?? "",
    operator: ">",
    threshold: sp.get("source") === "logs" ? "0" : "0.9",
    for: "5m",
    severity: "warning",
    description: "",
  });
  const invalidate = () => qc.invalidateQueries({ queryKey: ["/alert-rules"] });
  const create = useMutation({
    mutationFn: () =>
      api("/alert-rules", {
        method: "POST",
        query: params,
        body: { ...form, threshold: Number(form.threshold), enabled: true, project_id: project ?? projects[0]?.id },
      }),
    onSuccess: () => {
      invalidate();
      setForm((f) => ({ ...f, name: "", expr: "", description: "" }));
    },
  });
  const toggle = useMutation({
    mutationFn: (r: AlertRule) => api(`/alert-rules/${r.id}`, { method: "PUT", query: params, body: { ...r, enabled: !r.enabled } }),
    onSuccess: invalidate,
  });
  const del = useMutation({
    mutationFn: (id: string) => api(`/alert-rules/${id}`, { method: "DELETE", query: params }),
    onSuccess: invalidate,
  });
  const examples = [
    { name: "HighCPU", source: "metrics", expr: "avg by (host_name) (system_cpu_busy)", threshold: "0.9" },
    { name: "DiskAlmostFull", source: "metrics", expr: "max by (host_name, mountpoint) (system_filesystem_utilization)", threshold: "0.9" },
    { name: "MemoryPressure", source: "metrics", expr: "max by (host_name) (system_memory_utilization)", threshold: "0.9" },
    {
      name: "ServiceErrorRate (APM)",
      source: "metrics",
      expr: 'sum by (service_name) (rate(apm_calls{status_code="STATUS_CODE_ERROR",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[5m])) / sum by (service_name) (rate(apm_calls{span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[5m]))',
      threshold: "0.05",
    },
    { name: "ErrorLogsSpike (logs)", source: "logs", expr: 'sum by (service_name) (count_over_time({observepilot_organization_id=~".+"} | detected_level=~"(?i)error|fatal" [5m]))', threshold: "50" },
    { name: "OOMKilled (logs)", source: "logs", expr: 'sum by (host_name) (count_over_time({log_source="journald"} |~ "(?i)out of memory|oom-kill" [10m]))', threshold: "0" },
  ];
  const cols: ColumnDef<AlertRule, unknown>[] = [
    {
      header: "Rule",
      accessorKey: "name",
      cell: (c) => (
        <div>
          <div className="font-medium">{String(c.getValue())}</div>
          {c.row.original.description && <div className="text-xs text-muted-foreground">{c.row.original.description}</div>}
        </div>
      ),
    },
    {
      header: "Condition",
      accessorFn: (r) => `${r.expr} ${r.operator} ${r.threshold}`,
      cell: (c) => (
        <span className="flex items-center gap-1.5">
          <span className={cn("rounded px-1.5 py-0.5 text-[10px] font-medium uppercase", c.row.original.source === "logs" ? "bg-accent/15 text-accent" : "bg-primary/15 text-primary")}>
            {c.row.original.source === "logs" ? "logs" : "metrics"}
          </span>
          <code className="rounded bg-panel-2 px-1.5 py-0.5 font-mono text-[11px]">{String(c.getValue())}</code>
        </span>
      ),
    },
    { header: "For", accessorKey: "for" },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    {
      header: "Enabled",
      accessorKey: "enabled",
      cell: (c) => (
        <button
          onClick={() => toggle.mutate(c.row.original)}
          className={cn("relative h-5 w-9 rounded-full transition-colors", c.getValue() ? "bg-success" : "bg-muted-foreground/30")}
          aria-label="Toggle rule"
        >
          <span className={cn("absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-all", c.getValue() ? "left-[18px]" : "left-0.5")} />
        </button>
      ),
    },
    {
      header: "",
      id: "del",
      enableSorting: false,
      cell: (c) => (
        <Button
          size="icon-sm"
          variant="ghost"
          onClick={() => window.confirm(`Delete rule "${c.row.original.name}"?`) && del.mutate(c.row.original.id)}
          aria-label="Delete rule"
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      ),
    },
  ];
  return (
    <div className="space-y-3">
      <Panel title="New alert rule" icon={Plus}>
        <div className="grid gap-2 md:grid-cols-12">
          <Input className="md:col-span-2" placeholder="Name (e.g. HighCPU)" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <Select className="md:col-span-1" value={form.source} onChange={(e) => setForm({ ...form, source: e.target.value })} aria-label="Source" title="Evaluate against metrics (MetricsQL) or logs (LogQL)">
            <option value="metrics">Metrics</option>
            <option value="logs">Logs</option>
          </Select>
          <Input
            className="font-mono md:col-span-5"
            placeholder={form.source === "logs" ? 'LogQL metric query, e.g. sum(count_over_time({service_name="api"} |= "error" [5m]))' : "MetricsQL expression"}
            value={form.expr}
            onChange={(e) => setForm({ ...form, expr: e.target.value })}
          />
          <Select className="md:col-span-1" value={form.operator} onChange={(e) => setForm({ ...form, operator: e.target.value })} aria-label="Operator">
            {[">", ">=", "<", "<=", "==", "!="].map((o) => (
              <option key={o}>{o}</option>
            ))}
          </Select>
          <Input className="md:col-span-1" value={form.threshold} onChange={(e) => setForm({ ...form, threshold: e.target.value })} aria-label="Threshold" />
          <Input className="md:col-span-1" value={form.for} onChange={(e) => setForm({ ...form, for: e.target.value })} aria-label="For" title="Pending duration" />
          <Select className="md:col-span-1" value={form.severity} onChange={(e) => setForm({ ...form, severity: e.target.value })} aria-label="Severity">
            {["info", "warning", "critical"].map((s) => (
              <option key={s}>{s}</option>
            ))}
          </Select>
          <Input className="md:col-span-9" placeholder="Description (optional)" value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          <Button className="md:col-span-3" onClick={() => create.mutate()} disabled={!form.name || !form.expr || create.isPending}>
            <Plus className="h-4 w-4" /> Create rule
          </Button>
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
          Examples:
          {examples.map((x) => (
            <button key={x.name} onClick={() => setForm({ ...form, ...x })} className="rounded border border-border bg-panel-2 px-1.5 py-0.5 hover:text-foreground">
              {x.name}
            </button>
          ))}
        </div>
        {create.error && <ErrorBox error={create.error} className="mt-2" />}
      </Panel>
      {(error || toggle.error || del.error) && <ErrorBox error={error || toggle.error || del.error} />}
      <DataTable data={rules} columns={cols} searchPlaceholder="Filter rules…" />
    </div>
  );
}

function Silences({ rows }: { rows: Silence[] }) {
  const qc = useQueryClient();
  const { params } = useScope();
  const expire = useMutation({
    mutationFn: (id: string) => api(`/silences/${id}`, { method: "DELETE", query: params }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["/silences"] });
      qc.invalidateQueries({ queryKey: ["/alerts"] });
    },
  });
  const cols: ColumnDef<Silence, unknown>[] = [
    { header: "Matchers", accessorFn: (s) => labelsToString(s.matchers), cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    { header: "Comment", accessorKey: "comment" },
    { header: "Created by", accessorKey: "created_by", cell: (c) => <span className="text-xs">{String(c.getValue())}</span> },
    {
      header: "Status",
      accessorFn: (s) => (new Date(s.ends_at).getTime() > Date.now() ? "active" : "expired"),
      cell: (c) => <StatusBadge status={String(c.getValue()) === "active" ? "active" : "inactive"} />,
    },
    { header: "Ends", accessorKey: "ends_at", cell: (c) => <span className="text-xs">{new Date(String(c.getValue())).toLocaleString()}</span> },
    {
      header: "",
      id: "x",
      enableSorting: false,
      cell: (c) =>
        new Date(c.row.original.ends_at).getTime() > Date.now() ? (
          <Button size="xs" variant="outline" onClick={() => expire.mutate(c.row.original.id)}>
            Expire
          </Button>
        ) : null,
    },
  ];
  return (
    <div className="space-y-2">
      {expire.error && <ErrorBox error={expire.error} />}
      <DataTable data={rows} columns={cols} empty="No silences" />
    </div>
  );
}

function Incidents({ rows }: { rows: AlertEvent[] }) {
  const cols: ColumnDef<AlertEvent, unknown>[] = [
    { header: "Time", accessorKey: "created_at", cell: (c) => <span className="whitespace-nowrap text-xs">{new Date(String(c.getValue())).toLocaleString()}</span> },
    { header: "Rule", accessorKey: "rule_name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Transition", accessorKey: "state", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Severity", accessorKey: "severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "Value", accessorKey: "value", cell: (c) => <span className="tabular-nums">{Number(c.getValue()).toPrecision(4)}</span> },
    { header: "Labels", accessorFn: (e) => labelsToString(e.labels, ["alertname"]), cell: (c) => <span className="text-xs text-muted-foreground">{String(c.getValue())}</span> },
  ];
  return <DataTable data={rows} columns={cols} pageSize={50} initialSort={[{ id: "created_at", desc: true }]} empty="No incidents recorded" />;
}

function Channels() {
  const qc = useQueryClient();
  const { params, project, projects } = useScope();
  const q = useApi<Channel[]>("/channels");
  const [form, setForm] = useState({ name: "", type: "webhook", url: "", min_severity: "warning" });
  const create = useMutation({
    mutationFn: () => api("/channels", { method: "POST", query: params, body: { ...form, project_id: project ?? projects[0]?.id } }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["/channels"] });
      setForm((f) => ({ ...f, name: "", url: "" }));
    },
  });
  const del = useMutation({
    mutationFn: (id: string) => api(`/channels/${id}`, { method: "DELETE", query: params }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["/channels"] }),
  });
  const cols: ColumnDef<Channel, unknown>[] = [
    { header: "Name", accessorKey: "name", cell: (c) => <span className="font-medium">{String(c.getValue())}</span> },
    { header: "Type", accessorKey: "type", cell: (c) => <span className="capitalize">{String(c.getValue())}</span> },
    { header: "Min severity", accessorKey: "min_severity", cell: (c) => <StatusBadge status={String(c.getValue())} /> },
    { header: "URL", accessorKey: "url", cell: (c) => <span className="font-mono text-xs">{String(c.getValue())}</span> },
    {
      header: "",
      id: "del",
      enableSorting: false,
      cell: (c) => (
        <Button size="icon-sm" variant="ghost" onClick={() => window.confirm(`Delete channel "${c.row.original.name}"?`) && del.mutate(c.row.original.id)} aria-label="Delete channel">
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      ),
    },
  ];
  return (
    <div className="space-y-3">
      <Panel title="Add notification channel" icon={Megaphone}>
        <div className="grid gap-2 md:grid-cols-12">
          <Input className="md:col-span-3" placeholder="Name (e.g. ops-slack)" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <Select className="md:col-span-2" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} aria-label="Type">
            <option value="webhook">Webhook</option>
            <option value="slack">Slack</option>
          </Select>
          <Input className="md:col-span-4" placeholder="https://hooks.example.com/…" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} />
          <Select className="md:col-span-1" value={form.min_severity} onChange={(e) => setForm({ ...form, min_severity: e.target.value })} aria-label="Minimum severity">
            {["info", "warning", "critical"].map((s) => (
              <option key={s}>{s}</option>
            ))}
          </Select>
          <Button className="md:col-span-2" onClick={() => create.mutate()} disabled={!form.url || create.isPending}>
            <Plus className="h-4 w-4" /> Add
          </Button>
        </div>
        {(create.error || del.error) && <ErrorBox error={create.error || del.error} className="mt-2" />}
      </Panel>
      {q.error && <ErrorBox error={q.error} />}
      <DataTable data={q.data ?? []} columns={cols} empty="No channels — alerts are only visible in the dashboard and CLI." />
    </div>
  );
}
