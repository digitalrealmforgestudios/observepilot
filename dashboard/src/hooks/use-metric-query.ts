"use client";

import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { useTimeRange } from "@/lib/ui-state";
import type { MetricQueryResult } from "@/types/api";

/**
 * Runs a scoped MetricsQL range query through the Platform API. The time
 * range and auto-refresh follow the global time picker unless overridden.
 */
export function useMetricQuery(
  query: string,
  rangeSeconds?: number,
  opts: { enabled?: boolean; refetchInterval?: number | false; step?: string } = {},
) {
  const { params } = useScope();
  const time = useTimeRange();
  const range = rangeSeconds ?? time.rangeSeconds;
  return useQuery({
    queryKey: ["metric-query", query, range, opts.step ?? "", params],
    queryFn: () => {
      const end = new Date();
      const start = new Date(end.getTime() - range * 1000);
      return api<MetricQueryResult>("/metrics/query", {
        method: "POST",
        query: params,
        body: { query, start: start.toISOString(), end: end.toISOString(), ...(opts.step ? { step: opts.step } : {}) },
      });
    },
    enabled: !!params.org && !!query && (opts.enabled ?? true),
    refetchInterval: opts.refetchInterval ?? (time.refreshMs || false),
    placeholderData: (prev) => prev,
    retry: false,
  });
}
