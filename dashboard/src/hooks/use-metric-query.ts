"use client";

import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import type { MetricQueryResult } from "@/types/api";

/** Runs a scoped MetricsQL range query through the Platform API. */
export function useMetricQuery(query: string, rangeSeconds = 3600, opts: { enabled?: boolean; refetchInterval?: number } = {}) {
  const { params } = useScope();
  return useQuery({
    queryKey: ["metric-query", query, rangeSeconds, params],
    queryFn: () => {
      const end = new Date();
      const start = new Date(end.getTime() - rangeSeconds * 1000);
      return api<MetricQueryResult>("/metrics/query", { method: "POST", query: params, body: { query, start: start.toISOString(), end: end.toISOString() } });
    },
    enabled: !!params.org && !!query && (opts.enabled ?? true),
    refetchInterval: opts.refetchInterval,
    retry: false,
  });
}
