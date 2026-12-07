"use client";

// Web terminal: multi-tab SSH sessions to monitored servers. Each tab keeps
// its own live session while hidden, so switching tabs is instant.

import "@xterm/xterm/css/xterm.css";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronDown,
  GripHorizontal,
  History,
  KeyRound,
  Maximize2,
  Minimize2,
  Minus,
  Plus,
  RotateCw,
  Search,
  Settings2,
  ShieldAlert,
  SquareTerminal,
  X,
} from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Badge, Button, EmptyState, ErrorBox, Input, Skeleton, StatusDot } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import type { TerminalConfig, TerminalCredential } from "@/lib/api/terminal";
import { cn } from "@/lib/utils";
import type { Page, Server } from "@/types/api";
import { SessionHistory } from "./session-history";
import { SshSettingsDialog } from "./ssh-settings-dialog";
import { TerminalPane, type PaneStatus } from "./terminal-pane";

interface Tab {
  id: string;
  server: Server;
  title: string;
  status: PaneStatus;
  detail?: string;
  reconnect: number;
}

const PREFS_KEY = "observepilot.terminal";
const MIN_HEIGHT = 220;
const FONT_MIN = 9;
const FONT_MAX = 28;

function loadPrefs(): { fontSize: number; height?: number } {
  try {
    const p = JSON.parse(localStorage.getItem(PREFS_KEY) ?? "{}");
    return { fontSize: Number(p.fontSize) || 14, height: Number(p.height) || undefined };
  } catch {
    return { fontSize: 14 };
  }
}

const statusTone: Record<PaneStatus, string> = { connecting: "warning", connected: "success", closed: "neutral", error: "danger" };

