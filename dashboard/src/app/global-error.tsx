"use client";

import "@/styles/globals.css";
import { RotateCcw, ServerCrash } from "lucide-react";

export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return (
    <html lang="en" data-theme="dark">
      <body className="antialiased">
        <div className="flex min-h-screen items-center justify-center p-6">
          <div className="max-w-md text-center">
            <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-2xl border border-danger/30 bg-danger/10">
              <ServerCrash className="h-7 w-7 text-danger" />
            </div>
            <h1 className="mt-5 text-xl font-semibold">ObservePilot failed to load</h1>
            <p className="mt-2 break-words text-sm text-muted-foreground">{error.message || "An unexpected error occurred."}</p>
            {error.digest && <p className="mt-1 font-mono text-[11px] text-muted-foreground">ref {error.digest}</p>}
            <button onClick={reset} className="mt-6 inline-flex h-9 items-center gap-2 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground hover:bg-primary/90">
              <RotateCcw className="h-4 w-4" /> Reload
            </button>
          </div>
        </div>
      </body>
    </html>
  );
}
