"use client";

import { useState } from "react";
import { Filter, RotateCcw, ScrollText } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { LogViewer, type LogFilter } from "@/components/infrastructure/log-viewer";
import { Button, Input, Select, Tabs } from "@/components/ui";
import { LogMetrics, LogPatterns } from "./log-intelligence";
import type { Page, Resource, Server } from "@/types/api";

const SOURCES = [
  { id: "", label: "All sources" },
  { id: "docker", label: "Docker containers" },
  { id: "kubernetes", label: "Kubernetes pods" },
  { id: "kubernetes_events", label: "Kubernetes events" },
  { id: "journald", label: "journald" },
  { id: "file", label: "Log files" },
];

export function LogsExplorer() {
  const [f, setF] = useState<LogFilter>({});
  const [key, setKey] = useState(0);
  const [tab, setTab] = useState<"logs" | "patterns" | "metrics">("logs");
  const [search, setSearch] = useState<string>();
  const servers = useApi<Page<Server>>("/servers", { limit: 500 });
  const containers = useApi<Page<Resource>>("/docker/containers", { limit: 2000 }, { retry: false });
  const set = (k: keyof LogFilter) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF((x) => ({ ...x, [k]: e.target.value || undefined }));
  const active = Object.values(f).filter(Boolean).length;
  const containerNames = Array.from(new Set((containers.data?.items ?? []).map((c) => c.name))).sort();

  return (
    <div>
      <PageHeader icon={ScrollText} title="Logs explorer" description="Search container, Kubernetes, journald and file logs across the fleet — tenant-isolated per organization in Loki." />
      <div className="panel mb-4 p-3">
        <div className="mb-2 flex items-center gap-2 text-xs font-medium text-muted-foreground">
          <Filter className="h-3.5 w-3.5" /> Filters {active > 0 && <span className="rounded-full bg-primary/15 px-1.5 text-primary">{active}</span>}
          {active > 0 && (
            <Button
              variant="ghost"
              size="xs"
              className="ml-auto"
              onClick={() => {
                setF({});
                setKey((k) => k + 1);
              }}
            >
              <RotateCcw className="h-3 w-3" /> Reset
            </Button>
          )}
        </div>
        <div key={key} className="grid gap-2 sm:grid-cols-3 lg:grid-cols-6">
          <Select onChange={set("server")} aria-label="Server" defaultValue="">
            <option value="">All servers</option>
            {(servers.data?.items ?? []).map((s) => (
              <option key={s.id} value={s.hostname}>
                {s.name}
              </option>
            ))}
          </Select>
          <Select onChange={set("source")} aria-label="Source" defaultValue="">
            {SOURCES.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </Select>
          <Input placeholder="Container" list="log-containers" onChange={set("container")} className="h-9" />
          <datalist id="log-containers">
            {containerNames.map((n) => (
              <option key={n} value={n} />
            ))}
          </datalist>
          <Input placeholder="Namespace" onChange={set("namespace")} />
          <Input placeholder="Pod" onChange={set("pod")} />
          <Input placeholder="Service / unit" onChange={set("service")} />
        </div>
      </div>
      <Tabs
        className="mb-3"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "logs", label: "Logs" },
          { id: "patterns", label: "Patterns" },
          { id: "metrics", label: "Log metrics" },
        ]}
      />
      {tab === "logs" && <LogViewer key={search ?? ""} filter={f} height={620} initialSearch={search} />}
      {tab === "patterns" && (
        <LogPatterns
          filter={f}
          onSearch={(s) => {
            setSearch(s);
            setTab("logs");
          }}
        />
      )}
      {tab === "metrics" && <LogMetrics />}
    </div>
  );
}
