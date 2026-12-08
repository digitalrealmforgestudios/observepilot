"use client";

// APM API hooks. Every request goes through the Platform API; the browser
// never talks to Tempo or VictoriaMetrics.

import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import { windowFor } from "@/features/apm/utils";
import type { APMDependency, APMEndpoints, APMException, APMOperation, APMService, APMSettings, ServiceMap, Trace, TraceSearchRequest, TraceSearchResult } from "@/types/apm";
import type { LogEntry, MetricSeries } from "@/types/api";

/** The global time range as start/end query parameters (re-evaluated per fetch). */
function useWindowQuery() {
  const time = useTimeRange();
  return { since: `${time.rangeSeconds}s`, refetchInterval: time.refreshMs || (false as const), rangeSeconds: time.rangeSeconds };
}

export function useAPMServices(env?: string) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-services", params, w.since, env ?? ""],
    queryFn: () => api<APMService[]>("/apm/services", { query: { ...params, since: w.since, env } }),
    enabled: !!params.org,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useServiceSeries(service: string, opts: { operation?: string; entry?: boolean } = {}) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-series", params, service, opts.operation ?? "", opts.entry ?? true, w.since],
    queryFn: () =>
      api<Record<string, MetricSeries[]>>(`/apm/services/${encodeURIComponent(service)}/series`, {
        query: { ...params, since: w.since, operation: opts.operation, entry: opts.entry === false ? "false" : undefined },
      }),
    enabled: !!params.org && !!service,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useOperations(service: string, entry = true) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-ops", params, service, entry, w.since],
    queryFn: () => api<APMOperation[]>(`/apm/services/${encodeURIComponent(service)}/operations`, { query: { ...params, since: w.since, entry: entry ? undefined : "false" } }),
    enabled: !!params.org && !!service,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useDependencies(service: string) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-deps", params, service, w.since],
    queryFn: () => api<APMDependency[]>(`/apm/services/${encodeURIComponent(service)}/dependencies`, { query: { ...params, since: w.since } }),
    enabled: !!params.org && !!service,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useServiceMap(env?: string) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-map", params, w.since, env ?? ""],
    queryFn: () => api<ServiceMap>("/apm/service-map", { query: { ...params, since: w.since, env } }),
    enabled: !!params.org,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useExceptions(service?: string) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-exceptions", params, service ?? "", w.since],
    queryFn: () => api<APMException[]>("/apm/exceptions", { query: { ...params, since: w.since, service } }),
    enabled: !!params.org,
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useTraceSearch(req: TraceSearchRequest, opts: { enabled?: boolean; rangeSeconds?: number } = {}) {
  const { params } = useScope();
  const w = useWindowQuery();
  const range = opts.rangeSeconds ?? w.rangeSeconds;
  return useQuery({
    queryKey: ["apm-traces", params, req, range],
    queryFn: () => api<TraceSearchResult>("/apm/traces/search", { method: "POST", query: params, body: { ...windowFor(range), ...req } }),
    enabled: !!params.org && (opts.enabled ?? true),
    refetchInterval: w.refetchInterval,
    placeholderData: (p) => p,
    retry: false,
  });
}

export function useTrace(id: string) {
  const { params } = useScope();
  return useQuery({
    queryKey: ["apm-trace", params, id],
    queryFn: () => api<Trace>(`/apm/traces/${encodeURIComponent(id)}`, { query: params }),
    enabled: !!params.org && !!id,
    staleTime: 60_000,
    retry: false,
  });
}

export function useTraceLogs(trace?: Trace) {
  const { params } = useScope();
  return useQuery({
    queryKey: ["apm-trace-logs", params, trace?.trace_id],
    queryFn: () => {
      const start = new Date(trace!.start);
      const end = new Date(start.getTime() + trace!.duration_ns / 1e6);
      return api<LogEntry[]>(`/apm/traces/${trace!.trace_id}/logs`, { query: { ...params, start: start.toISOString(), end: end.toISOString() } });
    },
    enabled: !!params.org && !!trace,
    staleTime: 60_000,
    retry: false,
  });
}

export function useTraceAttributes(scope: "span" | "resource" | "intrinsic" | "" = "") {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-attrs", params, scope, w.since],
    queryFn: () => api<string[]>("/apm/attributes", { query: { ...params, scope, since: w.since } }),
    enabled: !!params.org,
    staleTime: 60_000,
    retry: false,
  });
}

export function useAttributeValues(attr: string) {
  const { params } = useScope();
  const w = useWindowQuery();
  return useQuery({
    queryKey: ["apm-attr-values", params, attr, w.since],
    queryFn: () => api<string[]>("/apm/attributes/values", { query: { ...params, attr, since: w.since } }),
    enabled: !!params.org && !!attr,
    staleTime: 60_000,
    retry: false,
  });
}

export function useAPMSettings() {
  const { params } = useScope();
  return useQuery({ queryKey: ["apm-settings", params], queryFn: () => api<APMSettings>("/apm/settings", { query: params }), enabled: !!params.org, retry: false });
}

export function useAPMEndpoints() {
  return useQuery({ queryKey: ["apm-endpoints"], queryFn: () => api<APMEndpoints>("/apm/endpoints"), staleTime: 300_000, retry: false });
}
