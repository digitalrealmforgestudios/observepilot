"use client";

import Link from "next/link";
import { useEffect } from "react";
import { LayoutDashboard, RotateCcw, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui";

/** Error boundary for dashboard pages: the shell (sidebar, top bar) stays usable. */
export default function DashboardError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  useEffect(() => {
    console.error(error);
  }, [error]);
  return (
    <div className="flex min-h-[60vh] items-center justify-center">
      <div className="panel max-w-lg p-8 text-center">
        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-xl border border-danger/30 bg-danger/10">
          <TriangleAlert className="h-6 w-6 text-danger" />
        </div>
        <h2 className="mt-4 text-lg font-semibold">This page hit an error</h2>
        <p className="mt-2 break-words text-sm text-muted-foreground">{error.message || "Something went wrong while rendering this view."}</p>
        {error.digest && <p className="mt-1 font-mono text-[11px] text-muted-foreground">ref {error.digest}</p>}
        <div className="mt-6 flex justify-center gap-2">
          <Button onClick={reset}>
            <RotateCcw className="h-4 w-4" /> Try again
          </Button>
          <Link href="/overview" className="inline-flex h-9 items-center gap-2 rounded-md border border-border bg-panel px-4 text-sm font-medium hover:bg-muted">
            <LayoutDashboard className="h-4 w-4" /> Overview
          </Link>
        </div>
      </div>
    </div>
  );
}
