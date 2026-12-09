"use client";

// AI assistant side panel, available on every page. Questions and
// root-cause analyses run on the Platform API (read-only tools in the
// caller's scope); progress is streamed.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { Bot, ChevronDown, ChevronRight, Loader2, RotateCcw, Send, Sparkles, Square, Wrench, X } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { Button, Textarea } from "@/components/ui";
import { api, apiStream } from "@/lib/api/client";
import { useScope } from "@/lib/api/scope";
import { cn } from "@/lib/utils";
import { Markdown } from "./markdown";

export interface AnalyzeTarget {
  kind: "alert" | "trace" | "service" | "exception" | "server";
  id: string;
  label?: string;
}

interface Step {
  type: "tool_call" | "tool_result" | "progress";
  tool?: string;
  input?: string;
  text?: string;
  is_error?: boolean;
}

interface Turn {
  role: "user" | "assistant";
  text: string;
  steps?: Step[];
  error?: string;
  pending?: boolean;
}

interface Ctx {
  open: (opts?: { question?: string; analyze?: AnalyzeTarget }) => void;
  toggle: () => void;
  isOpen: boolean;
  enabled: boolean;
}

const AssistantContext = createContext<Ctx | null>(null);

export function useAssistant(): Ctx {
  const c = useContext(AssistantContext);
  if (!c) throw new Error("useAssistant outside AssistantProvider");
  return c;
}

const SUGGESTIONS = [
  "Are there any problems right now?",
  "Which services have the highest error rate in the last hour?",
  "Why is the slowest service slow?",
  "Which servers are close to running out of disk?",
  "Summarize the security posture and what to fix first.",
  "Which Kubernetes workloads are over-provisioned?",
];

export function AssistantProvider({ children }: { children: React.ReactNode }) {
  const [isOpen, setOpen] = useState(false);
  const [turns, setTurns] = useState<Turn[]>([]);
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);
  const { params } = useScope();
  const status = useQuery({ queryKey: ["assistant-status"], queryFn: () => api<{ enabled: boolean; model: string }>("/assistant/status"), staleTime: 300_000, retry: false });

  const run = useCallback(
    async (question: string | undefined, analyze?: AnalyzeTarget) => {
      if (busy) return;
      const userText = question ?? `Analyze ${analyze?.kind} ${analyze?.label ?? analyze?.id}`;
      const history = turns.filter((t) => !t.error && t.text).map((t) => ({ role: t.role, text: t.text }));
      setTurns((ts) => [...ts, { role: "user", text: userText }, { role: "assistant", text: "", steps: [], pending: true }]);
      setBusy(true);
      const ctl = new AbortController();
      abort.current = ctl;
      const patch = (f: (t: Turn) => Turn) => setTurns((ts) => ts.map((t, i) => (i === ts.length - 1 ? f(t) : t)));
      try {
        await apiStream<{ type: string; tool?: string; input?: string; text?: string; is_error?: boolean }>(
          "/assistant/chat",
          params,
          analyze ? { messages: history, analyze } : { messages: [...history, { role: "user", text: userText }] },
          (e) => {
            if (e.type === "text") patch((t) => ({ ...t, text: e.text ?? "" }));
            else if (e.type === "error") patch((t) => ({ ...t, error: e.text }));
            else if (e.type === "tool_call" || e.type === "tool_result" || e.type === "progress") patch((t) => ({ ...t, steps: [...(t.steps ?? []), e as Step] }));
          },
          ctl.signal,
        );
      } catch (err) {
        if ((err as Error).name !== "AbortError") patch((t) => ({ ...t, error: (err as Error).message }));
      } finally {
        patch((t) => ({ ...t, pending: false }));
        setBusy(false);
        abort.current = null;
      }
    },
    [busy, turns, params],
  );

  const value = useMemo<Ctx>(
    () => ({
      isOpen,
      enabled: !!status.data?.enabled,
      toggle: () => setOpen((o) => !o),
      open: (opts) => {
        setOpen(true);
        if (opts?.question || opts?.analyze) void run(opts.question, opts.analyze);
      },
    }),
    [isOpen, status.data, run],
  );

  return (
    <AssistantContext.Provider value={value}>
      {children}
      {isOpen && (
        <aside className="fixed bottom-0 right-0 top-14 z-[45] flex w-full max-w-[460px] flex-col border-l bg-background shadow-2xl" aria-label="AI assistant">
          <header className="flex h-11 shrink-0 items-center gap-2 border-b px-3">
            <Sparkles className="h-4 w-4 text-primary" />
            <span className="text-sm font-semibold">AI assistant</span>
            {status.data?.model && <span className="rounded bg-muted px-1.5 text-[10px] text-muted-foreground">{status.data.model}</span>}
            <button className="ml-auto rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-40" onClick={() => setTurns([])} disabled={busy || !turns.length} title="New conversation">
              <RotateCcw className="h-4 w-4" />
            </button>
            <button className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground" onClick={() => setOpen(false)} aria-label="Close assistant">
              <X className="h-4 w-4" />
            </button>
          </header>
          <Conversation turns={turns} enabled={status.data?.enabled} loading={status.isLoading} onAsk={(q) => void run(q)} />
          <Composer busy={busy} disabled={!status.data?.enabled} onSend={(q) => void run(q)} onStop={() => abort.current?.abort()} />
        </aside>
      )}
    </AssistantContext.Provider>
  );
}

