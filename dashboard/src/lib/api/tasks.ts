"use client";

// On-demand agent tasks: read tasks are queries (cached, refreshable), write
// tasks are mutations. The Platform API routes them over the control stream.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";

export function runServerTask<T>(serverId: string, kind: string, params: unknown, query: Record<string, string | undefined>) {
  return api<T>(`/servers/${serverId}/tasks`, { method: "POST", query, body: { kind, params } });
}

/**
 * Runs a Kubernetes task. agentId selects one agent; otherwise `cluster`
 * (name or UID) picks an online agent connected to that cluster.
 */
export function runClusterTask<T>(kind: string, params: unknown, query: Record<string, string | undefined>, agentId?: string, cluster?: string) {
  return api<T>("/kubernetes/tasks", { method: "POST", query: { ...query, agent_id: agentId, cluster: agentId ? undefined : cluster }, body: { kind, params } });
}

/** Read task on a server's agent. */
export function useServerTask<T>(serverId: string | undefined, kind: string, params: unknown = {}, opts: { enabled?: boolean; refetchInterval?: number | false } = {}) {
  const { params: scope } = useScope();
  return useQuery({
    queryKey: ["task", serverId, kind, params],
    queryFn: () => runServerTask<T>(serverId as string, kind, params, scope),
    enabled: !!serverId && !!scope.org && (opts.enabled ?? true),
    refetchInterval: opts.refetchInterval,
    retry: false,
    staleTime: 15_000,
  });
}

/** Read task on an agent connected to the Kubernetes API. */
export function useClusterTask<T>(
  kind: string,
  params: unknown = {},
  opts: { enabled?: boolean; agentId?: string; cluster?: string; refetchInterval?: number | false; staleTime?: number } = {},
) {
  const { params: scope } = useScope();
  return useQuery({
    queryKey: ["k8s-task", opts.agentId ?? "", opts.cluster ?? "", kind, params],
    queryFn: () => runClusterTask<T>(kind, params, scope, opts.agentId, opts.cluster),
    enabled: !!scope.org && (opts.enabled ?? true),
    refetchInterval: opts.refetchInterval,
    retry: false,
    staleTime: opts.staleTime ?? 15_000,
  });
}

/** Write task on a server; invalidates that server's task queries on success. */
export function useServerAction<T>(serverId: string | undefined) {
  const { params: scope } = useScope();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, params }: { kind: string; params: unknown }) => runServerTask<T>(serverId as string, kind, params, scope),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["task", serverId] }),
  });
}

/** Write task on an agent connected to the Kubernetes API; refreshes Kubernetes views on success. */
export function useClusterAction<T>(agentId?: string, cluster?: string) {
  const { params: scope } = useScope();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, params }: { kind: string; params: unknown }) => runClusterTask<T>(kind, params, scope, agentId, cluster),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["k8s-task"] });
      qc.invalidateQueries({ queryKey: ["/kubernetes/pods"] });
      qc.invalidateQueries({ queryKey: ["/kubernetes/workloads"] });
      qc.invalidateQueries({ queryKey: ["/kubernetes/nodes"] });
    },
  });
}

/** Whether the signed-in user may run write actions (infra:operate = admin / owner). */
export function useCanOperate(): boolean {
  const { me, org } = useScope();
  const role = me?.organizations.find((o) => o.organization_id === org)?.role;
  return role === "admin" || role === "owner";
}
