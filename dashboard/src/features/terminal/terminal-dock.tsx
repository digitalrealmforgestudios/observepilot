"use client";

// Terminal dock: multi-tab SSH sessions in a panel docked to the bottom of
// every dashboard page (in the style of a cloud console shell). The dock is
// mounted by the app shell, so its sessions stay alive while the user moves
// between pages. It can be resized by dragging its top edge, minimized to its
// tab bar (sessions keep running), maximized, or closed (sessions end).

import "@xterm/xterm/css/xterm.css";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronUp,
  History,
  KeyRound,
  Maximize2,
  Minimize2,
  Minus,
  PanelBottomClose,
  Plus,
  RotateCw,
  Settings2,
  ShieldAlert,
  SquareTerminal,
  X,
} from "lucide-react";
import { Badge, StatusDot } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import type { TerminalConfig, TerminalCredential } from "@/lib/api/terminal";
import { cn } from "@/lib/utils";
import type { Page, Server } from "@/types/api";
import { ServerGrid, ServerPicker } from "./server-picker";
import { SessionHistory } from "./session-history";
import { SshSettingsDialog } from "./ssh-settings-dialog";
import { TerminalPane, type PaneStatus } from "./terminal-pane";

export type DockState = "closed" | "open" | "minimized";

interface Tab {
  id: string;
  server: Server;
  title: string;
  status: PaneStatus;
  detail?: string;
  reconnect: number;
}

interface DockContext {
  state: DockState;
  maximized: boolean;
  /** Pixels the page must keep free at the bottom so the dock covers nothing. */
  reserved: number;
  /** Opens (or restores) the dock; with a server id, opens a tab on it. */
  open: (serverId?: string) => void;
  minimize: () => void;
  close: () => void;
  /** Sidebar button: closed/minimized → open, open → minimized. */
  toggle: () => void;
}

const Ctx = createContext<DockContext | null>(null);

export function useTerminalDock(): DockContext {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useTerminalDock outside TerminalDockProvider");
  return ctx;
}

const PREFS_KEY = "observepilot.terminal";
const HANDLE_H = 6;
const BAR_H = 36;
const STATUS_H = 24;
const TOPBAR_H = 56;
const MIN_HEIGHT = 140;
const FONT_MIN = 9;
const FONT_MAX = 28;

interface Prefs {
  fontSize: number;
  height?: number;
  state: DockState;
}

function loadPrefs(): Prefs {
  try {
    const p = JSON.parse(localStorage.getItem(PREFS_KEY) ?? "{}");
    const state: DockState = p.state === "open" || p.state === "minimized" ? p.state : "closed";
    return { fontSize: Number(p.fontSize) || 14, height: Number(p.height) || undefined, state };
  } catch {
    return { fontSize: 14, state: "closed" };
  }
}

/** Largest terminal area that still leaves the top bar and a strip of page visible. */
const maxHeight = () => Math.max(MIN_HEIGHT, window.innerHeight - TOPBAR_H - HANDLE_H - BAR_H - STATUS_H - 48);
const clampHeight = (h: number) => Math.min(maxHeight(), Math.max(MIN_HEIGHT, Math.round(h)));
const defaultHeight = () => clampHeight(window.innerHeight * 0.38);

const statusTone: Record<PaneStatus, string> = { connecting: "warning", connected: "success", closed: "neutral", error: "danger" };

