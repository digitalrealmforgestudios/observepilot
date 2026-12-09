"use client";

// Grafana-style template variable bar: Cluster (single), Node and Namespace
// (multi-select, empty = All). Every panel and table on the page follows it.

import { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, Server as ServerIcon, ShipWheel, SquareStack, X } from "lucide-react";
import { Badge, Input, StatusDot } from "@/components/ui";
import { cn } from "@/lib/utils";
import { useK8s } from "./context";

export function VariableBar() {
  const { vars, setVars, options, access } = useK8s();
  const reset = vars.cluster || vars.nodes.length || vars.namespaces.length;
  return (
    <div className="panel mb-4 flex flex-wrap items-center gap-2 px-3 py-2">
      <VarSelect
        label="Cluster"
        icon={ShipWheel}
        options={options.clusters}
        value={vars.cluster ? [vars.cluster] : []}
        single
        onChange={(v) => setVars({ cluster: v[0] ?? "", nodes: [], namespaces: [] })}
      />
      <VarSelect label="Node" icon={ServerIcon} options={options.nodes} value={vars.nodes} onChange={(nodes) => setVars({ nodes })} />
      <VarSelect label="Namespace" icon={SquareStack} options={options.namespaces} value={vars.namespaces} onChange={(namespaces) => setVars({ namespaces })} />
      {reset ? (
        <button onClick={() => setVars({ cluster: "", nodes: [], namespaces: [] })} className="flex items-center gap-1 rounded px-1.5 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground">
          <X className="h-3.5 w-3.5" /> Reset
        </button>
      ) : null}
      <div className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
        {access.agent ? (
          <>
            <StatusDot tone="success" pulse />
            <span>
              via <span className="font-medium text-foreground">{access.agent.hostname}</span>
              {access.agent.mode ? ` (${access.agent.mode})` : ""}
            </span>
            <Badge tone={access.writable ? "warning" : "neutral"}>{access.writable ? "read / write" : "read-only"}</Badge>
          </>
        ) : access.loading ? null : (
          <>
            <StatusDot tone="danger" />
            <span>no Kubernetes-connected agent online</span>
          </>
        )}
      </div>
    </div>
  );
}

function VarSelect({
  label,
  icon: Icon,
  options,
  value,
  onChange,
  single,
}: {
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  options: string[];
  value: string[];
  onChange: (v: string[]) => void;
  single?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", onDoc);
    return () => document.removeEventListener("mousedown", onDoc);
  }, [open]);
  const shown = options.filter((o) => o.toLowerCase().includes(q.toLowerCase()));
  const text = value.length === 0 ? "All" : value.length === 1 ? value[0] : `${value[0]} +${value.length - 1}`;
  const toggle = (o: string) => {
    if (single) {
      onChange(value[0] === o ? [] : [o]);
      setOpen(false);
      return;
    }
    onChange(value.includes(o) ? value.filter((x) => x !== o) : [...value, o]);
  };
  return (
    <div ref={ref} className="relative">
      <button
        onClick={() => setOpen((o) => !o)}
        className={cn("flex h-8 items-center overflow-hidden rounded-md border border-border text-xs hover:border-border-strong", open && "border-primary/60")}
      >
        <span className="flex h-full items-center gap-1.5 border-r border-border bg-panel-2 px-2 font-medium text-muted-foreground">
          <Icon className="h-3.5 w-3.5" /> {label}
        </span>
        <span className={cn("max-w-[180px] truncate px-2", value.length ? "text-foreground" : "text-muted-foreground")}>{text}</span>
        <ChevronDown className="mr-1.5 h-3.5 w-3.5 text-muted-foreground" />
      </button>
      {open && (
        <div className="panel absolute left-0 top-9 z-30 w-64 p-1.5 shadow-xl">
          <Input autoFocus value={q} onChange={(e) => setQ(e.target.value)} placeholder={`Search ${label.toLowerCase()}…`} className="mb-1 h-7 text-xs" />
          <div className="max-h-72 overflow-y-auto">
            <Option active={value.length === 0} onClick={() => (onChange([]), single && setOpen(false))}>
              All
            </Option>
            {shown.map((o) => (
              <Option key={o} active={value.includes(o)} onClick={() => toggle(o)}>
                {o}
              </Option>
            ))}
            {!shown.length && <div className="px-2 py-3 text-center text-xs text-muted-foreground">No values</div>}
          </div>
        </div>
      )}
    </div>
  );
}

function Option({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button onClick={onClick} className={cn("flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-xs hover:bg-muted", active && "text-primary")}>
      <span className={cn("flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-sm border", active ? "border-primary bg-primary/15" : "border-border")}>{active && <Check className="h-3 w-3" />}</span>
      <span className="truncate">{children}</span>
    </button>
  );
}