function Conversation({ turns, enabled, loading, onAsk }: { turns: Turn[]; enabled?: boolean; loading: boolean; onAsk: (q: string) => void }) {
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => {
    end.current?.scrollIntoView({ block: "end" });
  }, [turns]);
  if (!loading && !enabled) {
    return (
      <div className="flex-1 space-y-3 overflow-y-auto p-4 text-sm">
        <div className="rounded-md border border-warning/30 bg-warning/10 p-3 text-warning">The AI assistant is not configured on this platform.</div>
        <p className="text-muted-foreground">
          An administrator sets <span className="font-mono">OPENAPI_HOST</span>, <span className="font-mono">OPENAPI_MODEL</span> and{" "}
          <span className="font-mono">OPENAPI_APIKEY</span> on the Platform API (any OpenAI-compatible API: OpenAI, OpenRouter, LiteLLM, vLLM, Ollama…). Questions and the data the
          assistant reads to answer them (metrics, logs, traces of your scope) are then sent to that provider.
        </p>
      </div>
    );
  }
  return (
    <div className="flex-1 space-y-4 overflow-y-auto p-3">
      {turns.length === 0 && (
        <div className="space-y-3 p-1">
          <p className="text-sm text-muted-foreground">Ask about your infrastructure and applications. The assistant reads metrics, logs, traces, alerts, inventory, security and cost data — it never changes anything.</p>
          <div className="space-y-1.5">
            {SUGGESTIONS.map((s) => (
              <button key={s} onClick={() => onAsk(s)} className="block w-full rounded-md border px-3 py-2 text-left text-xs hover:border-primary/50 hover:bg-muted/50">
                {s}
              </button>
            ))}
          </div>
        </div>
      )}
      {turns.map((t, i) =>
        t.role === "user" ? (
          <div key={i} className="ml-8 rounded-lg bg-primary/10 px-3 py-2 text-[13px]">
            {t.text}
          </div>
        ) : (
          <div key={i} className="flex gap-2">
            <Bot className="mt-1 h-4 w-4 shrink-0 text-primary" />
            <div className="min-w-0 flex-1">
              {(t.steps ?? []).length > 0 && <Steps steps={t.steps!} pending={!!t.pending && !t.text} />}
              {t.text && <Markdown text={t.text} />}
              {t.pending && !t.text && (t.steps ?? []).length === 0 && (
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" /> Thinking…
                </span>
              )}
              {t.error && <div className="mt-2 rounded-md border border-danger/30 bg-danger/10 px-2.5 py-1.5 text-xs text-danger">{t.error}</div>}
            </div>
          </div>
        ),
      )}
      <div ref={end} />
    </div>
  );
}

