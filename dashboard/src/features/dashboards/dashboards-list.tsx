"use client";

// Custom dashboards list: create (blank or from a template), import a
// Grafana dashboard or an ObservePilot dashboard-as-code document.

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import { useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { FileUp, LayoutDashboard, Plus } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { Badge, Button, EmptyState, ErrorBox, Input, Modal, Segmented, Skeleton, Textarea } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { timeAgo } from "@/lib/utils";
import type { Dashboard, DashboardDefinition, ImportReport } from "@/types/dashboards";

const TEMPLATES: { name: string; description: string; tags: string[]; definition: DashboardDefinition }[] = [
  {
    name: "Host overview",
    description: "CPU, memory, disk and network of the selected hosts",
    tags: ["infrastructure"],
    definition: {
      variables: [{ name: "host", type: "query", query: "label_values(system_cpu_busy, host_name)", multi: true, include_all: true }],
      panels: [
        { id: "cpu", title: "CPU busy", type: "timeseries", unit: "percent", grid: { x: 0, y: 0, w: 12, h: 8 }, targets: [{ kind: "metrics", query: 'avg by (host_name) (system_cpu_busy{host_name=~"$host"})', legend: "{{host_name}}" }] },
        { id: "mem", title: "Memory used", type: "timeseries", unit: "percent", grid: { x: 12, y: 0, w: 12, h: 8 }, targets: [{ kind: "metrics", query: 'max by (host_name) (system_memory_utilization{host_name=~"$host"})', legend: "{{host_name}}" }] },
        { id: "disk", title: "Disk usage", type: "bar", unit: "percent", grid: { x: 0, y: 1, w: 12, h: 8 }, thresholds: [{ value: 0.8, color: "orange" }, { value: 0.9, color: "red" }], targets: [{ kind: "metrics", query: 'max by (host_name, mountpoint) (system_filesystem_utilization{host_name=~"$host"})', legend: "{{host_name}} {{mountpoint}}" }] },
        { id: "net", title: "Network received", type: "timeseries", unit: "bytesRate", grid: { x: 12, y: 1, w: 12, h: 8 }, targets: [{ kind: "metrics", query: 'sum by (host_name) (rate(system_network_io{host_name=~"$host",direction="receive"}[$__rate_interval]))', legend: "{{host_name}}" }] },
      ],
    },
  },
  {
    name: "APM service overview",
    description: "RED metrics of the selected service from traces",
    tags: ["apm"],
    definition: {
      variables: [{ name: "service", type: "query", query: "label_values(apm_calls, service_name)" }],
      panels: [
        { id: "rps", title: "Throughput", type: "stat", unit: "ops", grid: { x: 0, y: 0, w: 6, h: 4 }, targets: [{ kind: "metrics", query: 'sum(rate(apm_calls{service_name="$service",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[$__rate_interval]))' }] },
        { id: "err", title: "Error rate", type: "stat", unit: "percent", grid: { x: 6, y: 0, w: 6, h: 4 }, thresholds: [{ value: 0.01, color: "orange" }, { value: 0.05, color: "red" }], targets: [{ kind: "metrics", query: 'sum(rate(apm_calls{service_name="$service",status_code="STATUS_CODE_ERROR",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[$__rate_interval])) / sum(rate(apm_calls{service_name="$service",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[$__rate_interval]))' }] },
        { id: "p99", title: "P99 latency", type: "stat", unit: "latency", grid: { x: 12, y: 0, w: 6, h: 4 }, targets: [{ kind: "metrics", query: 'histogram_quantile(0.99, sum by (le) (rate(apm_duration_bucket{service_name="$service",span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"}[$__rate_interval])))' }] },
        { id: "exc", title: "Exceptions", type: "stat", unit: "count", grid: { x: 18, y: 0, w: 6, h: 4 }, targets: [{ kind: "metrics", query: 'sum(increase(apm_events{service_name="$service",exception_type!=""}[$__range]))' }] },
        { id: "lat", title: "Latency by operation (P95)", type: "timeseries", unit: "latency", grid: { x: 0, y: 1, w: 12, h: 9 }, targets: [{ kind: "metrics", query: 'topk(8, histogram_quantile(0.95, sum by (span_name, le) (rate(apm_duration_bucket{service_name="$service"}[$__rate_interval]))))', legend: "{{span_name}}" }] },
        { id: "traces", title: "Recent error traces", type: "traces", grid: { x: 12, y: 1, w: 12, h: 9 }, targets: [{ kind: "traces", query: '{ resource.service.name = "$service" && status = error }' }] },
      ],
    },
  },
  {
    name: "Docker containers",
    description: "CPU, memory and restarts of containers",
    tags: ["docker"],
    definition: {
      variables: [{ name: "host", type: "query", query: "label_values(container_cpu_utilization, host_name)", multi: true, include_all: true }],
      panels: [
        { id: "cpu", title: "Container CPU (top 10)", type: "timeseries", unit: "percent", grid: { x: 0, y: 0, w: 12, h: 9 }, targets: [{ kind: "metrics", query: 'topk(10, max by (container_name) (container_cpu_utilization{host_name=~"$host"}))', legend: "{{container_name}}" }] },
        { id: "mem", title: "Container memory (top 10)", type: "timeseries", unit: "bytes", grid: { x: 12, y: 0, w: 12, h: 9 }, targets: [{ kind: "metrics", query: 'topk(10, max by (container_name) (container_memory_usage{host_name=~"$host"}))', legend: "{{container_name}}" }] },
        { id: "rst", title: "Restarts (range)", type: "table", unit: "count", grid: { x: 0, y: 1, w: 12, h: 8 }, targets: [{ kind: "metrics", query: 'sort_desc(sum by (host_name, container_name) (increase(container_restarts{host_name=~"$host"}[$__range])) > 0)', legend: "{{host_name}} / {{container_name}}" }] },
        { id: "err", title: "Error log lines by container", type: "bar", unit: "count", grid: { x: 12, y: 1, w: 12, h: 8 }, targets: [{ kind: "logs_metric", query: 'topk(10, sum by (container_name) (count_over_time({log_source="docker"} |~ "(?i)error|exception" [$__range])))', legend: "{{container_name}}" }] },
      ],
    },
  },
  {
    name: "Logs overview",
    description: "Log volume, error lines and live logs",
    tags: ["logs"],
    definition: {
      panels: [
        { id: "vol", title: "Log volume by source", type: "timeseries", stacked: true, grid: { x: 0, y: 0, w: 12, h: 8 }, targets: [{ kind: "logs_metric", query: 'sum by (log_source) (count_over_time({observepilot_organization_id=~".+"} [$__rate_interval]))', legend: "{{log_source}}" }] },
        { id: "err", title: "Error lines by service", type: "timeseries", grid: { x: 12, y: 0, w: 12, h: 8 }, targets: [{ kind: "logs_metric", query: 'sum by (service_name) (count_over_time({observepilot_organization_id=~".+"} | detected_level=~"(?i)error|fatal" [$__rate_interval]))', legend: "{{service_name}}" }] },
        { id: "logs", title: "Errors", type: "logs", grid: { x: 0, y: 1, w: 24, h: 12 }, targets: [{ kind: "logs", query: '{observepilot_organization_id=~".+"} | detected_level=~"(?i)error|fatal"' }] },
      ],
    },
  },
];

export function DashboardsList() {
  const router = useRouter();
  const qc = useQueryClient();
  const { params } = useScope();
  const list = useApi<Dashboard[]>("/dashboards");
  const [create, setCreate] = useState(false);
  const [importOpen, setImportOpen] = useState(false);

  const columns = useMemo<ColumnDef<Dashboard, unknown>[]>(
    () => [
      {
        accessorKey: "title",
        header: "Dashboard",
        cell: ({ row }) => (
          <div>
            <div className="font-medium">{row.original.title}</div>
            {row.original.description && <div className="text-xs text-muted-foreground">{row.original.description}</div>}
          </div>
        ),
      },
      { accessorKey: "tags", header: "Tags", cell: ({ row }) => <div className="flex flex-wrap gap-1">{(row.original.tags ?? []).map((t) => <Badge key={t}>{t}</Badge>)}</div> },
      { accessorKey: "uid", header: "UID", cell: ({ getValue }) => <span className="font-mono text-xs text-muted-foreground">{getValue() as string}</span> },
      { accessorKey: "updated_at", header: "Updated", cell: ({ row }) => <span className="text-xs text-muted-foreground">{timeAgo(row.original.updated_at)}{row.original.updated_by ? ` by ${row.original.updated_by}` : ""}</span> },
    ],
    [],
  );

  const fromTemplate = async (t: (typeof TEMPLATES)[number] | null, title: string) => {
    const d = await api<Dashboard>("/dashboards", {
      method: "POST",
      query: params,
      body: { title: title || t?.name || "New dashboard", description: t?.description, tags: t?.tags, definition: t?.definition ?? { panels: [] } },
    });
    qc.invalidateQueries({ queryKey: ["/dashboards"] });
    router.push(`/dashboards/${d.uid}`);
  };

  return (
    <>
      <PageHeader
        title="Dashboards"
        icon={LayoutDashboard}
        description="Your own dashboards over metrics, logs and traces — with variables, saved queries, Grafana import and dashboards as code."
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => setImportOpen(true)}>
              <FileUp className="h-4 w-4" /> Import
            </Button>
            <Button size="sm" onClick={() => setCreate(true)}>
              <Plus className="h-4 w-4" /> New dashboard
            </Button>
          </>
        }
      />
      {list.error && <ErrorBox error={list.error} className="mb-3" />}
      {list.isLoading ? (
        <Skeleton className="h-64" />
      ) : (list.data ?? []).length === 0 ? (
        <EmptyState
          title="No dashboards yet"
          icon={LayoutDashboard}
          action={
            <div className="flex gap-2">
              <Button size="sm" onClick={() => setCreate(true)}>
                <Plus className="h-4 w-4" /> Create one
              </Button>
              <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>
                <FileUp className="h-4 w-4" /> Import from Grafana
              </Button>
            </div>
          }
        >
          Start from a template (hosts, APM service, Docker, logs), a blank dashboard, a Grafana dashboard JSON or a file managed with <span className="font-mono">observe dashboards apply</span>.
        </EmptyState>
      ) : (
        <div className="panel p-3">
          <DataTable data={list.data ?? []} columns={columns} searchPlaceholder="Filter dashboards…" onRowClick={(d) => router.push(`/dashboards/${d.uid}`)} />
        </div>
      )}
      <CreateDialog open={create} onClose={() => setCreate(false)} onCreate={fromTemplate} />
      <ImportDialog open={importOpen} onClose={() => setImportOpen(false)} onDone={(uid) => router.push(`/dashboards/${uid}`)} />
    </>
  );
}

