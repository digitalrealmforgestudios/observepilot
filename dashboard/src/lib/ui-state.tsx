"use client";

// Dashboard-wide UI state: colour theme and the Grafana-style global time
// range / auto-refresh interval shared by every panel on a page.

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { THEME_KEY } from "./theme-script";

// ── Theme ────────────────────────────────────────────────────────────────

export type ThemeChoice = "dark" | "light" | "system";

interface ThemeState {
  choice: ThemeChoice;
  resolved: "dark" | "light";
  setChoice: (c: ThemeChoice) => void;
}

const ThemeContext = createContext<ThemeState | null>(null);

function systemTheme(): "dark" | "light" {
  if (typeof window === "undefined") return "dark";
  return window.matchMedia?.("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const [choice, setChoiceState] = useState<ThemeChoice>("dark");
  const [sys, setSys] = useState<"dark" | "light">("dark");

  useEffect(() => {
    try {
      const saved = localStorage.getItem(THEME_KEY) as ThemeChoice | null;
      if (saved === "dark" || saved === "light" || saved === "system") setChoiceState(saved);
    } catch {
      /* storage unavailable */
    }
    setSys(systemTheme());
    const mq = window.matchMedia?.("(prefers-color-scheme: light)");
    const onChange = () => setSys(systemTheme());
    mq?.addEventListener?.("change", onChange);
    return () => mq?.removeEventListener?.("change", onChange);
  }, []);

  const resolved = choice === "system" ? sys : choice;

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", resolved);
  }, [resolved]);

  const setChoice = useCallback((c: ThemeChoice) => {
    setChoiceState(c);
    try {
      localStorage.setItem(THEME_KEY, c);
    } catch {
      /* storage unavailable */
    }
  }, []);

  const value = useMemo(() => ({ choice, resolved, setChoice }), [choice, resolved, setChoice]);
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeState {
  const ctx = useContext(ThemeContext);
  return ctx ?? { choice: "dark", resolved: "dark", setChoice: () => {} };
}


// ── Time range ───────────────────────────────────────────────────────────

export const TIME_RANGES = [
  { id: "5m", label: "Last 5 minutes", seconds: 300 },
  { id: "15m", label: "Last 15 minutes", seconds: 900 },
  { id: "30m", label: "Last 30 minutes", seconds: 1800 },
  { id: "1h", label: "Last 1 hour", seconds: 3600 },
  { id: "3h", label: "Last 3 hours", seconds: 10800 },
  { id: "6h", label: "Last 6 hours", seconds: 21600 },
  { id: "12h", label: "Last 12 hours", seconds: 43200 },
  { id: "24h", label: "Last 24 hours", seconds: 86400 },
  { id: "2d", label: "Last 2 days", seconds: 172800 },
  { id: "7d", label: "Last 7 days", seconds: 604800 },
] as const;

export const REFRESH_INTERVALS = [
  { id: "off", label: "Off", ms: 0 },
  { id: "10s", label: "10s", ms: 10_000 },
  { id: "30s", label: "30s", ms: 30_000 },
  { id: "1m", label: "1m", ms: 60_000 },
  { id: "5m", label: "5m", ms: 300_000 },
] as const;

export type RangeId = (typeof TIME_RANGES)[number]["id"];
export type RefreshId = (typeof REFRESH_INTERVALS)[number]["id"];

interface TimeState {
  range: RangeId;
  rangeSeconds: number;
  rangeLabel: string;
  refresh: RefreshId;
  refreshMs: number;
  setRange: (r: RangeId) => void;
  setRefresh: (r: RefreshId) => void;
  /** Rate window for counters: long enough to always span several samples. */
  rateWindow: string;
}

const TimeContext = createContext<TimeState | null>(null);
const TIME_KEY = "observepilot.time";

export function rangeToSeconds(r: string): number {
  return TIME_RANGES.find((x) => x.id === r)?.seconds ?? 3600;
}

/** [$__rate_interval]-like window: ≥ 1m and ≥ 4 query steps (~300 points). */
export function rateWindowFor(rangeSeconds: number): string {
  const step = Math.max(15, Math.round(rangeSeconds / 300));
  return `${Math.max(60, step * 4)}s`;
}

export function TimeProvider({ children }: { children: React.ReactNode }) {
  const [range, setRangeState] = useState<RangeId>("1h");
  const [refresh, setRefreshState] = useState<RefreshId>("30s");

  useEffect(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(TIME_KEY) ?? "{}");
      if (TIME_RANGES.some((r) => r.id === saved.range)) setRangeState(saved.range);
      if (REFRESH_INTERVALS.some((r) => r.id === saved.refresh)) setRefreshState(saved.refresh);
    } catch {
      /* ignore */
    }
  }, []);

  const persist = (next: { range: RangeId; refresh: RefreshId }) => {
    try {
      localStorage.setItem(TIME_KEY, JSON.stringify(next));
    } catch {
      /* ignore */
    }
  };

  const value = useMemo<TimeState>(() => {
    const def = TIME_RANGES.find((r) => r.id === range) ?? TIME_RANGES[3];
    const ref = REFRESH_INTERVALS.find((r) => r.id === refresh) ?? REFRESH_INTERVALS[2];
    return {
      range,
      rangeSeconds: def.seconds,
      rangeLabel: def.label,
      refresh,
      refreshMs: ref.ms,
      rateWindow: rateWindowFor(def.seconds),
      setRange: (r) => {
        setRangeState(r);
        persist({ range: r, refresh });
      },
      setRefresh: (r) => {
        setRefreshState(r);
        persist({ range, refresh: r });
      },
    };
  }, [range, refresh]);

  return <TimeContext.Provider value={value}>{children}</TimeContext.Provider>;
}

export function useTimeRange(): TimeState {
  const ctx = useContext(TimeContext);
  if (!ctx) throw new Error("useTimeRange outside TimeProvider");
  return ctx;
}