function Steps({ steps, pending }: { steps: Step[]; pending: boolean }) {
  const [open, setOpen] = useState(false);
  const calls = steps.filter((s) => s.type === "tool_call");
  const lastProgress = [...steps].reverse().find((s) => s.type === "progress");
  return (
    <div className="mb-2 rounded-md border bg-panel-2 text-xs">
      <button className="flex w-full items-center gap-1.5 px-2 py-1.5 text-muted-foreground hover:text-foreground" onClick={() => setOpen((o) => !o)}>
        {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
        {pending ? <Loader2 className="h-3.5 w-3.5 animate-spin text-primary" /> : <Wrench className="h-3.5 w-3.5" />}
        <span>
          {pending ? "Investigating" : "Investigated"} · {calls.length} quer{calls.length === 1 ? "y" : "ies"}
        </span>
        {pending && lastProgress?.text && <span className="ml-1 truncate italic">{lastProgress.text}</span>}
      </button>
      {open && (
        <div className="max-h-72 space-y-1 overflow-y-auto border-t px-2 py-1.5">
          {steps.map((s, i) =>
            s.type === "tool_call" ? (
              <div key={i} className="font-mono text-[11px]">
                <span className="text-primary">{s.tool}</span> <span className="break-all text-muted-foreground">{s.input}</span>
              </div>
            ) : s.type === "tool_result" ? (
              <div key={i} className={cn("break-all pl-3 font-mono text-[10.5px]", s.is_error ? "text-danger" : "text-muted-foreground/80")}>
                → {s.text}
              </div>
            ) : (
              <div key={i} className="italic text-muted-foreground">
                {s.text}
              </div>
            ),
          )}
        </div>
      )}
    </div>
  );
}

function Composer({ busy, disabled, onSend, onStop }: { busy: boolean; disabled: boolean; onSend: (q: string) => void; onStop: () => void }) {
  const [text, setText] = useState("");
  const send = () => {
    const q = text.trim();
    if (!q || busy) return;
    setText("");
    onSend(q);
  };
  return (
    <div className="shrink-0 border-t p-2.5">
      <div className="flex items-end gap-2">
        <Textarea
          rows={2}
          value={text}
          disabled={disabled}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              send();
            }
          }}
          placeholder="Ask about servers, services, errors, costs…"
          className="max-h-40 min-h-[44px] resize-none font-sans text-[13px]"
        />
        {busy ? (
          <Button size="icon" variant="outline" onClick={onStop} aria-label="Stop">
            <Square className="h-4 w-4" />
          </Button>
        ) : (
          <Button size="icon" onClick={send} disabled={disabled || !text.trim()} aria-label="Send">
            <Send className="h-4 w-4" />
          </Button>
        )}
      </div>
      <p className="mt-1 text-[10px] text-muted-foreground">AI answers can be wrong — check the evidence. Read-only: the assistant cannot change anything.</p>
    </div>
  );
}

/** "Analyze with AI" button for alerts, traces, services, exceptions, servers. */
export function AnalyzeButton({ target, size = "sm", label = "Analyze with AI" }: { target: AnalyzeTarget; size?: "xs" | "sm"; label?: string }) {
  const a = useAssistant();
  return (
    <Button
      variant="outline"
      size={size}
      onClick={(e) => {
        e.stopPropagation();
        a.open({ analyze: target });
      }}
      title={a.enabled ? "Root-cause analysis by the AI assistant" : "AI assistant not configured"}
    >
      <Sparkles className="h-3.5 w-3.5 text-primary" /> {label}
    </Button>
  );
}
