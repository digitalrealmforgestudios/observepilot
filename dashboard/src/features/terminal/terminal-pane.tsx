"use client";

// One interactive SSH session rendered with xterm.js (WebGL renderer when
// available). Terminal bytes travel as binary WebSocket frames in both
// directions — no JSON / base64 on the hot path — so typing stays instant.

import { useEffect, useRef } from "react";
import type { Terminal as XTerm } from "@xterm/xterm";
import type { FitAddon } from "@xterm/addon-fit";
import { ApiError, type Query } from "@/lib/api/client";
import { openSession, type TerminalControl } from "@/lib/api/terminal";
import { cn } from "@/lib/utils";

export type PaneStatus = "connecting" | "connected" | "closed" | "error";

export const TERMINAL_THEME = {
  background: "#0b0e14",
  foreground: "#d8dee9",
  cursor: "#8ab8ff",
  cursorAccent: "#0b0e14",
  selectionBackground: "#5794f266",
  black: "#1d2230",
  red: "#f2495c",
  green: "#73bf69",
  yellow: "#fade2a",
  blue: "#5794f2",
  magenta: "#b877d9",
  cyan: "#56c2d6",
  white: "#d8dee9",
  brightBlack: "#5c6370",
  brightRed: "#ff7383",
  brightGreen: "#96d98d",
  brightYellow: "#ffee52",
  brightBlue: "#8ab8ff",
  brightMagenta: "#ca95e5",
  brightCyan: "#8be0ef",
  brightWhite: "#ffffff",
};

export const TERMINAL_FONT = '"JetBrains Mono", "Fira Code", "Cascadia Code", ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace';

const MAX_FRAME = 64 * 1024; // server read limit is 1 MiB; large pastes are chunked