export function TerminalDockProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<DockState>("closed");
  const [maximized, setMaximized] = useState(false);
  const [height, setHeight] = useState(320);
  const [fontSize, setFontSize] = useState(14);
  const [loaded, setLoaded] = useState(false);
  const [pending, setPending] = useState<string>();
  const [tabs, setTabs] = useState<Tab[]>([]);

  useEffect(() => {
    const p = loadPrefs();
    setFontSize(p.fontSize);
    setHeight(p.height ? clampHeight(p.height) : defaultHeight());
    setState(p.state);
    setLoaded(true);
  }, []);
  useEffect(() => {
    if (!loaded) return;
    try {
      localStorage.setItem(PREFS_KEY, JSON.stringify({ fontSize, height, state }));
    } catch {
      /* ignore */
    }
  }, [loaded, fontSize, height, state]);

  // Keep the dock inside the window when the window shrinks.
  useEffect(() => {
    const onResize = () => setHeight((h) => clampHeight(h));
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  const open = useCallback((serverId?: string) => {
    setState("open");
    if (serverId) setPending(serverId);
  }, []);
  const minimize = useCallback(() => {
    setMaximized(false);
    setState("minimized");
  }, []);
  const close = useCallback(() => {
    const live = tabs.filter((t) => t.status === "connected" || t.status === "connecting").length;
    if (live > 0 && !window.confirm(`Close the terminal? ${live} open session${live === 1 ? "" : "s"} will be disconnected.`)) return;
    setTabs([]);
    setMaximized(false);
    setState("closed");
  }, [tabs]);
  const toggle = useCallback(() => {
    if (state === "open") minimize();
    else setState("open");
  }, [state, minimize]);

  const reserved = state === "closed" || maximized ? 0 : state === "minimized" ? BAR_H : HANDLE_H + BAR_H + height + STATUS_H;

  const value = useMemo<DockContext>(() => ({ state, maximized, reserved, open, minimize, close, toggle }), [state, maximized, reserved, open, minimize, close, toggle]);

  return (
    <Ctx.Provider value={value}>
      {children}
      {state !== "closed" && (
        <Dock
          state={state}
          maximized={maximized}
          setMaximized={setMaximized}
          height={height}
          setHeight={setHeight}
          fontSize={fontSize}
          setFontSize={setFontSize}
          tabs={tabs}
          setTabs={setTabs}
          pending={pending}
          clearPending={() => setPending(undefined)}
          restore={() => setState("open")}
          minimize={minimize}
          close={close}
        />
      )}
    </Ctx.Provider>
  );
}

function Dock({
  state,
  maximized,
  setMaximized,
  height,
  setHeight,
  fontSize,
  setFontSize,
  tabs,
  setTabs,
  pending,
  clearPending,
  restore,
  minimize,
  close,
}: {
  state: Exclude<DockState, "closed">;
  maximized: boolean;
  setMaximized: React.Dispatch<React.SetStateAction<boolean>>;
  height: number;
  setHeight: React.Dispatch<React.SetStateAction<number>>;
  fontSize: number;
  setFontSize: React.Dispatch<React.SetStateAction<number>>;
  tabs: Tab[];
  setTabs: React.Dispatch<React.SetStateAction<Tab[]>>;
  pending?: string;
  clearPending: () => void;
  restore: () => void;
  minimize: () => void;
  close: () => void;
}) {
  const { me, org, params } = useScope();
  const role = me?.organizations.find((o) => o.organization_id === org)?.role;
  const canOperate = role === "admin" || role === "owner";

  const config = useApi<TerminalConfig>("/terminal/config", {}, { retry: false });
  const enabled = canOperate && !!config.data?.enabled;
  const servers = useApi<Page<Server>>("/servers", { limit: 500 }, { enabled, refetchInterval: state === "open" ? 30_000 : false });
  const creds = useApi<TerminalCredential[]>("/terminal/credentials", {}, { enabled, retry: false });
  const configured = useMemo(() => new Map((creds.data ?? []).map((c) => [c.server_id, c])), [creds.data]);

  const [active, setActive] = useState<string>();
  const [settings, setSettings] = useState<{ server: Server; open: boolean } | null>(null);
  const [history, setHistory] = useState(false);
  const seq = useRef(0);
  const minimized = state === "minimized";

  const addTab = useCallback(
    (server: Server) => {
      const id = `t${++seq.current}`;
      setTabs((ts) => {
        const same = ts.filter((t) => t.server.id === server.id).length;
        return [...ts, { id, server, title: same ? `${server.name} (${same + 1})` : server.name, status: "connecting", reconnect: 0 }];
      });
      setActive(id);
    },
    [setTabs],
  );

  const openServer = useCallback(
    (server: Server) => {
      if (!configured.has(server.id)) setSettings({ server, open: true });
      else addTab(server);
    },
    [configured, addTab],
  );

  // open(serverId) from elsewhere (deep link /terminal?server=<id>).
  useEffect(() => {
    if (!pending || !servers.data || !creds.data) return;
    clearPending();
    const s = servers.data.items.find((x) => x.id === pending);
    if (s) openServer(s);
  }, [pending, servers.data, creds.data, openServer, clearPending]);

  // Tabs were cleared by close(): forget the active one.
  useEffect(() => {
    if (active && !tabs.some((t) => t.id === active)) setActive(tabs[tabs.length - 1]?.id);
  }, [tabs, active]);

  const closeTab = (id: string) => {
    const i = tabs.findIndex((t) => t.id === id);
    const next = tabs.filter((t) => t.id !== id);
    setTabs(next);
    if (id === active) setActive(next[Math.min(i, next.length - 1)]?.id);
  };
  const patchTab = useCallback((id: string, p: Partial<Tab>) => setTabs((ts) => ts.map((t) => (t.id === id ? { ...t, ...p } : t))), [setTabs]);
  const current = tabs.find((t) => t.id === active);

  // Maximized: Escape (outside the terminal itself) restores the docked size.
  useEffect(() => {
    if (!maximized) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !(e.target as HTMLElement)?.closest?.(".xterm")) setMaximized(false);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [maximized, setMaximized]);

  // Drag the top edge: up makes the dock taller.
  const startResize = (e: React.PointerEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = height;
    const onMove = (ev: PointerEvent) => setHeight(clampHeight(startH + startY - ev.clientY));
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
  const onHandleKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowUp") setHeight((h) => clampHeight(h + 40));
    else if (e.key === "ArrowDown") setHeight((h) => clampHeight(h - 40));
    else return;
    e.preventDefault();
  };

  let body: React.ReactNode = null;
  if (config.isLoading || !me) {
    body = <DockMessage title="Loading terminal…" />;
  } else if (!canOperate) {
    body = (
      <DockMessage title="Terminal access requires the admin or owner role" icon={ShieldAlert}>
        Opening a shell on a server is an operator action (<span className="font-mono">infra:operate</span>). Ask an organization owner to grant you the admin role.
      </DockMessage>
    );
  } else if (config.error) {
    body = <DockMessage title="Terminal unavailable" icon={ShieldAlert}>{config.error instanceof Error ? config.error.message : String(config.error)}</DockMessage>;
  } else if (!config.data?.enabled) {
    body = (
      <DockMessage title="The web terminal is not enabled on this platform" icon={KeyRound}>
        Set <span className="font-mono">terminal.encryption_key</span> (env <span className="font-mono">OBSERVEPILOT_API_TERMINAL_ENCRYPTION_KEY</span>, generate with{" "}
        <span className="font-mono">openssl rand -base64 32</span>) on the Platform API and restart it.
      </DockMessage>
    );
  }

  return (
    <>
      <section
        aria-label="Terminal"
        className={cn(
          "fixed z-40 flex flex-col border-t border-white/10 bg-[#0b0e14] text-[#d8dee9] shadow-[0_-8px_24px_rgba(0,0,0,0.25)]",
          // Always confined to the content area right of the sidebar, also when maximized.
          "left-0 right-0 bottom-0 transition-[left] duration-200 md:left-[var(--sidebar-w,0px)]",
          maximized && "top-0 z-[55] border-t-0 md:border-l md:border-white/10",
        )}
      >
        {/* Resize handle (top edge) */}
        {!maximized && !minimized && (
          <div
            onPointerDown={startResize}
            onDoubleClick={() => setHeight(defaultHeight())}
            onKeyDown={onHandleKey}
            tabIndex={0}
            role="separator"
            aria-orientation="horizontal"
            aria-label="Resize terminal"
            aria-valuenow={height}
            title="Drag to resize · double-click to reset"
            className="group flex shrink-0 cursor-row-resize items-center justify-center bg-[#151a23] outline-none hover:bg-[#5794F2]/40 focus-visible:bg-[#5794F2]/50"
            style={{ height: HANDLE_H }}
          >
            <span className="h-[3px] w-10 rounded-full bg-white/20 group-hover:bg-white/60" />
          </div>
        )}

        {/* Title + tab bar */}
        <div className="flex shrink-0 items-stretch border-b border-white/10 bg-[#151a23]" style={{ height: BAR_H }}>
          <button
            onClick={minimized ? restore : minimize}
            className="flex shrink-0 items-center gap-2 border-r border-white/10 px-3 text-xs font-semibold text-white/85 hover:bg-white/5"
            title={minimized ? "Restore terminal" : "Minimize terminal"}
          >
            <SquareTerminal className="h-4 w-4 text-[#8AB8FF]" />
            <span className="hidden sm:inline">Terminal</span>
            {minimized && tabs.length > 0 && <span className="rounded bg-white/10 px-1.5 text-[10px] font-medium tabular-nums">{tabs.length}</span>}
          </button>
          <div className="flex min-w-0 flex-1 items-stretch overflow-x-auto" role="tablist">
            {tabs.map((t) => (
              <div
                key={t.id}
                role="tab"
                aria-selected={t.id === active}
                onClick={() => {
                  setActive(t.id);
                  if (minimized) restore();
                }}
                onAuxClick={(e) => e.button === 1 && closeTab(t.id)}
                title={t.detail ? `${t.title} — ${t.detail}` : t.title}
                className={cn(
                  "group relative flex max-w-[220px] shrink-0 cursor-pointer select-none items-center gap-2 border-r border-white/10 px-3 text-xs transition-colors",
                  t.id === active ? "bg-[#0b0e14] text-white" : "text-white/55 hover:bg-white/5 hover:text-white",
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
                  className="rounded p-0.5 opacity-60 hover:bg-white/10 hover:opacity-100"
                  aria-label={`Close ${t.title}`}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
            {enabled && (
              <div className="flex items-center">
                <ServerPicker
                  triggerClassName="text-white/70 hover:bg-white/10 hover:text-white"
                  servers={servers.data?.items ?? []}
                  loading={servers.isLoading}
                  configured={configured}
                  onOpen={(s) => {
                    if (minimized) restore();
                    openServer(s);
                  }}
                  onSettings={(s) => setSettings({ server: s, open: false })}
                  compact={tabs.length > 0}
                />
              </div>
            )}
          </div>

          {/* Toolbar */}
          <div className="flex shrink-0 items-center gap-0.5 border-l border-white/10 px-1.5">
            {!minimized && enabled && (
              <>
                <ToolButton label="Smaller text" onClick={() => setFontSize((f) => Math.max(FONT_MIN, f - 1))} disabled={fontSize <= FONT_MIN}>
                  <Minus className="h-3.5 w-3.5" />
                </ToolButton>
                <span className="hidden w-6 text-center text-[11px] tabular-nums text-white/50 sm:inline" title="Font size">
                  {fontSize}
                </span>
                <ToolButton label="Larger text" onClick={() => setFontSize((f) => Math.min(FONT_MAX, f + 1))} disabled={fontSize >= FONT_MAX}>
                  <Plus className="h-3.5 w-3.5" />
                </ToolButton>
                <span className="mx-1 h-4 w-px bg-white/10" />
                <ToolButton label="Reconnect" onClick={() => current && patchTab(current.id, { reconnect: current.reconnect + 1 })} disabled={!current || current.status === "connecting"}>
                  <RotateCw className="h-3.5 w-3.5" />
                </ToolButton>
                <ToolButton label="SSH login settings" onClick={() => current && setSettings({ server: current.server, open: false })} disabled={!current}>
                  <Settings2 className="h-3.5 w-3.5" />
                </ToolButton>
                <ToolButton label="Session history" onClick={() => setHistory(true)}>
                  <History className="h-3.5 w-3.5" />
                </ToolButton>
                <span className="mx-1 h-4 w-px bg-white/10" />
              </>
            )}
            {minimized ? (
              <ToolButton label="Restore" onClick={restore}>
                <ChevronUp className="h-4 w-4" />
              </ToolButton>
            ) : (
              <ToolButton label="Minimize" onClick={minimize}>
                <PanelBottomClose className="h-3.5 w-3.5" />
              </ToolButton>
            )}
            <ToolButton
              label={maximized ? "Restore docked size" : "Maximize"}
              onClick={() => {
                if (minimized) restore();
                setMaximized((m) => !m);
              }}
            >
              {maximized ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
            </ToolButton>
            <ToolButton label="Close terminal" onClick={close}>
              <X className="h-4 w-4" />
            </ToolButton>
          </div>
        </div>

        {/* Terminals: kept mounted while minimized so sessions stay alive. */}
        <div className={cn("relative min-h-0", minimized && "hidden", maximized && "flex-1")} style={maximized ? undefined : { height }}>
          {body ?? (
            <>
              {tabs.map((t) => (
                <TerminalPane
                  key={t.id}
                  serverId={t.server.id}
                  label={t.server.name}
                  active={t.id === active && !minimized}
                  fontSize={fontSize}
                  scope={params}
                  reconnectKey={t.reconnect}
                  onStatus={(status, detail) => patchTab(t.id, { status, detail })}
                  onNeedCredential={() => setSettings({ server: t.server, open: false })}
                />
              ))}
              {tabs.length === 0 && (
                <div className="absolute inset-0 overflow-y-auto p-5">
                  <ServerGrid servers={servers.data?.items ?? []} loading={servers.isLoading} configured={configured} onOpen={openServer} onSettings={(s) => setSettings({ server: s, open: false })} />
                </div>
              )}
            </>
          )}
        </div>

        {/* Status bar */}
        {!minimized && (
          <div className="flex shrink-0 items-center gap-3 border-t border-white/10 bg-[#151a23] px-3 text-[11px] text-white/50" style={{ height: STATUS_H }}>
            {current ? (
              <>
                <StatusDot tone={statusTone[current.status]} />
                <span className="capitalize">{current.status}</span>
                {current.detail && <span className="truncate font-mono">{current.detail}</span>}
                {config.data?.recorded && current.status === "connected" && (
                  <Badge tone="danger" className="py-0 text-[10px]">
                    ● REC
                  </Badge>
                )}
              </>
            ) : (
              <span>No open session</span>
            )}
            <span className="ml-auto hidden truncate sm:inline">
              {tabs.length} tab{tabs.length === 1 ? "" : "s"} · Ctrl+Shift+C / V copy & paste{maximized ? " · Esc to restore" : ""}
            </span>
          </div>
        )}
      </section>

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

function DockMessage({ title, icon: Icon = SquareTerminal, children }: { title: string; icon?: React.ComponentType<{ className?: string }>; children?: React.ReactNode }) {
  return (
    <div className="absolute inset-0 flex items-center justify-center overflow-y-auto p-6">
      <div className="max-w-lg text-center">
        <Icon className="mx-auto h-7 w-7 text-[#8AB8FF]" />
        <div className="mt-2 text-sm font-semibold text-white">{title}</div>
        {children && <p className="mt-1 text-xs leading-relaxed text-white/55">{children}</p>}
      </div>
    </div>
  );
}

function ToolButton({ label, onClick, disabled, children }: { label: string; onClick: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button
      onClick={onClick}
      disabled={disabled}
      title={label}
      aria-label={label}
      className="flex h-6 w-6 items-center justify-center rounded text-white/55 hover:bg-white/10 hover:text-white disabled:pointer-events-none disabled:opacity-35"
    >
      {children}
    </button>
  );
}
