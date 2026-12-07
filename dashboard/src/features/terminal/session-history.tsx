"use client";

// Recorded terminal sessions (asciicast v2) with an in-browser replay player.

import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { Terminal as XTerm } from "@xterm/xterm";
import { Download, History, Pause, Play, RotateCcw } from "lucide-react";
import { Badge, Button, EmptyState, ErrorBox, Modal, Segmented, Skeleton } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import { getRecording, type TerminalSession } from "@/lib/api/terminal";
import { formatBytes, formatDuration, timeAgo } from "@/lib/utils";
import { TERMINAL_FONT, TERMINAL_THEME } from "./terminal-pane";

export function SessionHistory({ open, onClose, serverId }: { open: boolean; onClose: () => void; serverId?: string }) {
  const sessions = useApi<TerminalSession[]>("/terminal/sessions", { server_id: serverId, limit: 200 }, { enabled: open, refetchInterval: open ? 10_000 : false });
  const [replay, setReplay] = useState<TerminalSession | null>(null);

  return (
    <>
      <Modal open={open && !replay} onClose={onClose} size="xl" icon={History} title="Terminal sessions" description="Every session is audited; recorded sessions can be replayed.">
        {sessions.isLoading ? (
          <Skeleton className="h-64" />
        ) : sessions.error ? (
          <ErrorBox error={sessions.error} />
        ) : !sessions.data?.length ? (
          <EmptyState title="No terminal sessions yet" icon={History} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-[11px] uppercase tracking-wider text-muted-foreground">
                <tr className="border-b">
                  <th className="py-2 pr-3 font-medium">Started</th>
                  <th className="py-2 pr-3 font-medium">Server</th>
                  <th className="py-2 pr-3 font-medium">Operator</th>
                  <th className="py-2 pr-3 font-medium">Login</th>
                  <th className="py-2 pr-3 font-medium">Duration</th>
                  <th className="py-2 pr-3 font-medium">Result</th>
                  <th className="py-2 font-medium" />
                </tr>
              </thead>
              <tbody>
                {sessions.data.map((s) => {
                  const start = s.started_at ?? s.created_at;
                  const dur = s.ended_at ? (new Date(s.ended_at).getTime() - new Date(start).getTime()) / 1000 : undefined;
                  return (
                    <tr key={s.id} className="border-b border-border/60 last:border-0">
                      <td className="py-2 pr-3 whitespace-nowrap" title={new Date(start).toLocaleString()}>
                        {timeAgo(start)}
                      </td>
                      <td className="py-2 pr-3">{s.server_name}</td>
                      <td className="py-2 pr-3">
                        <div>{s.user}</div>
                        {s.client_ip && <div className="text-[11px] text-muted-foreground">{s.client_ip}</div>}
                      </td>
                      <td className="py-2 pr-3 font-mono text-xs">
                        {s.username}@{s.address}
                      </td>
                      <td className="py-2 pr-3 whitespace-nowrap">{s.status === "active" ? <Badge tone="success">live</Badge> : dur !== undefined ? formatDuration(dur) : "—"}</td>
                      <td className="py-2 pr-3">
                        {s.status === "failed" ? (
                          <span className="text-xs text-danger" title={s.error}>
                            failed: {s.error?.slice(0, 60)}
                          </span>
                        ) : s.status === "closed" ? (
                          <span className="text-xs text-muted-foreground">{s.exit_code !== undefined ? `exit ${s.exit_code}` : s.error || "closed"}</span>
                        ) : null}
                      </td>
                      <td className="py-2 text-right whitespace-nowrap">
                        {s.recorded && s.status !== "active" && (
                          <Button size="xs" variant="outline" onClick={() => setReplay(s)}>
                            <Play className="h-3.5 w-3.5" /> Replay <span className="text-muted-foreground">{formatBytes(s.recording_bytes)}</span>
                          </Button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Modal>
      {replay && <ReplayDialog session={replay} onClose={() => setReplay(null)} />}
    </>
  );
}

type CastEvent = [number, string, string];

function parseCast(text: string) {
  const lines = text.split("\n").filter(Boolean);
  const header = JSON.parse(lines[0] ?? "{}") as { width?: number; height?: number; title?: string };
  const events: CastEvent[] = [];
  for (const l of lines.slice(1)) {
    try {
      const ev = JSON.parse(l);
      if (Array.isArray(ev) && ev.length >= 3) events.push(ev as CastEvent);
    } catch {
      /* skip partial line */
    }
  }
  return { header, events };
}

const MAX_GAP = 2; // seconds: long idle periods are shortened during replay

function ReplayDialog({ session, onClose }: { session: TerminalSession; onClose: () => void }) {
  const { params } = useScope();
  const rec = useQuery({ queryKey: ["terminal-recording", session.id], queryFn: () => getRecording(session.id, params), staleTime: Infinity, retry: false });
  const cast = useMemo(() => (rec.data ? parseCast(rec.data) : null), [rec.data]);
  const el = useRef<HTMLDivElement>(null);
  const term = useRef<XTerm | null>(null);
  const idx = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<"1" | "2" | "4" | "8">("2");
  const [pos, setPos] = useState(0);
  const total = cast?.events.at(-1)?.[0] ?? 0;

  useEffect(() => {
    if (!cast || !el.current) return;
    let disposed = false;
    (async () => {
      const { Terminal } = await import("@xterm/xterm");
      if (disposed || !el.current) return;
      const t = new Terminal({
        cols: cast.header.width ?? 80,
        rows: cast.header.height ?? 24,
        fontFamily: TERMINAL_FONT,
        fontSize: 13,
        theme: TERMINAL_THEME,
        scrollback: 5000,
        disableStdin: true,
        cursorBlink: false,
      });
      t.open(el.current);
      term.current = t;
      setPlaying(true);
    })();
    return () => {
      disposed = true;
      clearTimeout(timer.current);
      term.current?.dispose();
      term.current = null;
    };
  }, [cast]);

  useEffect(() => {
    clearTimeout(timer.current);
    if (!playing || !cast || !term.current) return;
    const step = () => {
      const t = term.current;
      if (!t) return;
      const evs = cast.events;
      if (idx.current >= evs.length) {
        setPlaying(false);
        return;
      }
      // Write every event due at the same instant in one batch.
      const now = evs[idx.current][0];
      while (idx.current < evs.length && evs[idx.current][0] - now < 0.005) {
        const [, kind, data] = evs[idx.current];
        if (kind === "o") t.write(data);
        else if (kind === "r") {
          const [c, r] = data.split("x").map(Number);
          if (c > 0 && r > 0) t.resize(c, r);
        }
        idx.current++;
      }
      setPos(now);
      if (idx.current < evs.length) {
        const gap = Math.min(evs[idx.current][0] - now, MAX_GAP) / Number(speed);
        timer.current = setTimeout(step, gap * 1000);
      } else setPlaying(false);
    };
    step();
    return () => clearTimeout(timer.current);
  }, [playing, speed, cast]);

  const restart = () => {
    clearTimeout(timer.current);
    term.current?.reset();
    idx.current = 0;
    setPos(0);
    setPlaying(true);
  };
  const download = () => {
    if (!rec.data) return;
    const url = URL.createObjectURL(new Blob([rec.data], { type: "application/x-asciicast" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `${session.id}.cast`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Modal
      open
      onClose={onClose}
      size="xl"
      icon={Play}
      title={`Replay · ${session.username}@${session.server_name}`}
      description={`${session.user} · ${new Date(session.started_at ?? session.created_at).toLocaleString()}`}
      footer={
        <>
          <Button variant="outline" size="sm" className="mr-auto" onClick={download} disabled={!rec.data}>
            <Download className="h-3.5 w-3.5" /> Download .cast
          </Button>
          <span className="text-xs tabular-nums text-muted-foreground">
            {formatDuration(pos)} / {formatDuration(total)}
          </span>
          <Segmented size="xs" value={speed} onChange={setSpeed} options={(["1", "2", "4", "8"] as const).map((s) => ({ id: s, label: `${s}×` }))} />
          <Button variant="outline" size="sm" onClick={restart} disabled={!cast}>
            <RotateCcw className="h-3.5 w-3.5" />
          </Button>
          <Button size="sm" onClick={() => setPlaying((p) => !p)} disabled={!cast || (idx.current >= (cast?.events.length ?? 0) && !playing)}>
            {playing ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
            {playing ? "Pause" : "Play"}
          </Button>
        </>
      }
    >
      {rec.isLoading ? (
        <Skeleton className="h-80" />
      ) : rec.error ? (
        <ErrorBox error={rec.error} />
      ) : (
        <>
          <div className="mb-2 h-1 overflow-hidden rounded bg-muted">
            <div className="h-full bg-primary transition-[width]" style={{ width: `${total ? (pos / total) * 100 : 0}%` }} />
          </div>
          <div className="overflow-auto rounded-lg p-2" style={{ background: TERMINAL_THEME.background }}>
            <div ref={el} />
          </div>
        </>
      )}
    </Modal>
  );
}