export function TerminalView() {
  const { me, org, params } = useScope();
  const role = me?.organizations.find((o) => o.organization_id === org)?.role;
  const canOperate = role === "admin" || role === "owner";

  const config = useApi<TerminalConfig>("/terminal/config", {}, { retry: false });
  const servers = useApi<Page<Server>>("/servers", { limit: 500 }, { refetchInterval: 30_000 });
  const creds = useApi<TerminalCredential[]>("/terminal/credentials", {}, { enabled: canOperate && !!config.data?.enabled, retry: false });
  const configured = useMemo(() => new Map((creds.data ?? []).map((c) => [c.server_id, c])), [creds.data]);

  const [tabs, setTabs] = useState<Tab[]>([]);
  const [active, setActive] = useState<string>();
  const [fontSize, setFontSize] = useState(14);
  const [height, setHeight] = useState<number>();
  const [fullscreen, setFullscreen] = useState(false);
  const [settings, setSettings] = useState<{ server: Server; open: boolean } | null>(null);
  const [history, setHistory] = useState(false);
  const seq = useRef(0);

  useEffect(() => {
    const p = loadPrefs();
    setFontSize(p.fontSize);
    setHeight(p.height ?? Math.max(MIN_HEIGHT, window.innerHeight - 250));
  }, []);
  useEffect(() => {
    if (height === undefined) return;
    try {
      localStorage.setItem(PREFS_KEY, JSON.stringify({ fontSize, height }));
    } catch {
      /* ignore */
    }
  }, [fontSize, height]);

  const addTab = useCallback((server: Server) => {
    const id = `t${++seq.current}`;
    setTabs((ts) => {
      const same = ts.filter((t) => t.server.id === server.id).length;
      return [...ts, { id, server, title: same ? `${server.name} (${same + 1})` : server.name, status: "connecting", reconnect: 0 }];
    });
    setActive(id);
  }, []);

  const openServer = useCallback(
    (server: Server) => {
      if (!configured.has(server.id)) setSettings({ server, open: true });
      else addTab(server);
    },
    [configured, addTab],
  );

  // Deep link: /terminal?server=<id>
  const deepLinked = useRef(false);
  useEffect(() => {
    if (deepLinked.current || !servers.data || !creds.data) return;
    const id = new URLSearchParams(window.location.search).get("server");
    if (!id) return;
    deepLinked.current = true;
    const s = servers.data.items.find((x) => x.id === id);
    if (s) openServer(s);
  }, [servers.data, creds.data, openServer]);

  const closeTab = (id: string) => {
    const i = tabs.findIndex((t) => t.id === id);
    const next = tabs.filter((t) => t.id !== id);
    setTabs(next);
    if (id === active) setActive(next[Math.min(i, next.length - 1)]?.id);
  };
  const patchTab = useCallback((id: string, p: Partial<Tab>) => setTabs((ts) => ts.map((t) => (t.id === id ? { ...t, ...p } : t))), []);
  const current = tabs.find((t) => t.id === active);

  // Fullscreen: Escape leaves it (the terminal itself never sees a bare Escape
  // swallowed: only when focus is outside the terminal).
  useEffect(() => {
    if (!fullscreen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !(e.target as HTMLElement)?.closest?.(".xterm")) setFullscreen(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [fullscreen]);

  // Drag the bottom edge to resize the terminal height.
  const startResize = (e: React.PointerEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = height ?? 500;
    const max = window.innerHeight - 120;
    const onMove = (ev: PointerEvent) => setHeight(Math.min(max, Math.max(MIN_HEIGHT, startH + ev.clientY - startY)));
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    document.body.style.cursor = "row-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };
  const nudgeHeight = (delta: number) => setHeight((h) => Math.min(window.innerHeight - 120, Math.max(MIN_HEIGHT, (h ?? 500) + delta)));

  const header = (
    <PageHeader
      title="Terminal"
      icon={SquareTerminal}
      description="SSH into your servers from the browser — automatic login, multiple tabs, every session audited and recorded."
      actions={
        canOperate && config.data?.enabled ? (
          <Button variant="outline" size="sm" onClick={() => setHistory(true)}>
            <History className="h-4 w-4" /> Session history
          </Button>
        ) : undefined
      }
    />
  );

  if (config.isLoading || !me) {
    return (
      <>
        {header}
        <Skeleton className="h-[60vh]" />
      </>
    );
  }
  if (!canOperate) {
    return (
      <>
        {header}
        <EmptyState title="Terminal access requires the admin or owner role" icon={ShieldAlert}>
          Opening a shell on a server is an operator action (<span className="font-mono">infra:operate</span>). Ask an organization owner to grant you the admin role.
        </EmptyState>
      </>
    );
  }
  if (config.error || !config.data?.enabled) {
    return (
      <>
        {header}
        {config.error ? (
          <ErrorBox error={config.error} />
        ) : (
          <EmptyState title="The web terminal is not enabled on this platform" icon={KeyRound}>
            Set <span className="font-mono">terminal.encryption_key</span> (env <span className="font-mono">OBSERVEPILOT_API_TERMINAL_ENCRYPTION_KEY</span>, generate with{" "}
            <span className="font-mono">openssl rand -base64 32</span>) on the Platform API and restart it. The key encrypts the stored SSH credentials.
          </EmptyState>
        )}
      </>
    );
  }

  return (
    <>
      {!fullscreen && header}
      <div className={cn("panel flex flex-col overflow-hidden", fullscreen && "fixed inset-0 z-[55] rounded-none border-0")}>
        {/* Tab bar */}
        <div className="flex h-10 shrink-0 items-stretch border-b bg-panel-2">
          <div className="flex min-w-0 flex-1 items-stretch overflow-x-auto" role="tablist">
            {tabs.map((t) => (
              <div
                key={t.id}
                role="tab"
                aria-selected={t.id === active}
                onClick={() => setActive(t.id)}
                onAuxClick={(e) => e.button === 1 && closeTab(t.id)}
                title={t.detail ? `${t.title} — ${t.detail}` : t.title}
                className={cn(
                  "group relative flex max-w-[220px] shrink-0 cursor-pointer select-none items-center gap-2 border-r px-3 text-xs transition-colors",
                  t.id === active ? "bg-panel text-foreground" : "text-muted-foreground hover:bg-panel/60 hover:text-foreground",
                )}
              >
                {t.id === active && <span className="absolute inset-x-0 top-0 h-0.5 bg-gradient-to-r from-[#5794F2] to-[#B877D9]" />}
                <StatusDot tone={statusTone[t.status]} pulse={t.status === "connecting"} />
                <span className="truncate font-medium">{t.title}</span>
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(t.id);
                  }}
                  className="rounded p-0.5 opacity-60 hover:bg-muted hover:opacity-100"
                  aria-label={`Close ${t.title}`}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
            <ServerPicker servers={servers.data?.items ?? []} loading={servers.isLoading} configured={configured} onOpen={openServer} onSettings={(s) => setSettings({ server: s, open: false })} compact={tabs.length > 0} />
          </div>
          {/* Toolbar */}
          <div className="flex shrink-0 items-center gap-0.5 border-l px-1.5">
            <ToolButton label="Smaller text" onClick={() => setFontSize((f) => Math.max(FONT_MIN, f - 1))} disabled={fontSize <= FONT_MIN}>
              <Minus className="h-3.5 w-3.5" />
            </ToolButton>
            <span className="w-7 text-center text-[11px] tabular-nums text-muted-foreground" title="Font size">
              {fontSize}
            </span>
            <ToolButton label="Larger text" onClick={() => setFontSize((f) => Math.min(FONT_MAX, f + 1))} disabled={fontSize >= FONT_MAX}>
              <Plus className="h-3.5 w-3.5" />
            </ToolButton>
            <span className="mx-1 h-4 w-px bg-border" />
            <ToolButton label="Reconnect" onClick={() => current && patchTab(current.id, { reconnect: current.reconnect + 1 })} disabled={!current || current.status === "connecting"}>
              <RotateCw className="h-3.5 w-3.5" />
            </ToolButton>
            <ToolButton label="SSH login settings" onClick={() => current && setSettings({ server: current.server, open: false })} disabled={!current}>
              <Settings2 className="h-3.5 w-3.5" />
            </ToolButton>
            <ToolButton label={fullscreen ? "Exit full screen" : "Full screen"} onClick={() => setFullscreen((f) => !f)}>
              {fullscreen ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
            </ToolButton>
          </div>
        </div>

        {/* Terminals */}
        <div className="relative min-h-0" style={{ height: fullscreen ? undefined : height, flex: fullscreen ? "1 1 auto" : undefined, background: "#0b0e14" }}>
          {tabs.map((t) => (
            <TerminalPane
              key={t.id}
              serverId={t.server.id}
              label={t.server.name}
              active={t.id === active}
              fontSize={fontSize}
              scope={params}
              reconnectKey={t.reconnect}
              onStatus={(status, detail) => patchTab(t.id, { status, detail })}
              onNeedCredential={() => setSettings({ server: t.server, open: false })}
            />
          ))}
          {tabs.length === 0 && (
            <div className="absolute inset-0 overflow-y-auto p-6">
              <ServerGrid servers={servers.data?.items ?? []} loading={servers.isLoading} configured={configured} onOpen={openServer} onSettings={(s) => setSettings({ server: s, open: false })} />
            </div>
          )}
        </div>

        {/* Status bar + resize handle */}
        <div className="flex h-7 shrink-0 items-center gap-3 border-t bg-panel-2 px-3 text-[11px] text-muted-foreground">
          {current ? (
            <>
              <StatusDot tone={statusTone[current.status]} />
              <span className="capitalize">{current.status}</span>
              {current.detail && <span className="truncate font-mono">{current.detail}</span>}
              {config.data.recorded && current.status === "connected" && (
                <Badge tone="danger" className="py-0 text-[10px]">
                  ● REC
                </Badge>
              )}
            </>
          ) : (
            <span>No open session</span>
          )}
          <span className="ml-auto hidden sm:inline">
            {tabs.length} tab{tabs.length === 1 ? "" : "s"} · Ctrl+Shift+C / V copy & paste
          </span>
          {!fullscreen && (
            <span className="flex items-center gap-0.5">
              <ToolButton label="Shorter" onClick={() => nudgeHeight(-80)}>
                <ChevronDown className="h-3.5 w-3.5 rotate-180" />
              </ToolButton>
              <ToolButton label="Taller" onClick={() => nudgeHeight(80)}>
                <ChevronDown className="h-3.5 w-3.5" />
              </ToolButton>
            </span>
          )}
        </div>
        {!fullscreen && (
          <div
            onPointerDown={startResize}
            onDoubleClick={() => setHeight(Math.max(MIN_HEIGHT, window.innerHeight - 250))}
            className="flex h-2.5 shrink-0 cursor-row-resize items-center justify-center bg-panel-2 text-muted-foreground/50 hover:bg-muted hover:text-muted-foreground"
            title="Drag to resize · double-click to fit the window"
            role="separator"
            aria-orientation="horizontal"
          >
            <GripHorizontal className="h-3 w-3" />
          </div>
        )}
      </div>

      <SshSettingsDialog
        server={settings?.server ?? null}
        onClose={() => setSettings(null)}
        onSaved={(s) => {
          if (settings?.open) addTab(s);
          else {
            // Credentials changed: reconnect the tabs of that server.
            setTabs((ts) => ts.map((t) => (t.server.id === s.id && t.status !== "connected" ? { ...t, reconnect: t.reconnect + 1 } : t)));
          }
        }}
      />
      <SessionHistory open={history} onClose={() => setHistory(false)} />
    </>
  );
}

function ToolButton({ label, onClick, disabled, children }: { label: string; onClick: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button
      onClick={onClick}
      disabled={disabled}
      title={label}
      aria-label={label}
      className="flex h-6 w-6 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground disabled:pointer-events-none disabled:opacity-40"
    >
      {children}
    </button>
  );
}

function useFiltered(servers: Server[], q: string) {
  return useMemo(() => {
    const s = q.trim().toLowerCase();
    const list = s ? servers.filter((x) => `${x.name} ${x.hostname} ${x.os} ${x.platform}`.toLowerCase().includes(s)) : servers;
    return [...list].sort((a, b) => (a.status === b.status ? a.name.localeCompare(b.name) : a.status === "online" ? -1 : b.status === "online" ? 1 : 0));
  }, [servers, q]);
}

/** Dropdown to open a new terminal tab on any server. */
function ServerPicker({
  servers,
  loading,
  configured,
  onOpen,
  onSettings,
  compact,
}: {
  servers: Server[];
  loading: boolean;
  configured: Map<string, TerminalCredential>;
  onOpen: (s: Server) => void;
  onSettings: (s: Server) => void;
  compact: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const ref = useRef<HTMLDivElement>(null);
  const list = useFiltered(servers, q);
  const [pos, setPos] = useState<{ left: number; top: number }>();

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
    setPos({ left: Math.min(r.left, window.innerWidth - 340), top: r.bottom + 4 });
    setQ("");
    setOpen((o) => !o);
  };

  return (
    <div ref={ref} className="flex shrink-0 items-center">
      <button onClick={toggle} className="mx-1 flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground" aria-haspopup="listbox" aria-expanded={open}>
        <Plus className="h-3.5 w-3.5" />
        {!compact && "Open terminal"}
        <ChevronDown className="h-3 w-3" />
      </button>
      {open && pos && (
        <div className="panel fixed z-[70] w-[330px] p-1 shadow-2xl" style={{ left: pos.left, top: pos.top }} role="listbox">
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
function ServerGrid({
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