function CreateDialog({ open, onClose, onCreate }: { open: boolean; onClose: () => void; onCreate: (t: (typeof TEMPLATES)[number] | null, title: string) => Promise<void> }) {
  const [title, setTitle] = useState("");
  const [tpl, setTpl] = useState<number>(-1);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      title="New dashboard"
      footer={
        <>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              setErr(undefined);
              try {
                await onCreate(tpl >= 0 ? TEMPLATES[tpl] : null, title);
              } catch (e) {
                setErr((e as Error).message);
              } finally {
                setBusy(false);
              }
            }}
          >
            Create
          </Button>
        </>
      }
    >
      <label className="block text-xs font-medium">
        Title
        <Input className="mt-1" value={title} onChange={(e) => setTitle(e.target.value)} placeholder={tpl >= 0 ? TEMPLATES[tpl].name : "My dashboard"} autoFocus />
      </label>
      <div className="mt-3 grid gap-2 sm:grid-cols-2">
        <button onClick={() => setTpl(-1)} className={`rounded-md border p-3 text-left text-sm ${tpl === -1 ? "border-primary bg-primary/5" : "hover:border-border-strong"}`}>
          <div className="font-medium">Blank</div>
          <div className="text-xs text-muted-foreground">Start empty and add panels</div>
        </button>
        {TEMPLATES.map((t, i) => (
          <button key={t.name} onClick={() => setTpl(i)} className={`rounded-md border p-3 text-left text-sm ${tpl === i ? "border-primary bg-primary/5" : "hover:border-border-strong"}`}>
            <div className="font-medium">{t.name}</div>
            <div className="text-xs text-muted-foreground">{t.description}</div>
          </button>
        ))}
      </div>
      {err && <ErrorBox error={err} className="mt-3" />}
    </Modal>
  );
}

function ImportDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: (uid: string) => void }) {
  const { params } = useScope();
  const qc = useQueryClient();
  const [kind, setKind] = useState<"grafana" | "observepilot">("grafana");
  const [text, setText] = useState("");
  const [overwrite, setOverwrite] = useState(false);
  const [err, setErr] = useState<string>();
  const [report, setReport] = useState<ImportReport>();

  const run = async () => {
    setErr(undefined);
    try {
      const parsed = JSON.parse(text);
      if (kind === "grafana") {
        const rep = await api<ImportReport>("/dashboards/import/grafana", { method: "POST", query: params, body: { dashboard: parsed, overwrite } });
        qc.invalidateQueries({ queryKey: ["/dashboards"] });
        if (rep.warnings?.length) setReport(rep);
        else onDone(rep.dashboard.uid);
      } else {
        const d = await api<Dashboard>("/dashboards/apply", { method: "POST", query: params, body: parsed });
        qc.invalidateQueries({ queryKey: ["/dashboards"] });
        onDone(d.uid);
      }
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      icon={FileUp}
      title="Import dashboard"
      footer={
        report ? (
          <Button size="sm" onClick={() => onDone(report.dashboard.uid)}>
            Open dashboard
          </Button>
        ) : (
          <>
            <Button variant="outline" size="sm" onClick={onClose}>
              Cancel
            </Button>
            <Button size="sm" onClick={run} disabled={!text.trim()}>
              Import
            </Button>
          </>
        )
      }
    >
      {report ? (
        <div className="space-y-2 text-sm">
          <p>
            Imported <b>{report.dashboard.title}</b> with {report.panels} panels. Some parts could not be converted:
          </p>
          <ul className="list-disc space-y-1 pl-5 text-xs text-muted-foreground">
            {report.warnings?.map((w, i) => <li key={i}>{w}</li>)}
          </ul>
        </div>
      ) : (
        <div className="space-y-3">
          <Segmented
            value={kind}
            onChange={setKind}
            options={[
              { id: "grafana", label: "Grafana JSON" },
              { id: "observepilot", label: "ObservePilot JSON" },
            ]}
          />
          <p className="text-xs text-muted-foreground">
            {kind === "grafana"
              ? "Paste a Grafana dashboard JSON model (Dashboard settings → JSON Model, or a grafana.com download). Prometheus / VictoriaMetrics, Loki and Tempo queries, variables, units and thresholds are converted."
              : "Paste a document exported from ObservePilot (Export button, or observe dashboards export --format json). An existing dashboard with the same uid is updated."}
          </p>
          <input
            type="file"
            accept=".json,application/json"
            className="text-xs"
            onChange={async (e) => {
              const f = e.target.files?.[0];
              if (f) setText(await f.text());
            }}
          />
          <Textarea rows={14} value={text} onChange={(e) => setText(e.target.value)} placeholder="{ … }" spellCheck={false} />
          {kind === "grafana" && (
            <label className="flex items-center gap-2 text-xs">
              <input type="checkbox" checked={overwrite} onChange={(e) => setOverwrite(e.target.checked)} /> Overwrite an existing dashboard with the same uid
            </label>
          )}
          {err && <ErrorBox error={err} />}
        </div>
      )}
    </Modal>
  );
}
