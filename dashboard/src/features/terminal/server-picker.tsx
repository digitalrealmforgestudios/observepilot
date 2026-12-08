"use client";

// Server choosers of the terminal dock: the "+" dropdown in the tab bar and
// the grid shown when no tab is open.

import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, KeyRound, Plus, Search, Settings2, SquareTerminal } from "lucide-react";
import { Input, Skeleton, StatusDot } from "@/components/ui";
import type { TerminalCredential } from "@/lib/api/terminal";
import { cn } from "@/lib/utils";
import type { Server } from "@/types/api";

function useFiltered(servers: Server[], q: string) {
  return useMemo(() => {
    const s = q.trim().toLowerCase();
    const list = s ? servers.filter((x) => `${x.name} ${x.hostname} ${x.os} ${x.platform}`.toLowerCase().includes(s)) : servers;
    return [...list].sort((a, b) => (a.status === b.status ? a.name.localeCompare(b.name) : a.status === "online" ? -1 : b.status === "online" ? 1 : 0));
  }, [servers, q]);
}

/** Dropdown to open a new terminal tab on any server. */
export function ServerPicker({
  servers,
  loading,
  configured,
  onOpen,
  onSettings,
  compact,
  triggerClassName,
}: {
  servers: Server[];
  loading: boolean;
  configured: Map<string, TerminalCredential>;
  onOpen: (s: Server) => void;
  onSettings: (s: Server) => void;
  compact: boolean;
  triggerClassName?: string;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const ref = useRef<HTMLDivElement>(null);
  const list = useFiltered(servers, q);
  const [pos, setPos] = useState<{ left: number; top?: number; bottom?: number }>();

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const toggle = (e: React.MouseEvent<HTMLButtonElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const left = Math.max(4, Math.min(r.left, window.innerWidth - 340));
    // The dock sits at the bottom of the window: open upwards when the space
    // below the button is short.
    setPos(window.innerHeight - r.bottom < 380 ? { left, bottom: window.innerHeight - r.top + 4 } : { left, top: r.bottom + 4 });
    setQ("");
    setOpen((o) => !o);
  };

  return (
    <div ref={ref} className="flex shrink-0 items-center">
      <button onClick={toggle} className={cn("mx-1 flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium", triggerClassName ?? "text-muted-foreground hover:bg-muted hover:text-foreground")} aria-haspopup="listbox" aria-expanded={open}>
        <Plus className="h-3.5 w-3.5" />
        {!compact && "Open terminal"}
        <ChevronDown className="h-3 w-3" />
      </button>
      {open && pos && (
        <div className="panel fixed z-[70] w-[330px] p-1 shadow-2xl" style={pos} role="listbox">
          <div className="relative p-1">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input autoFocus value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search servers…" className="h-8 pl-8 text-xs" />
          </div>
          <div className="max-h-[50vh] overflow-y-auto py-1">
            {loading && <Skeleton className="m-1 h-16" />}
            {!loading && list.length === 0 && <div className="px-3 py-4 text-center text-xs text-muted-foreground">No servers</div>}
            {list.map((s) => {
              const c = configured.get(s.id);
              return (
                <div key={s.id} className="group flex items-center gap-1 rounded hover:bg-muted">
                  <button
                    onClick={() => {
                      setOpen(false);
                      onOpen(s);
                    }}
                    className="flex min-w-0 flex-1 items-center gap-2.5 px-2.5 py-1.5 text-left"
                  >
                    <StatusDot tone={s.status === "online" ? "success" : s.status === "offline" ? "danger" : "neutral"} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-xs font-medium">{s.name}</span>
                      <span className="block truncate font-mono text-[10px] text-muted-foreground">{c ? `${c.username}@${c.host}${c.port !== 22 ? `:${c.port}` : ""}` : "SSH login not configured"}</span>
                    </span>
                    {!c && <KeyRound className="h-3.5 w-3.5 text-warning" />}
                  </button>
                  <button
                    onClick={() => {
                      setOpen(false);
                      onSettings(s);
                    }}
                    className="mr-1 rounded p-1 text-muted-foreground opacity-0 hover:bg-panel hover:text-foreground group-hover:opacity-100"
                    title="SSH login settings"
                    aria-label={`SSH login settings for ${s.name}`}
                  >
                    <Settings2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

/** Shown when no tab is open: pick a server. */
export function ServerGrid({
  servers,
  loading,
  configured,
  onOpen,
  onSettings,
}: {
  servers: Server[];
  loading: boolean;
  configured: Map<string, TerminalCredential>;
  onOpen: (s: Server) => void;
  onSettings: (s: Server) => void;
}) {
  const [q, setQ] = useState("");
  const list = useFiltered(servers, q);
  return (
    <div className="mx-auto max-w-4xl">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-sm font-semibold text-white">Choose a server</h2>
          <p className="text-xs text-white/50">Opens an SSH session in a new tab. Add more tabs from the + menu.</p>
        </div>
        <div className="relative w-64">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-white/40" />
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Search servers…"
            className="h-8 w-full rounded-md border border-white/10 bg-white/5 pl-8 pr-2 text-xs text-white outline-none placeholder:text-white/40 focus:border-[#5794F2]/60"
          />
        </div>
      </div>
      {loading ? (
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div key={i} className="h-16 animate-pulse rounded-lg bg-white/5" />
          ))}
        </div>
      ) : list.length === 0 ? (
        <p className="py-10 text-center text-sm text-white/50">No servers yet — install an agent first.</p>
      ) : (
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {list.map((s) => {
            const c = configured.get(s.id);
            return (
              <div key={s.id} className="group flex items-center rounded-lg border border-white/10 bg-white/[0.03] transition-colors hover:border-[#5794F2]/50 hover:bg-white/[0.06]">
                <button onClick={() => onOpen(s)} className="flex min-w-0 flex-1 items-center gap-3 px-3 py-2.5 text-left">
                  <SquareTerminal className="h-5 w-5 shrink-0 text-[#8AB8FF]" />
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-1.5 text-sm font-medium text-white">
                      <StatusDot tone={s.status === "online" ? "success" : s.status === "offline" ? "danger" : "neutral"} />
                      <span className="truncate">{s.name}</span>
                    </span>
                    <span className="block truncate font-mono text-[11px] text-white/45">{c ? `${c.username}@${c.host}${c.port !== 22 ? `:${c.port}` : ""}` : "Set up SSH login →"}</span>
                  </span>
                </button>
                <button onClick={() => onSettings(s)} className="mr-2 rounded p-1.5 text-white/40 hover:bg-white/10 hover:text-white" title="SSH login settings" aria-label={`SSH login settings for ${s.name}`}>
                  <Settings2 className="h-4 w-4" />
                </button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
