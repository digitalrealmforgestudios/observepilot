"use client";

import { useState } from "react";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { Card, CardContent, CardHeader, CardTitle, EmptyState, ErrorBox, Input, Tabs } from "@/components/ui";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { formatBytes } from "@/lib/utils";
import type { Page, Resource } from "@/types/api";

type Tab = "clusters" | "nodes" | "namespaces" | "pods" | "workloads" | "events" | "logs" | "usage";

export function KubernetesView() {
  const [tab, setTab] = useState<Tab>("clusters");
  const [ns, setNs] = useState("");
  const [pod, setPod] = useState("");
  const path: Record<string, string> = {
    clusters: "/kubernetes/clusters",
    nodes: "/kubernetes/nodes",
    namespaces: "/kubernetes/namespaces",
    pods: "/kubernetes/pods",
    workloads: "/kubernetes/workloads",
  };
  const q = useApi<Page<Resource>>(path[tab] ?? null, { limit: 5000, ...(ns ? { "attr.k8s.namespace.name": ns } : {}) }, { refetchInterval: 30_000 });
  const clusters = useApi<Page<Resource>>("/kubernetes/clusters", { limit: 10 });
  const cols: Record<string, unknown> = { clusters: columns.k8sCluster, nodes: columns.k8sNode, namespaces: columns.k8sNamespace, pods: columns.k8sPod, workloads: columns.k8sWorkload };

  return (
    <div>
      <PageHeader
        title="Kubernetes"
        description="Clusters, nodes, workloads and pods discovered by the node agent (DaemonSet) and cluster collector (Deployment)."
        actions={<Input placeholder="Namespace filter" value={ns} onChange={(e) => setNs(e.target.value)} className="w-48" />}
      />
      {clusters.data?.total === 0 && (
        <EmptyState title="No Kubernetes cluster reported yet">
          Deploy <code>deployments/kubernetes</code> (node agent DaemonSet + cluster collector Deployment with read-only RBAC).
        </EmptyState>
      )}
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "clusters", label: "Clusters" },
          { id: "nodes", label: "Nodes" },
          { id: "namespaces", label: "Namespaces" },
          { id: "workloads", label: "Workloads" },
          { id: "pods", label: "Pods" },
          { id: "usage", label: "Resource usage" },
          { id: "events", label: "Events" },
          { id: "logs", label: "Container logs" },
        ]}
      />
      <div className="mt-4">
        {q.error && path[tab] && <ErrorBox error={q.error} />}
        {path[tab] && <DataTable data={q.data?.items ?? []} columns={cols[tab] as never} onRowClick={tab === "pods" ? (r) => { setPod(r.attributes?.["k8s.pod.name"] ?? ""); setTab("logs"); } : undefined} />}
        {tab === "events" && <LogViewer filter={{ source: "kubernetes_events", namespace: ns || undefined }} />}
        {tab === "logs" && (
          <div className="space-y-2">
            <Input placeholder="Pod name" value={pod} onChange={(e) => setPod(e.target.value)} className="max-w-xs" />
            <LogViewer filter={{ source: "kubernetes", namespace: ns || undefined, pod: pod || undefined }} />
          </div>
        )}
        {tab === "usage" && <K8sUsage namespace={ns} />}
      </div>
    </div>
  );
}

function K8sUsage({ namespace }: { namespace: string }) {
  const sel = namespace ? `{k8s_namespace_name="${namespace.replace(/"/g, "")}"}` : "";
  const cpu = useMetricQuery(`topk(10, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_cpu_usage${sel}))`);
  const mem = useMetricQuery(`topk(10, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_memory_working_set${sel}))`);
  const panels = [
    { title: "Pod CPU (cores)", q: cpu, fmt: (v: number) => v.toFixed(2) },
    { title: "Pod memory (working set)", q: mem, fmt: (v: number) => formatBytes(v) },
  ];
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {panels.map(({ title, q, fmt }) => (
        <Card key={title}>
          <CardHeader>
            <CardTitle>{title}</CardTitle>
          </CardHeader>
          <CardContent className="p-2">{q.error ? <ErrorBox error={q.error} /> : <TimeSeriesChart series={q.data?.series ?? []} format={fmt} height={260} />}</CardContent>
        </Card>
      ))}
    </div>
  );
}
