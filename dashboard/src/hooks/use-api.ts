"use client";

import { useQuery, type UseQueryOptions } from "@tanstack/react-query";
import { api, type Query } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";

/** Scoped GET query: org / project are added automatically. */
export function useApi<T>(
  path: string | null,
  query: Query = {},
  opts: Omit<UseQueryOptions<T>, "queryKey" | "queryFn"> = {},
) {
  const { params } = useScope();
  const q = { ...params, ...query };
  return useQuery<T>({
    queryKey: [path, q],
    queryFn: () => api<T>(path as string, { query: q }),
    enabled: !!path && !!params.org && (opts.enabled ?? true),
    ...opts,
  });
}
