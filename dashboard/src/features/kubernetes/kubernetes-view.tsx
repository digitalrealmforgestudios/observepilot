"use client";

import { useState } from "react";
import { Boxes, FileCode2, KeyRound, Layers, ListTree, Network, ScrollText, Server, ShipWheel, Zap } from "lucide-react";
import { K8sExplorer } from "./k8s-explorer";
import { useApi } from "@/hooks/use-api";
import { DashboardRow, PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { MetricPanel, MetricStat, Panel, StatPanel } from "@/components/panels/panel";
import { Donut } from "@/components/charts/viz";
import { SEMANTIC } from "@/components/charts/echarts";
import { EmptyState, ErrorBox, Input, Tabs } from "@/components/ui";
import { useTimeRange } from "@/lib/ui-state";
import { promEscape, titleCase } from "@/lib/utils";
import type { Page, Resource } from "@/types/api";

type Tab = "clusters" | "nodes" | "namespaces" | "pods" | "workloads" | "explorer" | "configmaps" | "events" | "logs";

const PHASE_COLORS: Record<string, string> = { Running: SEMANTIC.ok, Succeeded: SEMANTIC.info, Pending: SEMANTIC.warn, Failed: SEMANTIC.crit, Unknown: SEMANTIC.muted };

export function KubernetesView() {
  const { refreshMs } = useTimeRange();
  const refetch = refreshMs || false;
  const [tab, setTab] = useState<Tab>("pods");
  const [ns, setNs] = useState("");
  const [pod, setPod] = useState("");
  const nsQ = ns ? { "attr.k8s.namespace.name": ns } : {};
  const clusters = useApi<Page<Resource>>("/kubernetes/clusters", { limit: 100 }, { refetchInterval: refetch });
  const nodes = useApi<Page<Resource>>("/kubernetes/nodes", { limit: 5000 }, { refetchInterval: refetch });
  const namespaces = useApi<Page<Resource>>("/kubernetes/namespaces", { limit: 5000 });
  const pods = useApi<Page<Resource>>("/kubernetes/pods", { limit: 5000, ...nsQ }, { refetchInterval: refetch });
  const workloads = useApi<Page<Resource>>("/kubernetes/workloads", { limit: 5000, ...nsQ }, { refetchInterval: refetch });

  const podList = pods.data?.items ?? [];
  const nodeList = nodes.data?.items ?? [];
  const phases: Record<string, number> = {};
  podList.forEach((p) => {
    const ph = p.attributes?.["k8s.pod.phase"] || titleCase(p.state || "unknown");
    phases[ph] = (phases[ph] ?? 0) + 1;
  });
  const readyNodes = nodeList.filter((n) => n.state === "ready" || n.attributes?.["k8s.node.ready"] === "true").length;
  const wl = workloads.data?.items ?? [];
  const deployments = wl.filter((w) => w.type === "k8s_deployment");
  const healthyDeploy = deployments.filter((d) => d.attributes?.["k8s.replicas.ready"] === d.attributes?.["k8s.replicas.desired"]).length;
  const restarts = podList.reduce((n, p) => n + Number(p.attributes?.["k8s.pod.restarts"] ?? 0), 0);
  const sel = ns ? `{k8s_namespace_name="${promEscape(ns)}"}` : "";
  const noCluster = clusters.data?.total === 0 && !clusters.isLoading;

  return (
    <div>
      <PageHeader
        icon={ShipWheel}
        title="Kubernetes"
        description="Clusters, nodes, workloads and pods from the node agent (DaemonSet) and cluster collector (Deployment)."
        actions={<Input placeholder="Namespace filter" value={ns} onChange={(e) => setNs(e.target.value)} className="h-8 w-48 text-xs" />}
      />
      {noCluster ? (
        <EmptyState title="No Kubernetes cluster reported yet" icon={ShipWheel}>
          Deploy <code className="font-mono text-xs">kubectl apply -k deployments/kubernetes/agent</code> — a node agent DaemonSet plus a cluster collector Deployment with read-only RBAC (no cluster-admin). Clusters, nodes, workloads, pods, events and container logs appear here automatically.
        </EmptyState>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
            <StatPanel title="Clusters" icon={ShipWheel} loading={clusters.isLoading} value={clusters.data?.total} unit="count" color={SEMANTIC.info} sub={clusters.data?.items[0]?.attributes?.["k8s.version"] ?? "version —"} />
            <StatPanel
              title="Nodes ready"
              icon={Server}
              loading={nodes.isLoading}
              display={`${readyNodes}/${nodeList.length}`}
              value={nodeList.length ? readyNodes / nodeList.length : undefined}
              thresholds={{ warn: 0.999, crit: 0.8 }}
              invert
              sub={`${namespaces.data?.total ?? 0} namespaces`}
            />
            <StatPanel title="Pods running" icon={Boxes} loading={pods.isLoading} display={`${phases.Running ?? 0}/${podList.length}`} color={SEMANTIC.ok} sub={ns ? `namespace ${ns}` : "all namespaces"} />
            <StatPanel
              title="Pending / failed"
              loading={pods.isLoading}
              display={`${phases.Pending ?? 0} / ${phases.Failed ?? 0}`}
              color={(phases.Pending ?? 0) + (phases.Failed ?? 0) ? SEMANTIC.crit : SEMANTIC.ok}
              sub="pods not running"
            />
            <StatPanel
              title="Deployments"
              icon={Layers}
              loading={workloads.isLoading}
              display={`${healthyDeploy}/${deployments.length}`}
              color={healthyDeploy === deployments.length ? SEMANTIC.ok : SEMANTIC.warn}
              sub="fully available"
            />
            <StatPanel title="Container restarts" icon={Zap} loading={pods.isLoading} value={restarts} unit="count" color={restarts ? SEMANTIC.warn : SEMANTIC.ok} sub="current pods" />
          </div>

          <DashboardRow title="Resource usage" icon={Zap}>
            <div className="grid gap-3 xl:grid-cols-3">
              <MetricPanel
                title="Node CPU (cores)"
                queries={[
                  { query: "sum by (k8s_node_name) (k8s_node_cpu_usage)", name: (l) => `${l.k8s_node_name} used` },
                  { query: "sum by (k8s_node_name) (k8s_node_cpu_allocatable)", name: (l) => `${l.k8s_node_name} allocatable` },
                ]}
                unit="number"
                min={0}
                area={false}
                group="k8s"
              />
              <MetricPanel
                title="Node memory (working set)"
                queries={[
                  { query: "sum by (k8s_node_name) (k8s_node_memory_working_set)", name: (l) => `${l.k8s_node_name} used` },
                  { query: "sum by (k8s_node_name) (k8s_node_memory_allocatable)", name: (l) => `${l.k8s_node_name} allocatable` },
                ]}
                unit="bytes"
                min={0}
                area={false}
                group="k8s"
              />
              <Panel title="Pod phases">
                <Donut data={Object.entries(phases).map(([k, v]) => ({ name: k, value: v, color: PHASE_COLORS[k] }))} unit="count" height={170} centerLabel="pods" />
              </Panel>
              <MetricPanel title="Top pods by CPU (cores)" queries={[{ query: `topk(10, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_cpu_usage${sel}))`, name: (l) => `${l.k8s_namespace_name}/${l.k8s_pod_name}` }]} unit="number" min={0} legend="table" group="k8s" />
              <MetricPanel title="Top pods by memory" queries={[{ query: `topk(10, sum by (k8s_namespace_name, k8s_pod_name) (k8s_pod_memory_working_set${sel}))`, name: (l) => `${l.k8s_namespace_name}/${l.k8s_pod_name}` }]} unit="bytes" min={0} legend="table" group="k8s" />
              <MetricPanel
                title="Pod restarts (rate)"
                description="Restarts per pod over the selected window — crash loops stand out immediately."
                queries={[{ query: `topk(10, sum by (k8s_namespace_name, k8s_pod_name) (increase(k8s_pod_restarts${sel}[15m]))) > 0`, name: (l) => `${l.k8s_namespace_name}/${l.k8s_pod_name}` }]}
                unit="count"
                min={0}
                type="bar"
                group="k8s"
              />
            </div>
            <div className="mt-3 grid grid-cols-2 gap-3 md:grid-cols-4">
              <MetricStat title="Cluster pods" query="sum(k8s_cluster_pods)" unit="count" color={SEMANTIC.info} />
              <MetricStat title="Ready nodes" query="sum(k8s_cluster_nodes_ready)" unit="count" color={SEMANTIC.ok} />
              <MetricStat title="Failed jobs" query="sum(k8s_cluster_jobs_failed)" unit="count" color={SEMANTIC.crit} />
              <MetricStat title="Deployments" query="sum(k8s_cluster_deployments)" unit="count" color={SEMANTIC.info} />
            </div>
          </DashboardRow>

          <Tabs
            className="mt-6"
            value={tab}
            onChange={setTab}
            tabs={[
              { id: "pods", label: "Pods", count: podList.length, icon: Boxes },
              { id: "workloads", label: "Workloads", count: wl.length, icon: Layers },
              { id: "nodes", label: "Nodes", count: nodeList.length, icon: Server },
              { id: "namespaces", label: "Namespaces", count: namespaces.data?.total, icon: ListTree },
              { id: "clusters", label: "Clusters", count: clusters.data?.total, icon: Network },
              { id: "explorer", label: "Explorer & YAML", icon: FileCode2 },
              { id: "configmaps", label: "ConfigMaps", icon: KeyRound },
              { id: "events", label: "Events", icon: Zap },
              { id: "logs", label: "Container logs", icon: ScrollText },
            ]}
          />
          <div className="mt-4">
            {tab === "pods" && (
              <>
                {pods.error && <ErrorBox error={pods.error} />}
                <DataTable
                  data={podList}
                  columns={columns.k8sPod}
                  searchPlaceholder="Filter pods… (click a pod for its logs)"
                  onRowClick={(r) => {
                    setPod(r.attributes?.["k8s.pod.name"] ?? "");
                    setTab("logs");
                  }}
                />
              </>
            )}
            {tab === "workloads" && <DataTable data={wl} columns={columns.k8sWorkload} searchPlaceholder="Filter workloads…" />}
            {tab === "nodes" && <DataTable data={nodeList} columns={columns.k8sNode} />}
            {tab === "namespaces" && <DataTable data={namespaces.data?.items ?? []} columns={columns.k8sNamespace} />}
            {tab === "clusters" && <DataTable data={clusters.data?.items ?? []} columns={columns.k8sCluster} />}
            {tab === "explorer" && <K8sExplorer initialKind="deployment" />}
            {tab === "configmaps" && <K8sExplorer key="cm" initialKind="configmap" />}
            {tab === "events" && <LogViewer filter={{ source: "kubernetes_events", namespace: ns || undefined }} />}
            {tab === "logs" && (
              <div className="space-y-2">
                <Input placeholder="Pod name" value={pod} onChange={(e) => setPod(e.target.value)} className="h-8 max-w-xs text-xs" />
                <LogViewer filter={{ source: "kubernetes", namespace: ns || undefined, pod: pod || undefined }} />
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
