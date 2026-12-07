"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, FileKey, KeyRound, Loader2, Network, PlugZap, ShieldCheck, Trash2, XCircle } from "lucide-react";
import { Button, ErrorBox, Input, Modal, Segmented, Skeleton, Textarea } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useScope } from "@/lib/api/scope";
import { deleteCredential, getCredential, putCredential, testCredential, type PutTerminalCredential, type TestCredentialResult } from "@/lib/api/terminal";
import { cn } from "@/lib/utils";
import type { Page, Resource, Server } from "@/types/api";

type AuthType = PutTerminalCredential["auth_type"];

interface FormState {
  host: string;
  port: string; // kept as text so the field can be cleared while typing
  username: string;
  auth_type: AuthType;
  password: string;
  private_key: string;
  passphrase: string;
}

const EMPTY: FormState = { host: "", port: "22", username: "root", auth_type: "password", password: "", private_key: "", passphrase: "" };

/** Addresses discovered by the agent on the server's interfaces (LAN, VPN…). */
function useDiscoveredAddresses(serverId?: string) {
  const res = useApi<Page<Resource>>(serverId ? `/servers/${serverId}/resources` : null, { type: "network_interface", limit: 200 }, { retry: false, staleTime: 60_000 });
  return useMemo(() => {
    const out: { ip: string; iface: string }[] = [];
    const seen = new Set<string>();
    for (const r of res.data?.items ?? []) {
      if (r.state === "inactive") continue;
      for (const raw of (r.attributes?.addresses ?? "").split(",")) {
        const ip = raw.trim().split("/")[0];
        if (!ip || seen.has(ip)) continue;
        if (ip.startsWith("127.") || ip === "::1" || ip.toLowerCase().startsWith("fe80:")) continue; // loopback / link-local
        seen.add(ip);
        out.push({ ip, iface: r.name });
      }
    }
    // IPv4 first, then IPv6.
    return out.sort((a, b) => Number(a.ip.includes(":")) - Number(b.ip.includes(":")));
  }, [res.data]);
}

/** Per-server SSH login used for automatic terminal login. Secrets are
 * write-only: they are encrypted by the Platform API and never shown again. */
