"use client";

// Shared state of the Kubernetes page: Grafana-style template variables
// (cluster / node / namespace) and the agent that serves Kubernetes tasks
// (any agent connected to the Kubernetes API — a host agent with the
// kubernetes profile or a cluster collector).

import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { useApi } from "@/hooks/use-api";
import { useCanOperate, useClusterTask } from "@/lib/api/tasks";
import type { AgentActions, ClusterCollector, Page, Resource } from "@/types/api";

export interface K8sVars {
  /** Selected cluster name ("" = all). */
  cluster: string;
  /** Selected nodes (empty = all). */
  nodes: string[];
  /** Selected namespaces (empty = all). */
  namespaces: string[];
}

export interface K8sAccess {
  collectors: ClusterCollector[];
  online: ClusterCollector[];
  /** Agent serving Kubernetes tasks for the current cluster selection. */
  agent?: ClusterCollector;
  /** Pass to useClusterTask / useClusterAction. */
  agentId?: string;
  cluster?: string;
  loading: boolean;
  error: unknown;
  actions?: AgentActions;
  canOperate: boolean;
  /** Write actions possible: admin/owner role and actions enabled on the agent. */
  writable: boolean;
  /** Secrets reachable on the agent (local opt-in "kubernetes-secrets"). */
  secrets: boolean;
  /** Can reveal Secret values: admin/owner role and Secrets enabled on the agent. */
  canRevealSecrets: boolean;
  setAgentOverride: (id?: string) => void;
}

interface Ctx {
  vars: K8sVars;
  setVars: (patch: Partial<K8sVars>) => void;
  options: { clusters: string[]; nodes: string[]; namespaces: string[] };
  inventory: { clusters: Resource[]; nodes: Resource[]; namespaces: Resource[]; loading: boolean };
  access: K8sAccess;
}

const K8sCtx = createContext<Ctx | null>(null);
const STORAGE_KEY = "observepilot.k8s.vars";

export const attr = (r: Resource, k: string) => r.attributes?.[k] ?? "";
export const clusterOf = (r: Resource) => attr(r, "k8s.cluster.name");

/** Applies the variables to an inventory resource (client-side filter). */
export function matchesVars(r: Resource, v: K8sVars, dims: ("cluster" | "node" | "namespace")[] = ["cluster", "node", "namespace"]): boolean {
  if (dims.includes("cluster") && v.cluster && clusterOf(r) && clusterOf(r) !== v.cluster) return false;
  if (dims.includes("node") && v.nodes.length) {
    const n = attr(r, "k8s.node.name");
    if (n && !v.nodes.includes(n)) return false;
  }
  if (dims.includes("namespace") && v.namespaces.length) {
    const ns = attr(r, "k8s.namespace.name");
    if (ns && !v.namespaces.includes(ns)) return false;
  }
  return true;
}

export function K8sProvider({ children, initial }: { children: React.ReactNode; initial?: Partial<K8sVars> }) {
  const [vars, setVarsState] = useState<K8sVars>({ cluster: "", nodes: [], namespaces: [], ...initial });
  useEffect(() => {
    if (initial) return;
    try {
      const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null") as K8sVars | null;
      if (saved && typeof saved.cluster === "string") setVarsState({ cluster: saved.cluster, nodes: saved.nodes ?? [], namespaces: saved.namespaces ?? [] });
    } catch {
      /* ignore */
    }
  }, [initial]);
  const setVars = (patch: Partial<K8sVars>) =>
    setVarsState((v) => {
      const next = { ...v, ...patch };
      if (!initial) {
        try {
          localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
        } catch {
          /* ignore */
        }
      }
      return next;
    });

  const clustersQ = useApi<Page<Resource>>("/kubernetes/clusters", { limit: 100 });
  const nodesQ = useApi<Page<Resource>>("/kubernetes/nodes", { limit: 5000 });
  const nsQ = useApi<Page<Resource>>("/kubernetes/namespaces", { limit: 5000 });
  const clusters = clustersQ.data?.items ?? [];
  const nodes = nodesQ.data?.items ?? [];
  const namespaces = nsQ.data?.items ?? [];

  const options = useMemo(() => {
    const uniq = (a: string[]) => Array.from(new Set(a.filter(Boolean))).sort((x, y) => x.localeCompare(y, undefined, { numeric: true }));
    const inCluster = (r: Resource) => !vars.cluster || !clusterOf(r) || clusterOf(r) === vars.cluster;
    return {
      clusters: uniq(clusters.map((c) => clusterOf(c) || c.name)),
      nodes: uniq(nodes.filter(inCluster).map((n) => attr(n, "k8s.node.name") || n.name)),
      namespaces: uniq(namespaces.filter(inCluster).map((n) => n.name)),
    };
  }, [clusters, nodes, namespaces, vars.cluster]);

  const access = useAccess(vars.cluster);

  const value: Ctx = {
    vars,
    setVars,
    options,
    inventory: { clusters, nodes, namespaces, loading: clustersQ.isLoading || nodesQ.isLoading || nsQ.isLoading },
    access,
  };
  return <K8sCtx.Provider value={value}>{children}</K8sCtx.Provider>;
}

