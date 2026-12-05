"use client";

// Read-only code viewer (YAML / JSON) with line numbers, search highlight,
// copy and download; a line-numbered editor; and a unified line diff.

import { useMemo, useState } from "react";
import { Check, Copy, Download, Search } from "lucide-react";
import { cn } from "@/lib/utils";

export function CodeView({ code, filename = "object.yaml", height = 480, className }: { code: string; filename?: string; height?: number; className?: string }) {
  const [query, setQuery] = useState("");
  const [copied, setCopied] = useState(false);
  const lines = useMemo(() => code.replace(/\n$/, "").split("\n"), [code]);
  const matches = query ? lines.filter((l) => l.toLowerCase().includes(query.toLowerCase())).length : 0;
  return (
    <div className={cn("overflow-hidden rounded-lg border border-border bg-[#0b0d12]", className)}>
      <div className="flex items-center gap-2 border-b border-white/10 px-2 py-1.5">
        <div className="relative w-56">
          <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-white/40" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Find…"
            className="h-7 w-full rounded border border-white/10 bg-white/5 pl-7 pr-2 text-xs text-white/90 outline-none placeholder:text-white/30 focus:border-[#5794F2]/60"
          />
        </div>
        {query && <span className="text-[11px] text-white/50">{matches} lines</span>}
        <span className="ml-auto text-[11px] text-white/40">{lines.length} lines</span>
        <button
          onClick={() => {
            navigator.clipboard?.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          }}
          className="rounded p-1.5 text-white/60 hover:bg-white/10 hover:text-white"
          aria-label="Copy"
          title="Copy"
        >
          {copied ? <Check className="h-3.5 w-3.5 text-success" /> : <Copy className="h-3.5 w-3.5" />}
        </button>
        <button onClick={() => download(code, filename)} className="rounded p-1.5 text-white/60 hover:bg-white/10 hover:text-white" aria-label="Download" title="Download">
          <Download className="h-3.5 w-3.5" />
        </button>
      </div>
      <div className="overflow-auto font-mono text-[12px] leading-5" style={{ maxHeight: height }}>
        <table className="w-full border-collapse">
          <tbody>
            {lines.map((l, i) => {
              const hit = query && l.toLowerCase().includes(query.toLowerCase());
              return (
                <tr key={i} className={hit ? "bg-[#F2CC0C]/15" : undefined}>
                  <td className="sticky left-0 w-10 select-none bg-[#0b0d12] pr-3 text-right align-top text-white/25">{i + 1}</td>
                  <td className="whitespace-pre pr-4 text-[#c9d1d9]">{colorize(l)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/** Minimal YAML / JSON syntax colouring (keys, strings, numbers, comments, redactions). */
function colorize(line: string): React.ReactNode {
  if (/^\s*#/.test(line)) return <span className="text-white/35">{line}</span>;
  const m = /^(\s*-?\s*)("?[A-Za-z0-9_./@-]+"?)(\s*:\s?)(.*)$/.exec(line);
  const value = (v: string) =>
    v.includes("••••") ? (
      <span className="rounded bg-[#F2495C]/15 text-[#FF7383]">{v}</span>
    ) : /^["'].*["'],?$/.test(v) ? (
      <span className="text-[#96D98D]">{v}</span>
    ) : /^-?\d+(\.\d+)?,?$/.test(v) || /^(true|false|null),?$/.test(v) ? (
      <span className="text-[#FF9830]">{v}</span>
    ) : (
      <span>{v}</span>
    );
  if (m) {
    return (
      <>
        {m[1]}
        <span className="text-[#8AB8FF]">{m[2]}</span>
        {m[3]}
        {value(m[4])}
      </>
    );
  }
  return value(line);
}

export function download(text: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

/** Line-numbered textarea editor. */
export function CodeEditor({ value, onChange, height = 420, invalid }: { value: string; onChange: (v: string) => void; height?: number; invalid?: boolean }) {
  const lines = value.split("\n").length;
  return (
    <div className={cn("flex overflow-hidden rounded-lg border bg-[#0b0d12]", invalid ? "border-danger/60" : "border-border")} style={{ height }}>
      <div className="select-none overflow-hidden border-r border-white/10 py-2 pl-2 pr-2 text-right font-mono text-[12px] leading-5 text-white/25" aria-hidden>
        {Array.from({ length: lines }, (_, i) => (
          <div key={i}>{i + 1}</div>
        ))}
      </div>
      <textarea
        value={value}
        onChange={(e) => onChange(e.target.value)}
        spellCheck={false}
        onScroll={(e) => {
          const gutter = e.currentTarget.previousElementSibling as HTMLElement | null;
          if (gutter) gutter.scrollTop = e.currentTarget.scrollTop;
        }}
        onKeyDown={(e) => {
          if (e.key === "Tab") {
            e.preventDefault();
            const t = e.currentTarget;
            const s = t.selectionStart;
            onChange(value.slice(0, s) + "  " + value.slice(t.selectionEnd));
            requestAnimationFrame(() => (t.selectionStart = t.selectionEnd = s + 2));
          }
        }}
        className="h-full flex-1 resize-none bg-transparent p-2 font-mono text-[12px] leading-5 text-[#c9d1d9] outline-none"
        aria-label="YAML editor"
      />
    </div>
  );
}

type DiffLine = { kind: " " | "+" | "-"; text: string };

/** Unified line diff (LCS); fine for manifests of a few thousand lines. */
export function diffLines(a: string, b: string): DiffLine[] {
  const x = a.replace(/\n$/, "").split("\n");
  const y = b.replace(/\n$/, "").split("\n");
  if (x.length * y.length > 4_000_000) return [...x.map((t) => ({ kind: "-" as const, text: t })), ...y.map((t) => ({ kind: "+" as const, text: t }))];
  const n = x.length;
  const m = y.length;
  const dp: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) dp[i][j] = x[i] === y[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (x[i] === y[j]) {
      out.push({ kind: " ", text: x[i] });
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) out.push({ kind: "-", text: x[i++] });
    else out.push({ kind: "+", text: y[j++] });
  }
  while (i < n) out.push({ kind: "-", text: x[i++] });
  while (j < m) out.push({ kind: "+", text: y[j++] });
  return out;
}

export function DiffView({ before, after, height = 420 }: { before: string; after: string; height?: number }) {
  const lines = useMemo(() => diffLines(before, after), [before, after]);
  const added = lines.filter((l) => l.kind === "+").length;
  const removed = lines.filter((l) => l.kind === "-").length;
  return (
    <div className="overflow-hidden rounded-lg border border-border bg-[#0b0d12]">
      <div className="flex gap-3 border-b border-white/10 px-3 py-1.5 text-[11px]">
        <span className="text-[#73BF69]">+{added}</span>
        <span className="text-[#F2495C]">−{removed}</span>
        {added + removed === 0 && <span className="text-white/50">no changes</span>}
      </div>
      <div className="overflow-auto font-mono text-[12px] leading-5" style={{ maxHeight: height }}>
        {lines.map((l, i) => (
          <div
            key={i}
            className={cn(
              "whitespace-pre px-3",
              l.kind === "+" && "bg-[#73BF69]/12 text-[#96D98D]",
              l.kind === "-" && "bg-[#F2495C]/12 text-[#FF7383]",
              l.kind === " " && "text-[#c9d1d9]/70",
            )}
          >
            {l.kind} {l.text}
          </div>
        ))}
      </div>
    </div>
  );
}
