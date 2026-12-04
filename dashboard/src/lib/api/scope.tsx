"use client";

// Tenant scope (organization / project) selected in the header. Every API
// query is parameterised with it; the Platform API enforces authorization.

import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api/client";
import type { Project, WhoAmI } from "@/types/api";

interface ScopeState {
  me?: WhoAmI;
  org?: string;
  project?: string;
  projects: Project[];
  setOrg: (id: string) => void;
  setProject: (id: string | undefined) => void;
  params: { org?: string; project?: string };
}

const ScopeContext = createContext<ScopeState | null>(null);
const KEY = "observepilot.scope";

export function ScopeProvider({ children }: { children: React.ReactNode }) {
  const [org, setOrg] = useState<string>();
  const [project, setProject] = useState<string>();
  const me = useQuery({ queryKey: ["me"], queryFn: () => api<WhoAmI>("/me") });

  useEffect(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(KEY) ?? "{}");
      if (saved.org) setOrg(saved.org);
      if (saved.project) setProject(saved.project);
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    const orgs = me.data?.organizations ?? [];
    if (orgs.length && (!org || !orgs.some((o) => o.organization_id === org))) setOrg(orgs[0].organization_id);
  }, [me.data, org]);

  useEffect(() => {
    try {
      localStorage.setItem(KEY, JSON.stringify({ org, project }));
    } catch {
      /* ignore */
    }
  }, [org, project]);

  const projects = useQuery({
    queryKey: ["projects", org],
    queryFn: () => api<Project[]>(`/organizations/${org}/projects`),
    enabled: !!org,
  });

  const value = useMemo<ScopeState>(
    () => ({
      me: me.data,
      org,
      project,
      projects: projects.data ?? [],
      setOrg: (id) => {
        setOrg(id);
        setProject(undefined);
      },
      setProject,
      params: { org, project },
    }),
    [me.data, org, project, projects.data],
  );
  return <ScopeContext.Provider value={value}>{children}</ScopeContext.Provider>;
}

export function useScope(): ScopeState {
  const ctx = useContext(ScopeContext);
  if (!ctx) throw new Error("useScope outside ScopeProvider");
  return ctx;
}
