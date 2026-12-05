"use client";

import { useMemo, useState } from "react";
import { Box, Code2, FileText, Filter, Layers, RotateCcw, ScrollText, Settings2, ShipWheel, X } from "lucide-react";
import { LogViewer, type LogFilter } from "@/components/infrastructure/log-viewer";
import { Button, Input, Segmented, Select } from "@/components/ui";
import type { Resource, Server } from "@/types/api";

type Source = "" | "docker" | "kubernetes" | "journald" | "file";

const SOURCES: { id: Source; label: React.ReactNode }[] = [
  { id: "", label: "All sources" },
  {
    id: "docker",
    label: (
      <span className="flex items-center gap-1">
        <Box className="h-3 w-3" /> Docker
      </span>
    ),
  },
  {
    id: "kubernetes",
    label: (
      <span className="flex items-center gap-1">
        <ShipWheel className="h-3 w-3" /> Kubernetes
      </span>
    ),
  },
  {
    id: "journald",
    label: (
      <span className="flex items-center gap-1">
        <Settings2 className="h-3 w-3" /> journald
      </span>
    ),
  },
  {
    id: "file",
    label: (
      <span className="flex items-center gap-1">
        <FileText className="h-3 w-3" /> Files
      </span>
    ),
  },
];

/** Logs of one server with filters for every log source on it. */
export function ServerLogs({ server, resources }: { server: Server; resources: Resource[] }) {
  const [source, setSource] = useState<Source>("");
  const [container, setContainer] = useState("");
  const [namespace, setNamespace] = useState("");
  const [pod, setPod] = useState("");
  const [service, setService] = useState("");
  const [advanced, setAdvanced] = useState(false);
  const [draft, setDraft] = useState(`{host_name="${server.hostname}"}`);
  const [raw, setRaw] = useState("");

  const opts = useMemo(() => {
    const containers = resources.filter((r) => r.type === "container" && r.state !== "removed").map((r) => r.name);
    const pods = resources.filter((r) => r.type === "k8s_pod");
    const namespaces = Array.from(new Set(pods.map((p) => p.attributes?.["k8s.namespace.name"] ?? "").filter(Boolean)));
    const services = resources.filter((r) => r.type === "system_service").map((r) => r.name);
    return { containers: Array.from(new Set(containers)).sort(), pods, namespaces: namespaces.sort(), services: services.sort() };
  }, [resources]);
  const podNames = opts.pods.filter((p) => !namespace || p.attributes?.["k8s.namespace.name"] === namespace).map((p) => p.attributes?.["k8s.pod.name"] ?? p.name);

  const filter: LogFilter = advanced && raw
    ? { query: raw }
    : {
        server: server.hostname,
        source: source || undefined,
        container: container || undefined,
        namespace: namespace || undefined,
        pod: pod || undefined,
        service: service || undefined,
      };

  const reset = () => {
    setSource("");
    setContainer("");
    setNamespace("");
    setPod("");
    setService("");
    setRaw("");
  };
  const apply = (patch: Partial<LogFilter>) => {
    if (patch.container !== undefined) {
      setSource("docker");
      setContainer(patch.container);
    }
    if (patch.pod !== undefined) {
      setSource("kubernetes");
      setNamespace(patch.namespace ?? "");
      setPod(patch.pod);
    }
    if (patch.service !== undefined) setService(patch.service);
    if (patch.source !== undefined) setSource((patch.source as Source) || "");
  };
  const chips: [string, string, () => void][] = (
    [
      ["source", source, () => setSource("")],
      ["container", container, () => setContainer("")],
      ["namespace", namespace, () => setNamespace("")],
      ["pod", pod, () => setPod("")],
      ["service", service, () => setService("")],
    ] as [string, string, () => void][]
  ).filter(([, v]) => v);

  return (
    <div className="space-y-3">
      <div className="panel p-3">
        <div className="mb-2.5 flex flex-wrap items-center gap-2">
          <Filter className="h-3.5 w-3.5 text-muted-foreground" />
          <span className="text-xs font-medium">Log source</span>
          <Segmented
            value={source}
            onChange={(v) => {
              setSource(v);
              if (v !== "docker") setContainer("");
              if (v !== "kubernetes") {
                setNamespace("");
                setPod("");
              }
            }}
            options={SOURCES}
            size="xs"
          />
          <div className="ml-auto flex items-center gap-1.5">
            {(chips.length > 0 || raw) && (
              <Button variant="ghost" size="xs" onClick={reset}>
                <RotateCcw className="h-3 w-3" /> Reset
              </Button>
            )}
            <Button variant={advanced ? "subtle" : "ghost"} size="xs" onClick={() => setAdvanced((a) => !a)}>
              <Code2 className="h-3 w-3" /> LogQL
            </Button>
          </div>
        </div>

        {advanced ? (
          <div className="flex gap-2">
            <Input
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && setRaw(draft.trim())}
              className="font-mono text-xs"
              placeholder='{host_name="web-01", container_name="api"} |= "error"'
              spellCheck={false}
            />
            <Button size="sm" onClick={() => setRaw(draft.trim())}>
              Run
            </Button>
            {raw && (
              <Button size="sm" variant="ghost" onClick={() => setRaw("")}>
                Clear
              </Button>
            )}
          </div>
        ) : (
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <LabeledSelect icon={Box} label="Container" value={container} onChange={(v) => { setContainer(v); if (v) setSource("docker"); }} options={opts.containers} disabled={source !== "" && source !== "docker"} empty="No containers on this server" />
            <LabeledSelect icon={Layers} label="Namespace" value={namespace} onChange={(v) => { setNamespace(v); setPod(""); if (v) setSource("kubernetes"); }} options={opts.namespaces} disabled={source !== "" && source !== "kubernetes"} empty="No Kubernetes pods" />
            <LabeledSelect icon={ShipWheel} label="Pod" value={pod} onChange={(v) => { setPod(v); if (v) setSource("kubernetes"); }} options={podNames} disabled={source !== "" && source !== "kubernetes"} empty="No pods" />
            <LabeledSelect icon={Settings2} label="Service / unit" value={service} onChange={setService} options={opts.services} empty="No services" />
          </div>
        )}

        {!advanced && chips.length > 0 && (
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            {chips.map(([k, v, clear]) => (
              <span key={k} className="inline-flex items-center gap-1 rounded-md border border-primary/30 bg-primary/10 px-1.5 py-0.5 text-[11px] text-primary">
                {k}: <span className="font-mono">{v}</span>
                <button onClick={clear} aria-label={`Remove ${k} filter`} className="hover:text-foreground">
                  <X className="h-3 w-3" />
                </button>
              </span>
            ))}
          </div>
        )}
      </div>
      <LogViewer filter={filter} height={600} onFilter={advanced ? undefined : apply} />
      <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
        <ScrollText className="h-3 w-3" /> Docker logs need the <code className="font-mono">docker</code> capability profile; journald and file logs need <code className="font-mono">logs</code>. Unsupported log drivers are reported on the Agent tab.
      </p>
    </div>
  );
}

function LabeledSelect({
  icon: Icon,
  label,
  value,
  onChange,
  options,
  disabled,
  empty,
}: {
  icon: React.ComponentType<{ className?: string }>;
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: string[];
  disabled?: boolean;
  empty: string;
}) {
  return (
    <label className="block">
      <span className="mb-1 flex items-center gap-1 text-[11px] text-muted-foreground">
        <Icon className="h-3 w-3" /> {label}
      </span>
      <Select value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled || options.length === 0} className="h-8 w-full text-xs">
        <option value="">{options.length ? `All (${options.length})` : empty}</option>
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </Select>
    </label>
  );
}