export function useK8s(): Ctx {
  const c = useContext(K8sCtx);
  if (!c) throw new Error("useK8s outside K8sProvider");
  return c;
}

function useAccess(cluster: string): K8sAccess {
  const collectors = useApi<ClusterCollector[]>("/kubernetes/collectors", {}, { retry: false, refetchInterval: 30_000 });
  const [override, setAgentOverride] = useState<string>();
  const canOperate = useCanOperate();
  const all = collectors.data ?? [];
  const online = all.filter((c) => c.status === "online");
  const candidates = cluster ? online.filter((c) => !c.cluster_name || c.cluster_name === cluster || c.cluster_uid === cluster) : online;
  // Prefer an agent with write actions enabled, so the same agent serves reads and writes.
  const agent = online.find((c) => c.agent_id === override) ?? candidates.find((c) => c.actions) ?? candidates[0] ?? (cluster ? undefined : online[0]);
  const acts = useClusterTask<AgentActions>("agent.actions", {}, { enabled: !!agent, agentId: agent?.agent_id, staleTime: 60_000 });
  const allows = (g: string) => !!acts.data?.enabled && (acts.data.allowed.includes(g) || acts.data.allowed.includes("*"));
  const allowed = acts.data ? allows("kubernetes") : !!agent?.actions;
  const secrets = acts.data ? allows("kubernetes-secrets") : !!agent?.secrets;
  return {
    collectors: all,
    online,
    agent,
    agentId: agent?.agent_id,
    cluster: cluster || undefined,
    loading: collectors.isLoading,
    error: collectors.error,
    actions: acts.data,
    canOperate,
    writable: canOperate && allowed,
    secrets,
    canRevealSecrets: canOperate && secrets,
    setAgentOverride,
  };
}

// ── PromQL selector helpers ─────────────────────────────────────────────

export type Dim = "cluster" | "node" | "namespace";
const LABEL: Record<Dim, string> = { cluster: "k8s_cluster_name", node: "k8s_node_name", namespace: "k8s_namespace_name" };

const reEscape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const esc = (s: string) => s.replace(/\\/g, "\\\\").replace(/"/g, '\\"');

function matcher(label: string, values: string[]): string | undefined {
  const vs = values.filter(Boolean);
  if (!vs.length) return undefined;
  if (vs.length === 1) return `${label}="${esc(vs[0])}"`;
  return `${label}=~"${esc(vs.map(reEscape).join("|"))}"`;
}

/** Label matchers (without braces) for the variables on the given dimensions. */
export function matchers(v: K8sVars, dims: Dim[], extra: string[] = []): string[] {
  const out: string[] = [];
  for (const d of dims) {
    const m = matcher(LABEL[d], d === "cluster" ? (v.cluster ? [v.cluster] : []) : d === "node" ? v.nodes : v.namespaces);
    if (m) out.push(m);
  }
  return [...out, ...extra];
}

/** `{a="x",b=~"y|z"}` (or "" when nothing is selected). */
export function sel(v: K8sVars, dims: Dim[], extra: string[] = []): string {
  const m = matchers(v, dims, extra);
  return m.length ? `{${m.join(",")}}` : "";
}

/** Single namespace when exactly one is selected (for APIs taking one). */
export function singleNamespace(v: K8sVars): string | undefined {
  return v.namespaces.length === 1 ? v.namespaces[0] : undefined;
}