export function SshSettingsDialog({ server, onClose, onSaved }: { server: Server | null; onClose: () => void; onSaved?: (server: Server) => void }) {
  const { params } = useScope();
  const qc = useQueryClient();
  const cred = useQuery({
    queryKey: ["terminal-credential", server?.id],
    queryFn: () => getCredential(server!.id, params),
    enabled: !!server,
    retry: false,
  });
  const addresses = useDiscoveredAddresses(server?.id);
  const [form, setForm] = useState<FormState>(EMPTY);
  const [resetHostKey, setResetHostKey] = useState(false);
  const [test, setTest] = useState<TestCredentialResult | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!server || !cred.data) return;
    const c = cred.data;
    setForm({
      ...EMPTY,
      host: c.host || server.hostname || server.name,
      port: String(c.port || 22),
      username: c.username || "root",
      auth_type: c.auth_type || "password",
    });
    setResetHostKey(false);
    setTest(null);
  }, [server, cred.data]);

  const configured = !!cred.data?.configured;
  const authChanged = configured && cred.data?.auth_type !== form.auth_type;
  const needSecret = !configured || authChanged;
  const hasSecret = form.auth_type === "password" ? !!form.password : !!form.private_key.trim();
  const port = form.port.trim() === "" ? 22 : Number(form.port);
  const portValid = Number.isInteger(port) && port >= 1 && port <= 65535;
  const valid = !!form.host.trim() && !!form.username.trim() && portValid && (!needSecret || hasSecret);

  const body = (): PutTerminalCredential => ({
    host: form.host.trim(),
    port,
    username: form.username.trim(),
    auth_type: form.auth_type,
    ...(form.auth_type === "password" ? { password: form.password || undefined } : { private_key: form.private_key || undefined, passphrase: form.passphrase || undefined }),
    reset_host_key: resetHostKey,
  });

  const save = useMutation({
    mutationFn: () => putCredential(server!.id, body(), params),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["terminal-credential", server?.id] });
      qc.invalidateQueries({ queryKey: ["/terminal/credentials"] });
      onSaved?.(server!);
      onClose();
    },
  });
  const tester = useMutation({
    mutationFn: () => testCredential(server!.id, body(), params),
    onMutate: () => setTest(null),
    onSuccess: setTest,
  });
  const remove = useMutation({
    mutationFn: () => deleteCredential(server!.id, params),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["terminal-credential", server?.id] });
      qc.invalidateQueries({ queryKey: ["/terminal/credentials"] });
      onClose();
    },
  });

  const set = (patch: Partial<FormState>) => {
    setForm((f) => ({ ...f, ...patch }));
    setTest(null);
  };

  const loadKeyFile = async (file?: File) => {
    if (!file) return;
    if (file.size > 64 * 1024) {
      setTest({ ok: false, stage: "validate", message: "That file is too large to be an SSH private key.", address: "", latency_ms: 0 });
      return;
    }
    set({ private_key: (await file.text()).trim() });
  };

  return (
    <Modal
      open={!!server}
      onClose={onClose}
      icon={KeyRound}
      title={`SSH login · ${server?.name ?? ""}`}
      description="Used to log in automatically when you open a terminal. Stored encrypted on the platform; never shown again."
      footer={
        <>
          {configured && (
            <Button variant="ghost" className="mr-auto text-danger hover:text-danger" onClick={() => remove.mutate()} disabled={remove.isPending}>
              <Trash2 className="h-4 w-4" /> Remove
            </Button>
          )}
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="outline" onClick={() => tester.mutate()} disabled={!valid || tester.isPending}>
            {tester.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <PlugZap className="h-4 w-4" />}
            Test connection
          </Button>
          <Button onClick={() => save.mutate()} disabled={!valid || save.isPending}>
            {save.isPending ? "Saving…" : configured ? "Save" : "Save & connect"}
          </Button>
        </>
      }
    >
      {cred.isLoading ? (
        <Skeleton className="h-60" />
      ) : cred.error ? (
        <ErrorBox error={cred.error} />
      ) : (
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (valid) save.mutate();
          }}
        >
          <div className="grid grid-cols-[1fr_110px] gap-3">
            <Field label="Host / IP address">
              <Input value={form.host} onChange={(e) => set({ host: e.target.value })} placeholder="10.8.0.12 · 192.168.1.20 · db.internal" autoFocus spellCheck={false} />
            </Field>
            <Field label="SSH port">
              <Input
                inputMode="numeric"
                value={form.port}
                onChange={(e) => set({ port: e.target.value.replace(/[^0-9]/g, "").slice(0, 5) })}
                placeholder="22"
                className={cn(!portValid && "border-danger/60")}
              />
            </Field>
          </div>
          {addresses.length > 0 && (
            <div className="-mt-2 flex flex-wrap items-center gap-1.5 text-[11px]">
              <span className="flex items-center gap-1 text-muted-foreground">
                <Network className="h-3 w-3" /> Discovered on this server:
              </span>
              {addresses.slice(0, 8).map((a) => (
                <button
                  type="button"
                  key={a.ip}
                  onClick={() => set({ host: a.ip })}
                  className={cn(
                    "rounded-full border px-2 py-0.5 font-mono transition-colors hover:border-primary/50 hover:text-foreground",
                    form.host.trim() === a.ip ? "border-primary/60 bg-primary/10 text-primary" : "text-muted-foreground",
                  )}
                  title={`Use ${a.ip} (${a.iface})`}
                >
                  {a.ip} <span className="font-sans opacity-60">{a.iface}</span>
                </button>
              ))}
            </div>
          )}
          <p className="-mt-1 text-[11px] leading-relaxed text-muted-foreground">
            Public, private (LAN) and VPN addresses all work — the Platform API host connects directly, so it only needs a route to this address and port (same
            network, VPN, peering…). Use <span className="font-medium text-foreground">Test connection</span> to check.
          </p>
          <Field label="Username">
            <Input value={form.username} onChange={(e) => set({ username: e.target.value })} autoComplete="off" spellCheck={false} placeholder="root / ubuntu / deploy" />
          </Field>
          <Field label="Authentication">
            <Segmented
              value={form.auth_type}
              onChange={(v) => set({ auth_type: v })}
              options={[
                { id: "password", label: "Username & password" },
                { id: "key", label: "Username & private key" },
              ]}
            />
          </Field>
          {form.auth_type === "password" ? (
            <Field label="Password" hint={!needSecret ? "Leave empty to keep the stored password." : undefined}>
              <Input type="password" value={form.password} onChange={(e) => set({ password: e.target.value })} autoComplete="new-password" placeholder={!needSecret ? "••••••••  (unchanged)" : ""} />
            </Field>
          ) : (
            <>
              <Field
                label="Private key (OpenSSH / PEM: ed25519, RSA, ECDSA)"
                hint={!needSecret ? "Leave empty to keep the stored key." : undefined}
                action={
                  <button type="button" onClick={() => fileRef.current?.click()} className="flex items-center gap-1 text-[11px] font-medium text-primary hover:underline">
                    <FileKey className="h-3 w-3" /> Load from file
                  </button>
                }
              >
                <Textarea
                  rows={6}
                  value={form.private_key}
                  onChange={(e) => set({ private_key: e.target.value })}
                  placeholder={!needSecret ? "(unchanged)" : "-----BEGIN OPENSSH PRIVATE KEY-----\n…\n-----END OPENSSH PRIVATE KEY-----"}
                  spellCheck={false}
                />
                <input
                  ref={fileRef}
                  type="file"
                  className="hidden"
                  onChange={(e) => {
                    void loadKeyFile(e.target.files?.[0]);
                    e.target.value = "";
                  }}
                />
              </Field>
              <Field label="Passphrase (only if the key is encrypted)">
                <Input type="password" value={form.passphrase} onChange={(e) => set({ passphrase: e.target.value })} autoComplete="new-password" />
              </Field>
            </>
          )}
          {configured && cred.data?.host_key_fingerprint && (
            <div className="rounded-lg border bg-panel-2 px-3 py-2.5 text-xs">
              <div className="flex items-center gap-1.5 font-medium">
                <ShieldCheck className="h-3.5 w-3.5 text-success" /> Pinned host key
              </div>
              <div className="mt-1 break-all font-mono text-muted-foreground">{cred.data.host_key_fingerprint}</div>
              <label className="mt-2 flex items-center gap-2 text-muted-foreground">
                <input type="checkbox" checked={resetHostKey} onChange={(e) => setResetHostKey(e.target.checked)} />
                Reset (only if the server was reinstalled or its SSH host key was rotated)
              </label>
            </div>
          )}
          {test && <TestResult result={test} />}
          {tester.error && <ErrorBox error={tester.error} />}
          {save.error && <ErrorBox error={save.error} />}
          {remove.error && <ErrorBox error={remove.error} />}
          <button type="submit" className="hidden" />
        </form>
      )}
    </Modal>
  );
}

