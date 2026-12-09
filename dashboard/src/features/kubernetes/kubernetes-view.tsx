"use client";

// Kubernetes page: template variables (cluster / node / namespace), a
// Grafana-style dashboard, a Lens-style resource browser with full
// create / edit / delete / scale / evict / drain operations, inventory
// tables, events and logs — all served by one agent connected to the
// Kubernetes API (host agent with the kubernetes profile or a cluster collector).

import { useMemo, useState } from "react";
import { Boxes, FolderTree, LayoutDashboard, Layers, ListTree, Network, ScrollText, Server, ShipWheel, Zap } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { EmptyState, ErrorBox, Input, Skeleton, Tabs } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useTimeRange } from "@/lib/ui-state";
import type { K8sObjectSummary, Page, Resource } from "@/types/api";
import { attr, K8sProvider, matchesVars, singleNamespace, useK8s } from "./context";
import { OverviewDashboard } from "./overview-dashboard";
import { ResourceBrowser } from "./resource-browser";
import { ResourceDetail } from "./resource-detail";
import { VariableBar } from "./variables";

type Tab = "dashboard" | "resources" | "pods" | "workloads" | "nodes" | "namespaces" | "clusters" | "events" | "logs";

export function KubernetesView() {
  return (
    <K8sProvider>
      <KubernetesPage />
    </K8sProvider>
  );
}

const WORKLOAD_KIND: Record<string, string> = { k8s_deployment: "deployment", k8s_statefulset: "statefulset", k8s_daemonset: "daemonset", k8s_job: "job" };

