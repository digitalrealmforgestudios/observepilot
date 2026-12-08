"use client";

// /terminal: the terminal itself lives in the dock at the bottom of every
// page (see terminal-dock.tsx). This page opens the dock — honouring the
// /terminal?server=<id> deep link — and gives access to the session history.

import { useEffect, useRef, useState } from "react";
import { History, PanelBottomOpen, SquareTerminal } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { Button, EmptyState } from "@/components/ui";
import { useScope } from "@/lib/api/scope";
import { SessionHistory } from "./session-history";
import { useTerminalDock } from "./terminal-dock";

export function TerminalView() {
  const dock = useTerminalDock();
  const { me, org } = useScope();
  const role = me?.organizations.find((o) => o.organization_id === org)?.role;
  const canOperate = role === "admin" || role === "owner";
  const [history, setHistory] = useState(false);

  const opened = useRef(false);
  useEffect(() => {
    if (opened.current) return;
    opened.current = true;
    dock.open(new URLSearchParams(window.location.search).get("server") ?? undefined);
  }, [dock]);

  return (
    <>
      <PageHeader
        title="Terminal"
        icon={SquareTerminal}
        description="SSH into your servers from the browser — automatic login, multiple tabs, every session audited and recorded."
        actions={
          canOperate ? (
            <Button variant="outline" size="sm" onClick={() => setHistory(true)}>
              <History className="h-4 w-4" /> Session history
            </Button>
          ) : undefined
        }
      />
      <EmptyState
        title="The terminal is docked at the bottom of every page"
        icon={PanelBottomOpen}
        action={
          dock.state !== "open" ? (
            <Button size="sm" onClick={() => dock.open()}>
              <SquareTerminal className="h-4 w-4" /> Open terminal
            </Button>
          ) : undefined
        }
      >
        Keep working anywhere in the dashboard while your sessions stay connected. Drag the top edge of the terminal to resize it, minimize it to its tab bar, or maximize it to the full window. Closing it ends every
        session.
      </EmptyState>
      <SessionHistory open={history} onClose={() => setHistory(false)} />
    </>
  );
}
