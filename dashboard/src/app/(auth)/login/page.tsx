"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { Activity, Boxes, KeyRound, Loader2, LogIn, ScrollText, ShieldCheck, ShipWheel } from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { Logo } from "@/components/layouts/app-shell";
import { Button, ErrorBox, Input } from "@/components/ui";

const FEATURES = [
  { icon: Boxes, title: "Automatic discovery", text: "Hosts, processes, services, ports, Docker and Kubernetes — no manual registration." },
  { icon: Activity, title: "Metrics that explain", text: "Saturation, throughput and capacity dashboards for every server and container." },
  { icon: ScrollText, title: "Logs in context", text: "Search and live-tail logs next to the metrics of the same resource." },
  { icon: ShieldCheck, title: "Secure by default", text: "Outbound-only agents, tenant isolation and single sign-on." },
];

export default function LoginPage() {
  const { ready, authenticated, config, error, login } = useAuth();
  const router = useRouter();
  const [token, setToken] = useState("");
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (ready && authenticated) router.replace("/overview");
  }, [ready, authenticated, router]);

  async function submit(e?: React.FormEvent) {
    e?.preventDefault();
    setErr(undefined);
    setBusy(true);
    try {
      await login(config?.mode === "dev" ? token : undefined);
      if (config?.mode === "dev") router.replace("/overview");
    } catch (ex) {
      setErr((ex as Error).message);
      setBusy(false);
    }
  }

  return (
    <div className="grid min-h-screen lg:grid-cols-[1.1fr_1fr]">
      <div className="relative hidden overflow-hidden bg-sidebar p-12 text-sidebar-foreground lg:flex lg:flex-col">
        <div className="bg-grid absolute inset-0 opacity-[0.35] [mask-image:radial-gradient(ellipse_at_top_left,black,transparent_70%)]" />
        <div className="absolute -left-32 -top-32 h-96 w-96 rounded-full bg-[#5794F2] opacity-25 blur-[120px]" />
        <div className="absolute -bottom-40 right-0 h-96 w-96 rounded-full bg-[#B877D9] opacity-20 blur-[120px]" />
        <div className="relative flex items-center gap-3">
          <Logo className="h-9 w-9" />
          <span className="text-lg font-semibold tracking-tight">ObservePilot</span>
        </div>
        <div className="relative mt-auto max-w-lg">
          <h1 className="text-4xl font-semibold leading-tight tracking-tight">
            Install one agent.
            <br />
            <span className="bg-gradient-to-r from-[#8AB8FF] to-[#D0A5F0] bg-clip-text text-transparent">See everything on the server.</span>
          </h1>
          <p className="mt-4 text-sm leading-relaxed text-sidebar-foreground/65">
            Infrastructure observability for servers, containers and clusters — built on OpenTelemetry, VictoriaMetrics and Loki.
          </p>
          <div className="mt-10 grid grid-cols-2 gap-4">
            {FEATURES.map(({ icon: Icon, title, text }) => (
              <div key={title} className="rounded-xl border border-white/10 bg-white/[0.03] p-4 backdrop-blur">
                <Icon className="h-5 w-5 text-[#8AB8FF]" />
                <div className="mt-2 text-sm font-medium">{title}</div>
                <div className="mt-1 text-xs leading-relaxed text-sidebar-foreground/55">{text}</div>
              </div>
            ))}
          </div>
        </div>
        <div className="relative mt-10 flex items-center gap-2 text-xs text-sidebar-foreground/40">
          <ShipWheel className="h-3.5 w-3.5" /> Linux · macOS · Windows · Docker · Kubernetes
        </div>
      </div>

      <div className="flex items-center justify-center p-6">
        <div className="w-full max-w-sm">
          <div className="mb-8 flex items-center gap-3 lg:hidden">
            <Logo className="h-9 w-9" />
            <span className="text-lg font-semibold">ObservePilot</span>
          </div>
          <h2 className="text-2xl font-semibold tracking-tight">Welcome back</h2>
          <p className="mt-1 text-sm text-muted-foreground">Sign in to your observability workspace.</p>

          <div className="mt-8 space-y-4">
            {error && <ErrorBox error={error} />}
            {!ready && (
              <div className="flex items-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" /> Connecting to the platform…
              </div>
            )}
            {ready && config?.mode === "oidc" && (
              <>
                <Button className="h-11 w-full text-sm" onClick={() => submit()} disabled={busy}>
                  {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <LogIn className="h-4 w-4" />} Sign in with single sign-on
                </Button>
                <p className="text-center text-xs text-muted-foreground">You will be redirected to your organization&apos;s identity provider (Keycloak).</p>
              </>
            )}
            {ready && config?.mode === "dev" && (
              <form onSubmit={submit} className="space-y-3">
                <div className="rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning">Development mode — never use a static token in production.</div>
                <label className="block text-xs font-medium" htmlFor="dev-token">
                  Development token
                </label>
                <div className="relative">
                  <KeyRound className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input id="dev-token" type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="dev-token-…" className="h-11 pl-9" autoFocus />
                </div>
                {err && <ErrorBox error={err} />}
                <Button className="h-11 w-full text-sm" type="submit" disabled={!token || busy}>
                  {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <LogIn className="h-4 w-4" />} Sign in
                </Button>
              </form>
            )}
          </div>
          <p className="mt-12 text-center text-[11px] text-muted-foreground">ObservePilot · open-source infrastructure observability</p>
        </div>
      </div>
    </div>
  );
}