function KubernetesPage() {
  const { vars, inventory, access } = useK8s();
  const { refreshMs } = useTimeRange();
  const refetch = refreshMs || false;
  const [tab, setTab] = useState<Tab>("dashboard");
  const [pod, setPod] = useState("");
  const [detail, setDetail] = useState<{ obj: K8sObjectSummary; tab?: "logs" | "overview" }>();

  const ns = singleNamespace(vars);
  const nsQ = ns ? { "attr.k8s.namespace.name": ns } : {};
  const pods = useApi<Page<Resource>>("/kubernetes/pods", { limit: 5000, ...nsQ }, { refetchInterval: refetch });
  const workloads = useApi<Page<Resource>>("/kubernetes/workloads", { limit: 5000, ...nsQ }, { refetchInterval: refetch });

  const podList = useMemo(() => (pods.data?.items ?? []).filter((p) => matchesVars(p, vars)), [pods.data, vars]);
  const wl = useMemo(() => (workloads.data?.items ?? []).filter((w) => matchesVars(w, vars, ["cluster", "namespace"])), [workloads.data, vars]);
  const nodeList = useMemo(() => inventory.nodes.filter((n) => matchesVars(n, vars, ["cluster"]) && (!vars.nodes.length || vars.nodes.includes(attr(n, "k8s.node.name") || n.name))), [inventory.nodes, vars]);
  const nsList = useMemo(() => inventory.namespaces.filter((n) => matchesVars(n, vars, ["cluster"]) && (!vars.namespaces.length || vars.namespaces.includes(n.name))), [inventory.namespaces, vars]);
  const clusterList = useMemo(() => inventory.clusters.filter((c) => !vars.cluster || (attr(c, "k8s.cluster.name") || c.name) === vars.cluster), [inventory.clusters, vars.cluster]);

  const noCluster = !inventory.loading && inventory.clusters.length === 0;
  const open = (obj: K8sObjectSummary, t?: "logs" | "overview") => (access.agent ? setDetail({ obj, tab: t }) : undefined);

  return (
    <div>
      <PageHeader
        icon={ShipWheel}
        title="Kubernetes"
        description="Cluster, node, namespace and workload observability with full object management — served by one agent connected to the Kubernetes API."
      />
      {noCluster ? (
        <EmptyState title="No Kubernetes cluster reported yet" icon={ShipWheel}>
          Install the agent on a Kubernetes node with the kubernetes profile: add <code className="font-mono text-xs">OBSERVEPILOT_PROFILES=kubernetes</code> to the install-agent.sh command (and{" "}
          <code className="font-mono text-xs">OBSERVEPILOT_K8S_ACTIONS=1</code> to manage objects from here). The installer creates read-only RBAC and a dedicated kubeconfig — no cluster-admin, no
          Secrets. Clusters, nodes, workloads, pods, events, kubelet metrics and container logs then appear automatically. For large multi-node clusters, the DaemonSet + cluster collector in{" "}
          <code className="font-mono text-xs">deployments/kubernetes/agent</code> is an alternative.
        </EmptyState>
      ) : (
        <>
          <VariableBar />
          <Tabs
            value={tab}
            onChange={setTab}
            tabs={[
              { id: "dashboard", label: "Dashboard", icon: LayoutDashboard },
              { id: "resources", label: "Resources", icon: FolderTree },
              { id: "pods", label: "Pods", count: podList.length, icon: Boxes },
              { id: "workloads", label: "Workloads", count: wl.length, icon: Layers },
              { id: "nodes", label: "Nodes", count: nodeList.length, icon: Server },
              { id: "namespaces", label: "Namespaces", count: nsList.length, icon: ListTree },
              { id: "clusters", label: "Clusters", count: clusterList.length, icon: Network },
              { id: "events", label: "Events", icon: Zap },
              { id: "logs", label: "Container logs", icon: ScrollText },
            ]}
          />
          <div className="mt-4">
            {tab === "dashboard" && <OverviewDashboard />}
            {tab === "resources" && <ResourceBrowser />}
            {tab === "pods" && (
              <>
                {pods.error && <ErrorBox error={pods.error} />}
                <DataTable
                  data={podList}
                  columns={columns.k8sPod}
                  searchPlaceholder="Filter pods… (click a pod for logs, YAML and actions)"
                  onRowClick={(r) => {
                    const name = attr(r, "k8s.pod.name") || r.name.split("/").pop() || r.name;
                    const namespace = attr(r, "k8s.namespace.name");
                    if (access.agent) open({ kind: "pod", name, namespace, node: attr(r, "k8s.node.name"), status: attr(r, "k8s.pod.phase") || undefined, owner: attr(r, "k8s.owner") || undefined }, "logs");
                    else {
                      setPod(name);
                      setTab("logs");
                    }
                  }}
                />
              </>
            )}
            {tab === "workloads" && (
              <DataTable
                data={wl}
                columns={columns.k8sWorkload}
                searchPlaceholder="Filter workloads… (click for YAML and actions)"
                onRowClick={(r) => open({ kind: WORKLOAD_KIND[r.type] ?? r.type.replace("k8s_", ""), name: r.name.split("/").pop() ?? r.name, namespace: attr(r, "k8s.namespace.name") })}
              />
            )}
            {tab === "nodes" && <DataTable data={nodeList} columns={columns.k8sNode} onRowClick={(r) => open({ kind: "node", name: attr(r, "k8s.node.name") || r.name })} />}
            {tab === "namespaces" && <DataTable data={nsList} columns={columns.k8sNamespace} onRowClick={(r) => open({ kind: "namespace", name: r.name })} />}
            {tab === "clusters" && <DataTable data={clusterList} columns={columns.k8sCluster} />}
            {tab === "events" && <LogViewer filter={{ source: "kubernetes_events", namespace: ns }} />}
            {tab === "logs" && (
              <div className="space-y-2">
                <Input placeholder="Pod name" value={pod} onChange={(e) => setPod(e.target.value)} className="h-8 max-w-xs text-xs" />
                <LogViewer filter={{ source: "kubernetes", namespace: ns, pod: pod || undefined }} />
              </div>
            )}
          </div>
        </>
      )}
      {inventory.loading && !inventory.clusters.length && <Skeleton className="mt-4 h-40" />}
      {detail && <ResourceDetail obj={detail.obj} initialTab={detail.tab} onClose={() => setDetail(undefined)} />}
    </div>
  );
}
