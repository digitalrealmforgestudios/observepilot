"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import {
  Activity,
  AlertOctagon,
  Bell,
  Bot,
  ChevronDown,
  ChevronRight,
  Clock,
  Container,
  Gauge,
  LayoutDashboard,
  LayoutGrid,
  LogOut,
  Menu,
  Monitor,
  Moon,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  PiggyBank,
  RefreshCw,
  Route,
  ScrollText,
  Server,
  ShieldCheck,
  ShipWheel,
  Sparkles,
  SquareTerminal,
  Sun,
  X,
} from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { TerminalDockProvider, useTerminalDock } from "@/features/terminal/terminal-dock";
import { AssistantProvider, useAssistant } from "@/features/assistant/assistant-panel";
import { useScope } from "@/lib/api/scope";
import { useApi } from "@/hooks/use-api";
import { REFRESH_INTERVALS, TIME_RANGES, useTheme, useTimeRange, type ThemeChoice } from "@/lib/ui-state";
import { cn } from "@/lib/utils";
import type { Alert } from "@/types/api";

const NAV = [
  {
    section: "Monitor",
    items: [
      { href: "/overview", label: "Overview", icon: LayoutDashboard },
      { href: "/infrastructure", label: "Infrastructure", icon: Server },
      { href: "/docker", label: "Docker", icon: Container },
      { href: "/kubernetes", label: "Kubernetes", icon: ShipWheel },
    ],
  },
  {
    section: "APM",
    items: [
      { href: "/apm/services", label: "Services", icon: Gauge },
      { href: "/apm/traces", label: "Traces", icon: Route },
      { href: "/apm/service-map", label: "Service Map", icon: Network },
      { href: "/apm/exceptions", label: "Exceptions", icon: AlertOctagon },
    ],
  },
  {
    section: "Explore",
    items: [
      { href: "/dashboards", label: "Dashboards", icon: LayoutGrid },
      { href: "/metrics", label: "Metrics", icon: Activity },
      { href: "/logs", label: "Logs", icon: ScrollText },
    ],
  },
  {
    section: "Operate",
    items: [
      { href: "/alerts", label: "Alerts", icon: Bell },
      { href: "/security", label: "Security", icon: ShieldCheck },
      { href: "/finops", label: "FinOps", icon: PiggyBank },
      { href: "/agents", label: "Agents", icon: Bot },
    ],
  },
];

/** Pinned at the bottom of the sidebar: toggles the terminal dock. */
const TERMINAL_ITEM = { href: "/terminal", label: "Terminal", icon: SquareTerminal };

const ALL_ITEMS = [...NAV.flatMap((s) => s.items), TERMINAL_ITEM];
const COLLAPSE_KEY = "observepilot.sidebar";