export function TerminalPane({
  serverId,
  label,
  active,
  fontSize,
  scope,
  reconnectKey,
  onStatus,
  onNeedCredential,
}: {
  serverId: string;
  label: string;
  active: boolean;
  fontSize: number;
  scope: Query;
  /** Incrementing it opens a fresh session in the same pane. */
  reconnectKey: number;
  onStatus: (s: PaneStatus, detail?: string) => void;
  onNeedCredential: () => void;
}) {
  const el = useRef<HTMLDivElement>(null);
  const termRef = useRef<XTerm | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const connectRef = useRef<() => void>(() => {});
  const cbs = useRef({ onStatus, onNeedCredential, scope, label });
  cbs.current = { onStatus, onNeedCredential, scope, label };

  // Create the terminal once.
  useEffect(() => {
    let disposed = false;
    let ws: WebSocket | null = null;
    let status: PaneStatus = "connecting";
    let ro: ResizeObserver | null = null;
    let raf = 0;
    const cleanups: (() => void)[] = [];
    const enc = new TextEncoder();

    const setStatus = (s: PaneStatus, detail?: string) => {
      status = s;
      cbs.current.onStatus(s, detail);
    };

    (async () => {
      const [{ Terminal }, { FitAddon }, { WebLinksAddon }] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
        import("@xterm/addon-web-links"),
      ]);
      if (disposed || !el.current) return;
      const term = new Terminal({
        fontFamily: TERMINAL_FONT,
        fontSize,
        lineHeight: 1.15,
        cursorBlink: true,
        cursorStyle: "block",
        scrollback: 10_000,
        theme: TERMINAL_THEME,
        macOptionIsMeta: true,
        rightClickSelectsWord: true,
        smoothScrollDuration: 0,
        allowTransparency: false,
        drawBoldTextInBrightColors: true,
      });
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.loadAddon(new WebLinksAddon());
      term.open(el.current);
      termRef.current = term;
      fitRef.current = fit;

      // GPU renderer: much faster for heavy output (logs, htop, vim).
      try {
        const { WebglAddon } = await import("@xterm/addon-webgl");
        if (!disposed) {
          const webgl = new WebglAddon();
          webgl.onContextLoss(() => webgl.dispose()); // falls back to the DOM renderer
          term.loadAddon(webgl);
        }
      } catch {
        /* WebGL unavailable: DOM renderer */
      }

      const safeFit = () => {
        const node = el.current;
        if (!node || node.clientWidth < 20 || node.clientHeight < 20) return;
        try {
          fit.fit();
        } catch {
          /* not measurable yet */
        }
      };
      safeFit();
      ro = new ResizeObserver(() => {
        cancelAnimationFrame(raf);
        raf = requestAnimationFrame(safeFit);
      });
      ro.observe(el.current);

      const send = (data: string | Uint8Array) => {
        if (!ws || ws.readyState !== WebSocket.OPEN) return false;
        const bytes = typeof data === "string" ? enc.encode(data) : data;
        for (let i = 0; i < bytes.length; i += MAX_FRAME) ws.send(bytes.subarray(i, i + MAX_FRAME));
        return true;
      };

      const d1 = term.onData((d) => {
        if (send(d)) return;
        if ((status === "closed" || status === "error") && d === "\r") connectRef.current();
      });
      const d2 = term.onBinary((d) => {
        const b = new Uint8Array(d.length);
        for (let i = 0; i < d.length; i++) b[i] = d.charCodeAt(i) & 0xff;
        send(b);
      });
      const d3 = term.onResize(({ cols, rows }) => {
        if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "resize", cols, rows }));
      });
      cleanups.push(() => d1.dispose(), () => d2.dispose(), () => d3.dispose());

      // Ctrl+Shift+C / Ctrl+Shift+V copy & paste (Cmd+C / Cmd+V already work on macOS).
      term.attachCustomKeyEventHandler((e) => {
        if (e.type !== "keydown" || !e.ctrlKey || !e.shiftKey) return true;
        if (e.code === "KeyC" && term.hasSelection()) {
          void navigator.clipboard?.writeText(term.getSelection());
          return false;
        }
        if (e.code === "KeyV") {
          void navigator.clipboard?.readText().then((t) => t && term.paste(t));
          return false;
        }
        return true;
      });

      connectRef.current = async () => {
        if (disposed) return;
        if (ws) {
          const old = ws;
          ws = null;
          old.close();
        }
        safeFit();
        setStatus("connecting");
        term.write(`\x1b[90mConnecting to ${cbs.current.label}…\x1b[0m\r\n`);
        let ticket;
        try {
          ticket = await openSession(serverId, term.cols, term.rows, cbs.current.scope);
        } catch (e) {
          const msg = e instanceof Error ? e.message : String(e);
          term.write(`\x1b[31m✗ ${msg}\x1b[0m\r\n`);
          setStatus("error", msg);
          if (e instanceof ApiError && e.status === 409) cbs.current.onNeedCredential();
          return;
        }
        if (disposed) return;
        const sock = new WebSocket(`${ticket.websocket_url}?ticket=${encodeURIComponent(ticket.ticket)}`);
        sock.binaryType = "arraybuffer";
        ws = sock;
        let opened = false;
        let finished = false;
        sock.onopen = () => {
          opened = true;
        };
        sock.onmessage = (ev) => {
          if (ws !== sock) return;
          if (typeof ev.data !== "string") {
            term.write(new Uint8Array(ev.data as ArrayBuffer));
            return;
          }
          let m: TerminalControl;
          try {
            m = JSON.parse(ev.data);
          } catch {
            return;
          }
          if (m.type === "ready") {
            setStatus("connected", `${m.username}@${m.address}`);
            safeFit();
            sock.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
            if (term.element?.closest("[data-active='true']")) term.focus();
          } else if (m.type === "exit") {
            finished = true;
            term.write(`\r\n\x1b[90m[session ended · exit code ${m.code ?? "?"} · press Enter to reconnect]\x1b[0m\r\n`);
            setStatus("closed", `exit ${m.code ?? "?"}`);
          } else if (m.type === "error") {
            finished = true;
            term.write(`\r\n\x1b[31m✗ ${m.message}\x1b[0m\r\n\x1b[90m[press Enter to reconnect]\x1b[0m\r\n`);
            setStatus("error", m.message);
          }
        };
        sock.onclose = (ev) => {
          if (ws !== sock) return;
          ws = null;
          if (finished) return;
          if (!opened) {
            const msg = `cannot open the terminal WebSocket (${ticket.websocket_url.split("/api/")[0]}). Check terminal.websocket_url / http.public_url and that the proxy forwards WebSockets.`;
            term.write(`\x1b[31m✗ ${msg}\x1b[0m\r\n`);
            setStatus("error", msg);
            return;
          }
          term.write(`\r\n\x1b[33m[connection closed${ev.reason ? `: ${ev.reason}` : ""} · press Enter to reconnect]\x1b[0m\r\n`);
          setStatus("closed", "disconnected");
        };
      };
      connectRef.current();
    })();

    return () => {
      disposed = true;
      cancelAnimationFrame(raf);
      ro?.disconnect();
      cleanups.forEach((f) => f());
      if (ws) {
        const s = ws;
        ws = null;
        s.close();
      }
      termRef.current?.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
    // The pane lives as long as its tab; serverId never changes for a tab.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serverId]);

  // Reconnect on demand.
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    connectRef.current();
  }, [reconnectKey]);

  // Font size (zoom).
  useEffect(() => {
    const term = termRef.current;
    if (!term) return;
    term.options.fontSize = fontSize;
    requestAnimationFrame(() => {
      try {
        fitRef.current?.fit();
      } catch {
        /* ignore */
      }
    });
  }, [fontSize]);

  // Focus and refit when the tab becomes visible.
  useEffect(() => {
    if (!active) return;
    const id = requestAnimationFrame(() => {
      try {
        fitRef.current?.fit();
      } catch {
        /* ignore */
      }
      termRef.current?.focus();
    });
    return () => cancelAnimationFrame(id);
  }, [active]);

  return (
    <div
      data-active={active}
      className={cn("absolute inset-0 px-2 pb-1 pt-2", active ? "visible z-10" : "invisible z-0 pointer-events-none")}
      onMouseDown={() => termRef.current?.focus()}
    >
      <div ref={el} className="h-full w-full" />
    </div>
  );
}