const STAGE_HINT: Record<TestCredentialResult["stage"], string> = {
  ok: "",
  validate: "Check the fields above.",
  connect: "The Platform API host has no route to this address / port, or a firewall blocks it. Check the VPN / network between them and that SSH listens on this port.",
  host_key: "The server presented a different host key than the pinned one.",
  auth: "The server is reachable, but it rejected the login.",
};

function TestResult({ result }: { result: TestCredentialResult }) {
  return (
    <div className={cn("rounded-lg border px-3 py-2.5 text-xs", result.ok ? "border-success/30 bg-success/10" : "border-danger/30 bg-danger/10")}>
      <div className={cn("flex items-center gap-1.5 font-medium", result.ok ? "text-success" : "text-danger")}>
        {result.ok ? <CheckCircle2 className="h-3.5 w-3.5" /> : <XCircle className="h-3.5 w-3.5" />}
        {result.ok ? `Connection OK · ${result.latency_ms} ms` : "Connection failed"}
      </div>
      <div className="mt-1 break-words text-foreground/80">{result.message}</div>
      {!result.ok && STAGE_HINT[result.stage] && <div className="mt-1 text-muted-foreground">{STAGE_HINT[result.stage]}</div>}
      {result.host_key_fingerprint && (
        <div className="mt-1 break-all font-mono text-[11px] text-muted-foreground">host key {result.host_key_fingerprint}</div>
      )}
    </div>
  );
}

function Field({ label, hint, action, children }: { label: string; hint?: string; action?: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="block">
      <div className="mb-1 flex items-center justify-between">
        <span className="text-xs font-medium text-muted-foreground">{label}</span>
        {action}
      </div>
      {children}
      {hint && <span className="mt-1 block text-[11px] text-muted-foreground">{hint}</span>}
    </div>
  );
}