export function Logo({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex shrink-0 items-center justify-center rounded-lg bg-gradient-to-br from-[#5794F2] to-[#B877D9] text-white shadow-sm", className)} aria-hidden>
      <Activity className="h-[60%] w-[60%]" strokeWidth={2.4} />
    </span>
  );
}

export function AppShell({ children }: { children: React.ReactNode }) {
  return (
    <TerminalDockProvider>
      <AssistantProvider>
        <Shell>{children}</Shell>
      </AssistantProvider>
    </TerminalDockProvider>
  );
}

function Shell({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const dock = useTerminalDock();
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);

  useEffect(() => {
    try {
      setCollapsed(localStorage.getItem(COLLAPSE_KEY) === "1");
    } catch {
      /* ignore */
    }
  }, []);
  useEffect(() => {
    setMobileOpen(false);
  }, [path]);

  // The terminal dock is rendered by TerminalDockProvider, outside this shell's
  // DOM subtree, so the sidebar width is published on <html> for it to inherit.
  const sidebarWidth = collapsed ? "60px" : "240px";
  useEffect(() => {
    const root = document.documentElement;
    root.style.setProperty("--sidebar-w", sidebarWidth);
    return () => {
      root.style.removeProperty("--sidebar-w");
    };
  }, [sidebarWidth]);

  const toggle = () =>
    setCollapsed((c) => {
      try {
        localStorage.setItem(COLLAPSE_KEY, c ? "0" : "1");
      } catch {
        /* ignore */
      }
      return !c;
    });

  return (
    <div className="flex min-h-screen bg-background" style={{ "--sidebar-w": sidebarWidth } as React.CSSProperties}>
      <aside
        className={cn(
          "sticky top-0 hidden h-screen shrink-0 flex-col border-r border-white/5 bg-sidebar text-sidebar-foreground transition-[width] duration-200 md:flex",
          collapsed ? "w-[60px]" : "w-60",
        )}
      >
        <SidebarContent collapsed={collapsed} path={path} onToggle={toggle} />
      </aside>
      {mobileOpen && (
        <div className="fixed inset-0 z-50 md:hidden">
          <div className="absolute inset-0 bg-black/60" onClick={() => setMobileOpen(false)} />
          <aside className="absolute inset-y-0 left-0 flex w-64 flex-col bg-sidebar text-sidebar-foreground shadow-2xl">
            <SidebarContent collapsed={false} path={path} onClose={() => setMobileOpen(false)} />
          </aside>
        </div>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar onMenu={() => setMobileOpen(true)} />
        {/* Bottom padding keeps the page scrollable past the docked terminal. */}
        <main className="min-w-0 flex-1 px-4 pt-5 md:px-6" style={{ paddingBottom: 40 + dock.reserved }}>
          {children}
        </main>
      </div>
    </div>
  );
}

function SidebarContent({ collapsed, path, onToggle, onClose }: { collapsed: boolean; path: string; onToggle?: () => void; onClose?: () => void }) {
  const { logout } = useAuth();
  const { me, org } = useScope();
  const alerts = useApi<Alert[]>("/alerts", {}, { refetchInterval: 30_000, retry: false });
  const firing = (alerts.data ?? []).filter((a) => a.state === "firing" && !a.silenced).length;
  const role = me?.organizations.find((o) => o.organization_id === org)?.role;
  const who = me?.name || me?.email || me?.subject || "";
  const initials = who
    .split(/[\s@._-]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase())
    .join("");

  return (
    <>
      <div className={cn("flex h-14 items-center gap-2.5 border-b border-white/5", collapsed ? "justify-center px-2" : "px-4")}>
        <Logo className="h-7 w-7 shrink-0" />
        {!collapsed && (
          <div className="min-w-0 leading-tight">
            <div className="text-sm font-semibold tracking-tight">ObservePilot</div>
            <div className="text-[10px] uppercase tracking-widest text-sidebar-foreground/45">Observability</div>
          </div>
        )}
        {onClose && (
          <button onClick={onClose} className="ml-auto rounded p-1 hover:bg-white/10" aria-label="Close menu">
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
      <nav className="flex-1 space-y-5 overflow-y-auto px-2 py-4">
        {NAV.map((group) => (
          <div key={group.section}>
            {!collapsed && <div className="mb-1.5 px-3 text-[10px] font-semibold uppercase tracking-widest text-sidebar-foreground/40">{group.section}</div>}
            <div className="space-y-0.5">
              {group.items.map(({ href, label, icon: Icon }) => {
                const active = path === href || path.startsWith(`${href}/`);
                const badge = href === "/alerts" && firing > 0 ? firing : undefined;
                return (
                  <Link
                    key={href}
                    href={href}
                    title={collapsed ? label : undefined}
                    className={cn(
                      "group relative flex items-center gap-3 rounded-lg px-3 py-2 text-[13px] transition-colors",
                      collapsed && "justify-center px-0",
                      active ? "bg-white/[0.08] font-medium text-white" : "text-sidebar-foreground/65 hover:bg-white/[0.05] hover:text-sidebar-foreground",
                    )}
                  >
                    {active && <span className="absolute inset-y-1.5 left-0 w-[3px] rounded-r-full bg-gradient-to-b from-[#5794F2] to-[#B877D9]" />}
                    <Icon className={cn("h-[18px] w-[18px] shrink-0", active ? "text-[#8AB8FF]" : "")} />
                    {!collapsed && <span className="flex-1 truncate">{label}</span>}
                    {badge !== undefined && (
                      <span
                        className={cn(
                          "rounded-full bg-danger px-1.5 text-[10px] font-semibold leading-4 text-white",
                          collapsed && "absolute right-1.5 top-1 px-1 text-[9px]",
                        )}
                      >
                        {badge}
                      </span>
                    )}
                  </Link>
                );
              })}
            </div>
          </div>
        ))}
      </nav>
      <div className="space-y-1 border-t border-white/5 p-2">
        <TerminalButton collapsed={collapsed} onClick={onClose} />
        {onToggle && (
          <button
            onClick={onToggle}
            className={cn("flex w-full items-center gap-3 rounded-lg px-3 py-2 text-[13px] text-sidebar-foreground/55 hover:bg-white/[0.05] hover:text-sidebar-foreground", collapsed && "justify-center px-0")}
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          >
            {collapsed ? <PanelLeftOpen className="h-[18px] w-[18px]" /> : <PanelLeftClose className="h-[18px] w-[18px]" />}
            {!collapsed && "Collapse"}
          </button>
        )}
        <div className={cn("flex items-center gap-2.5 rounded-lg px-2 py-2", collapsed && "justify-center px-0")}>
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-[#5794F2] to-[#B877D9] text-xs font-semibold text-white">{initials || "?"}</div>
          {!collapsed && (
            <div className="min-w-0 flex-1 leading-tight">
              <div className="truncate text-xs font-medium">{me?.name || me?.email || "Signed in"}</div>
              <div className="truncate text-[11px] capitalize text-sidebar-foreground/45">{role ?? "member"}</div>
            </div>
          )}
          {!collapsed && (
            <button onClick={() => logout()} className="rounded p-1.5 text-sidebar-foreground/50 hover:bg-white/10 hover:text-sidebar-foreground" aria-label="Sign out" title="Sign out">
              <LogOut className="h-4 w-4" />
            </button>
          )}
        </div>
      </div>
    </>
  );
}

/** Opens, minimizes or restores the terminal dock (like a cloud console shell button). */
function TerminalButton({ collapsed, onClick }: { collapsed: boolean; onClick?: () => void }) {
  const dock = useTerminalDock();
  const Icon = TERMINAL_ITEM.icon;
  const active = dock.state === "open";
  const label = dock.state === "open" ? "Minimize terminal" : dock.state === "minimized" ? "Restore terminal" : "Open terminal";
  return (
    <button
      onClick={() => {
        dock.toggle();
        onClick?.();
      }}
      title={collapsed ? label : undefined}
      aria-label={label}
      aria-pressed={active}
      className={cn(
        "group relative flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-[13px] transition-colors",
        collapsed && "justify-center px-0",
        active ? "bg-white/[0.08] font-medium text-white" : "text-sidebar-foreground/65 hover:bg-white/[0.05] hover:text-sidebar-foreground",
      )}
    >
      {active && <span className="absolute inset-y-1.5 left-0 w-[3px] rounded-r-full bg-gradient-to-b from-[#5794F2] to-[#B877D9]" />}
      <Icon className={cn("h-[18px] w-[18px] shrink-0", dock.state !== "closed" ? "text-[#8AB8FF]" : "")} />
      {!collapsed && <span className="flex-1 truncate">{TERMINAL_ITEM.label}</span>}
      {!collapsed && dock.state === "minimized" && <span className="rounded bg-white/10 px-1.5 text-[10px] text-sidebar-foreground/70">minimized</span>}
      {collapsed && dock.state === "minimized" && <span className="absolute right-2 top-1.5 h-1.5 w-1.5 rounded-full bg-[#8AB8FF]" />}
    </button>
  );
}

function TopBar({ onMenu }: { onMenu: () => void }) {
  const path = usePathname();
  const { me, org, project, projects, setOrg, setProject } = useScope();
  const current = ALL_ITEMS.find((i) => path === i.href || path.startsWith(`${i.href}/`));
  const sub = current && path !== current.href ? decodeURIComponent(path.slice(current.href.length + 1)) : undefined;

  return (
    <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b bg-background/80 px-3 backdrop-blur-md md:px-6">
      <button onClick={onMenu} className="rounded p-1.5 text-muted-foreground hover:bg-muted md:hidden" aria-label="Open menu">
        <Menu className="h-5 w-5" />
      </button>
      <nav className="flex min-w-0 items-center gap-1.5 text-sm" aria-label="Breadcrumb">
        <span className="hidden text-muted-foreground sm:inline">Home</span>
        {current && (
          <>
            <ChevronRight className="hidden h-3.5 w-3.5 text-muted-foreground/60 sm:inline" />
            <Link href={current.href} className={cn("truncate", sub ? "text-muted-foreground hover:text-foreground" : "font-medium")}>
              {current.label}
            </Link>
          </>
        )}
        {sub && (
          <>
            <ChevronRight className="h-3.5 w-3.5 text-muted-foreground/60" />
            <span className="max-w-[180px] truncate font-medium" id="breadcrumb-leaf">
              {sub}
            </span>
          </>
        )}
      </nav>
      <div className="ml-auto flex items-center gap-1.5">
        <div className="hidden items-center gap-1.5 lg:flex">
          <ScopeSelect
            value={org ?? ""}
            onChange={setOrg}
            options={(me?.organizations ?? []).map((o) => ({ value: o.organization_id, label: o.organization_slug }))}
            label="Organization"
          />
          <ScopeSelect
            value={project ?? ""}
            onChange={(v) => setProject(v || undefined)}
            options={[{ value: "", label: "All projects" }, ...projects.map((p) => ({ value: p.id, label: p.name }))]}
            label="Project"
          />
          <span className="mx-1 h-5 w-px bg-border" />
        </div>
        <AskAIButton />
        <TimePicker />
        <RefreshButton />
        <ThemeToggle />
      </div>
    </header>
  );
}

function AskAIButton() {
  const a = useAssistant();
  return (
    <button
      onClick={a.toggle}
      className={cn(
        "flex h-8 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-colors",
        a.isOpen ? "border-primary/50 bg-primary/10 text-primary" : "border-border bg-panel hover:border-border-strong",
      )}
      title="AI assistant"
      aria-pressed={a.isOpen}
    >
      <Sparkles className="h-3.5 w-3.5 text-primary" />
      <span className="hidden sm:inline">Ask AI</span>
    </button>
  );
}

function ScopeSelect({ value, onChange, options, label }: { value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; label: string }) {
  return (
    <label className="relative flex items-center">
      <span className="sr-only">{label}</span>
      <select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="h-8 cursor-pointer appearance-none rounded-md border border-border bg-panel pl-2.5 pr-7 text-xs font-medium outline-none hover:border-border-strong focus:ring-2 focus:ring-primary/20"
        aria-label={label}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      <ChevronDown className="pointer-events-none absolute right-2 h-3.5 w-3.5 text-muted-foreground" />
    </label>
  );
}

function usePopover() {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);
  return { open, setOpen, ref };
}

export function TimePicker() {
  const { range, rangeLabel, setRange } = useTimeRange();
  const { open, setOpen, ref } = usePopover();
  return (
    <div className="relative" ref={ref}>
      <button
        onClick={() => setOpen((o) => !o)}
        className="flex h-8 items-center gap-1.5 rounded-md border border-border bg-panel px-2.5 text-xs font-medium hover:border-border-strong"
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <Clock className="h-3.5 w-3.5 text-muted-foreground" />
        <span className="hidden sm:inline">{rangeLabel}</span>
        <span className="sm:hidden">{range}</span>
        <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" />
      </button>
      {open && (
        <div className="panel absolute right-0 z-50 mt-1.5 w-52 p-1 shadow-xl" role="listbox">
          <div className="px-2.5 pb-1 pt-1.5 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground">Quick ranges</div>
          {TIME_RANGES.map((r) => (
            <button
              key={r.id}
              onClick={() => {
                setRange(r.id);
                setOpen(false);
              }}
              className={cn("flex w-full items-center justify-between rounded px-2.5 py-1.5 text-left text-xs hover:bg-muted", r.id === range && "bg-primary/10 font-medium text-primary")}
            >
              {r.label}
              <span className="text-[10px] text-muted-foreground">{r.id}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function RefreshButton() {
  const qc = useQueryClient();
  const fetching = useIsFetching();
  const { refresh, setRefresh } = useTimeRange();
  const { open, setOpen, ref } = usePopover();
  return (
    <div className="relative flex" ref={ref}>
      <button
        onClick={() => qc.invalidateQueries()}
        className="flex h-8 items-center gap-1.5 rounded-l-md border border-border bg-panel px-2.5 text-xs hover:border-border-strong"
        aria-label="Refresh now"
        title="Refresh now"
      >
        <RefreshCw className={cn("h-3.5 w-3.5", fetching > 0 && "animate-spin text-primary")} />
      </button>
      <button
        onClick={() => setOpen((o) => !o)}
        className="flex h-8 items-center gap-1 rounded-r-md border border-l-0 border-border bg-panel px-2 text-xs font-medium hover:border-border-strong"
        aria-label="Auto refresh interval"
      >
        <span className={refresh === "off" ? "text-muted-foreground" : "text-primary"}>{refresh === "off" ? "Off" : refresh}</span>
        <ChevronDown className="h-3 w-3 text-muted-foreground" />
      </button>
      {open && (
        <div className="panel absolute right-0 top-full z-50 mt-1.5 w-36 p-1 shadow-xl">
          <div className="px-2.5 pb-1 pt-1.5 text-[10px] font-semibold uppercase tracking-widest text-muted-foreground">Auto refresh</div>
          {REFRESH_INTERVALS.map((r) => (
            <button
              key={r.id}
              onClick={() => {
                setRefresh(r.id);
                setOpen(false);
              }}
              className={cn("flex w-full rounded px-2.5 py-1.5 text-left text-xs hover:bg-muted", r.id === refresh && "bg-primary/10 font-medium text-primary")}
            >
              {r.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function ThemeToggle() {
  const { choice, setChoice } = useTheme();
  const next: Record<ThemeChoice, ThemeChoice> = { dark: "light", light: "system", system: "dark" };
  const Icon = choice === "dark" ? Moon : choice === "light" ? Sun : Monitor;
  return (
    <button
      onClick={() => setChoice(next[choice])}
      className="flex h-8 w-8 items-center justify-center rounded-md border border-border bg-panel text-muted-foreground hover:border-border-strong hover:text-foreground"
      aria-label={`Theme: ${choice}`}
      title={`Theme: ${choice} (click to change)`}
    >
      <Icon className="h-4 w-4" />
    </button>
  );
}

export function PageHeader({
  title,
  description,
  actions,
  icon: Icon,
  meta,
}: {
  title: React.ReactNode;
  description?: React.ReactNode;
  actions?: React.ReactNode;
  icon?: React.ComponentType<{ className?: string }>;
  meta?: React.ReactNode;
}) {
  return (
    <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
      <div className="flex min-w-0 items-start gap-3">
        {Icon && (
          <div className="mt-0.5 flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-border bg-gradient-to-br from-primary/15 to-accent/10">
            <Icon className="h-5 w-5 text-primary" />
          </div>
        )}
        <div className="min-w-0">
          <h1 className="truncate text-xl font-semibold tracking-tight">{title}</h1>
          {description && <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>}
          {meta && <div className="mt-2 flex flex-wrap items-center gap-2">{meta}</div>}
        </div>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

/** Section divider inside a dashboard (Grafana "row"). */
export function DashboardRow({ title, children, icon: Icon, actions }: { title: string; children: React.ReactNode; icon?: React.ComponentType<{ className?: string }>; actions?: React.ReactNode }) {
  const [open, setOpen] = useState(true);
  return (
    <section className="mt-6 first:mt-0">
      <div className="mb-3 flex items-center gap-2">
        <button onClick={() => setOpen((o) => !o)} className="flex items-center gap-2 text-sm font-semibold tracking-tight hover:text-primary">
          <ChevronDown className={cn("h-4 w-4 text-muted-foreground transition-transform", !open && "-rotate-90")} />
          {Icon && <Icon className="h-4 w-4 text-muted-foreground" />}
          {title}
        </button>
        <span className="h-px flex-1 bg-border" />
        {actions}
      </div>
      {open && children}
    </section>
  );
}
