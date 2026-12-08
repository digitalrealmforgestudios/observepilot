"use client";

// Security posture: score per server, failed hardening checks, pending
// (security) updates, SSH brute force, exposed services, image
// vulnerabilities (Trivy) and TLS certificates.

import { useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import type { ColumnDef } from "@tanstack/react-table";
import { Bug, Flame, KeyRound, Lock, PackageCheck, RotateCcw, ShieldAlert, ShieldCheck, Siren } from "lucide-react";
import { PageHeader } from "@/components/layouts/app-shell";
import { MetricPanel, Panel, StatPanel } from "@/components/panels/panel";
import { Gauge } from "@/components/charts/viz";
import { DataTable } from "@/components/tables/data-table";
import { Badge, DefinitionList, EmptyState, ErrorBox, Skeleton, Tabs } from "@/components/ui";
import { useApi } from "@/hooks/use-api";
import { useMetricQuery } from "@/hooks/use-metric-query";
import { timeAgo } from "@/lib/utils";

interface Check {
  id: string;
  title: string;
  category: string;
  severity: string;
  status: string;
  detail?: string;
  remediation?: string;
}
interface Finding extends Check {
  server_id: string;
  hostname: string;
}
interface Vuln {
  server_id: string;
  hostname: string;
  image: string;
  id: string;
  package: string;
  installed?: string;
  fixed?: string;
  severity: string;
  title?: string;
  cvss?: number;
  url?: string;
}
interface SecServer {
  server_id: string;
  hostname: string;
  os?: string;
  score: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  updates: number;
  security_updates: number;
  reboot_required: boolean;
  failed_logins: number;
  firewall_active: boolean;
  vuln_critical: number;
  vuln_high: number;
  collected_at: string;
}
interface Summary {
  servers: number;
  reporting: number;
  average_score: number;
  critical: number;
  high: number;
  medium: number;
  low: number;
  security_updates: number;
  updates: number;
  reboot_required: number;
  failed_logins: number;
  no_firewall: number;
  sensitive_ports: number;
  vuln_critical: number;
  vuln_high: number;
  vulnerable_images: number;
  top_attackers?: { ip: string; count: number; users?: string[] }[];
}
export interface SecurityReport {
  collected_at: string;
  hostname: string;
  platform?: string;
  kernel?: string;
  checks: Check[];
  packages: { manager?: string; upgradable: number; security: number; checked: boolean };
  updates?: { name: string; current?: string; candidate?: string; security?: boolean }[];
  reboot_required: boolean;
  ssh: { installed: boolean; port?: string; permit_root_login?: string; password_authentication?: string; failed_logins: number; window_hours: number; log_source?: string };
  failed_login_sources?: { ip: string; count: number; users?: string[] }[];
  firewall: { tool?: string; active: boolean; rules: number; known: boolean };
  exposed_ports?: { port: number; protocol: string; address: string; process?: string; sensitive?: boolean; service?: string }[];
  privileged_users?: { name: string; uid: number; reason: string }[];
  vulnerabilities: { enabled: boolean; scanner?: string; scanned_at?: string; images?: { image: string; critical: number; high: number; medium: number; low: number; error?: string; top?: Omit<Vuln, "server_id" | "hostname" | "image">[] }[] };
  errors?: string[];
  summary?: { score: number; critical: number; high: number; medium: number; low: number };
}

const SEV_TONE: Record<string, "danger" | "warning" | "info" | "neutral"> = { critical: "danger", high: "danger", medium: "warning", low: "info", unknown: "neutral" };

export function scoreTone(s: number): "success" | "warning" | "danger" {
  return s >= 85 ? "success" : s >= 60 ? "warning" : "danger";
}

function SevBadge({ s }: { s: string }) {
  return <Badge tone={SEV_TONE[s] ?? "neutral"}>{s}</Badge>;
}

type Tab = "servers" | "findings" | "vulnerabilities" | "ssh" | "tls";

export function SecurityView() {
  const router = useRouter();
  const [tab, setTab] = useState<Tab>("servers");
  const summary = useApi<Summary>("/security/summary", {}, { refetchInterval: 60_000 });
  const servers = useApi<SecServer[]>("/security/servers", {}, { refetchInterval: 60_000 });
  const findings = useApi<Finding[]>("/security/findings", {}, { enabled: tab === "findings" });
  const vulns = useApi<Vuln[]>("/security/vulnerabilities", {}, { enabled: tab === "vulnerabilities" });
  const s = summary.data;

  const serverCols = useMemo<ColumnDef<SecServer, unknown>[]>(
    () => [
      { accessorKey: "hostname", header: "Server", cell: ({ row }) => <div><div className="font-medium">{row.original.hostname}</div><div className="text-[11px] text-muted-foreground">{row.original.os}</div></div> },
      { accessorKey: "score", header: "Score", cell: ({ getValue }) => <Badge tone={scoreTone(getValue() as number)}>{getValue() as number}</Badge> },
      {
        id: "findings",
        header: "Findings",
        accessorFn: (r) => r.critical * 1000 + r.high * 100 + r.medium * 10 + r.low,
        cell: ({ row }) => (
          <div className="flex gap-1">
            {row.original.critical > 0 && <Badge tone="danger">{row.original.critical} critical</Badge>}
            {row.original.high > 0 && <Badge tone="danger">{row.original.high} high</Badge>}
            {row.original.medium > 0 && <Badge tone="warning">{row.original.medium} medium</Badge>}
            {row.original.low > 0 && <Badge tone="info">{row.original.low} low</Badge>}
            {row.original.critical + row.original.high + row.original.medium + row.original.low === 0 && <Badge tone="success">none</Badge>}
          </div>
        ),
      },
      { accessorKey: "security_updates", header: "Security updates", cell: ({ row }) => <span className="tabular-nums">{row.original.security_updates} <span className="text-muted-foreground">/ {row.original.updates}</span></span> },
      { id: "vulns", header: "Image CVEs", accessorFn: (r) => r.vuln_critical * 1000 + r.vuln_high, cell: ({ row }) => (row.original.vuln_critical + row.original.vuln_high > 0 ? <span className="tabular-nums text-danger">{row.original.vuln_critical} C · {row.original.vuln_high} H</span> : <span className="text-muted-foreground">—</span>) },
      { accessorKey: "failed_logins", header: "Failed SSH logins", cell: ({ getValue }) => <span className={(getValue() as number) > 100 ? "font-medium text-danger" : "text-muted-foreground"}>{getValue() as number}</span> },
      { accessorKey: "firewall_active", header: "Firewall", cell: ({ getValue }) => (getValue() ? <Badge tone="success">active</Badge> : <Badge tone="danger">off</Badge>) },
      { accessorKey: "reboot_required", header: "Reboot", cell: ({ getValue }) => (getValue() ? <Badge tone="warning">required</Badge> : null) },
      { accessorKey: "collected_at", header: "Report", cell: ({ getValue }) => <span className="text-xs text-muted-foreground">{timeAgo(getValue() as string)}</span> },
    ],
    [],
  );
  const findingCols = useMemo<ColumnDef<Finding, unknown>[]>(
    () => [
      { accessorKey: "severity", header: "Severity", cell: ({ getValue }) => <SevBadge s={getValue() as string} /> },
      { accessorKey: "title", header: "Check", cell: ({ row }) => <div><div className="font-medium">{row.original.title}</div><div className="text-[11px] text-muted-foreground">{row.original.detail}</div></div> },
      { accessorKey: "hostname", header: "Server" },
      { accessorKey: "category", header: "Category", cell: ({ getValue }) => <Badge>{getValue() as string}</Badge> },
      { accessorKey: "remediation", header: "Remediation", cell: ({ getValue }) => <span className="text-xs text-muted-foreground">{getValue() as string}</span> },
    ],
    [],
  );
  const vulnCols = useMemo<ColumnDef<Vuln, unknown>[]>(
    () => [
      { accessorKey: "severity", header: "Severity", cell: ({ getValue }) => <SevBadge s={getValue() as string} /> },
      {
        accessorKey: "id",
        header: "Vulnerability",
        cell: ({ row }) => (
          <div>
            {row.original.url ? (
              <a href={row.original.url} target="_blank" rel="noreferrer" className="font-mono text-xs text-primary hover:underline" onClick={(e) => e.stopPropagation()}>
                {row.original.id}
              </a>
            ) : (
              <span className="font-mono text-xs">{row.original.id}</span>
            )}
            {row.original.title && <div className="max-w-md truncate text-[11px] text-muted-foreground">{row.original.title}</div>}
          </div>
        ),
      },
      { accessorKey: "cvss", header: "CVSS", cell: ({ getValue }) => <span className="tabular-nums">{(getValue() as number) ? (getValue() as number).toFixed(1) : "—"}</span> },
      { accessorKey: "package", header: "Package", cell: ({ row }) => <span className="font-mono text-xs">{row.original.package} <span className="text-muted-foreground">{row.original.installed}</span></span> },
      { accessorKey: "fixed", header: "Fixed in", cell: ({ getValue }) => (getValue() ? <span className="font-mono text-xs text-success">{getValue() as string}</span> : <span className="text-xs text-muted-foreground">no fix</span>) },
      { accessorKey: "image", header: "Image", cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "hostname", header: "Server" },
    ],
    [],
  );

  return (
    <>
      <PageHeader title="Security" icon={ShieldCheck} description="Security posture of every server: hardening checks, pending security updates, SSH brute force, exposed services and container image vulnerabilities." />
      {summary.error && <ErrorBox error={summary.error} className="mb-3" />}
      <div className="mb-4 grid gap-3 md:grid-cols-[220px_minmax(0,1fr)]">
        <Panel title="Posture score" description="Average over reporting servers (100 = no findings)">
          {s ? <Gauge value={s.average_score} max={100} unit={(v) => v.toFixed(0)} thresholds={{ warn: 60, crit: 85 }} height={150} label={`${s.reporting}/${s.servers} servers reporting`} /> : <Skeleton className="h-36" />}
        </Panel>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <StatPanel title="Critical / high findings" icon={ShieldAlert} display={s ? `${s.critical} / ${s.high}` : undefined} color={s && s.critical + s.high > 0 ? "#F2495C" : "#73BF69"} loading={summary.isLoading} onClick={() => setTab("findings")} />
          <StatPanel title="Security updates" icon={PackageCheck} value={s?.security_updates} unit="count" sub={s ? `${s.updates} updates pending` : undefined} color={s?.security_updates ? "#FF9830" : "#73BF69"} loading={summary.isLoading} />
          <StatPanel title="Image vulnerabilities" icon={Bug} display={s ? `${s.vuln_critical} C · ${s.vuln_high} H` : undefined} sub={s ? `${s.vulnerable_images} vulnerable images` : undefined} color={s?.vuln_critical ? "#F2495C" : "#73BF69"} loading={summary.isLoading} onClick={() => setTab("vulnerabilities")} />
          <StatPanel title="Failed SSH logins (24h)" icon={KeyRound} value={s?.failed_logins} unit="count" color={(s?.failed_logins ?? 0) > 500 ? "#F2495C" : undefined} loading={summary.isLoading} onClick={() => setTab("ssh")} />
          <StatPanel title="Without firewall" icon={Flame} value={s?.no_firewall} unit="count" color={s?.no_firewall ? "#F2495C" : "#73BF69"} loading={summary.isLoading} />
          <StatPanel title="Exposed databases / admin ports" icon={Siren} value={s?.sensitive_ports} unit="count" color={s?.sensitive_ports ? "#FF9830" : "#73BF69"} loading={summary.isLoading} />
          <StatPanel title="Reboot required" icon={RotateCcw} value={s?.reboot_required} unit="count" color={s?.reboot_required ? "#FF9830" : undefined} loading={summary.isLoading} />
          <StatPanel title="Medium / low findings" icon={Lock} display={s ? `${s.medium} / ${s.low}` : undefined} loading={summary.isLoading} />
        </div>
      </div>
      <Tabs<Tab>
        className="mb-3"
        value={tab}
        onChange={setTab}
        tabs={[
          { id: "servers", label: "Servers", count: servers.data?.length },
          { id: "findings", label: "Findings" },
          { id: "vulnerabilities", label: "Vulnerabilities" },
          { id: "ssh", label: "SSH brute force" },
          { id: "tls", label: "TLS certificates" },
        ]}
      />
      {tab === "servers" &&
        (servers.isLoading ? (
          <Skeleton className="h-48" />
        ) : (servers.data ?? []).length === 0 ? (
          <EmptyState title="No security reports yet" icon={ShieldCheck}>
            Linux agents send a security report every hour (collector <span className="font-mono">collectors.security</span>). Install Trivy on the server to also scan the images of running containers.
          </EmptyState>
        ) : (
          <div className="panel p-3">
            <DataTable data={servers.data ?? []} columns={serverCols} searchPlaceholder="Filter servers…" initialSort={[{ id: "score", desc: false }]} onRowClick={(r) => router.push(`/infrastructure/${r.server_id}?tab=security`)} />
          </div>
        ))}
      {tab === "findings" && (
        <div className="panel p-3">
          {findings.error && <ErrorBox error={findings.error} />}
          <DataTable data={findings.data ?? []} columns={findingCols} searchPlaceholder="Filter findings…" empty="No failed checks" onRowClick={(r) => router.push(`/infrastructure/${r.server_id}?tab=security`)} />
        </div>
      )}
      {tab === "vulnerabilities" && (
        <div className="panel p-3">
          {vulns.error && <ErrorBox error={vulns.error} />}
          <DataTable data={vulns.data ?? []} columns={vulnCols} searchPlaceholder="Filter CVE, package, image…" empty="No vulnerabilities reported (is Trivy installed on the servers?)" />
        </div>
      )}
      {tab === "ssh" && (
        <div className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_380px]">
          <MetricPanel title="Failed SSH logins (rolling 24h) by server" queries={[{ query: "max by (host_name) (security_ssh_failed_logins)", name: (l: Record<string, string>) => l.host_name }]} unit="count" height={300} />
          <Panel title="Top sources" description="Aggregated over all servers">
            <div className="space-y-1">
              {(s?.top_attackers ?? []).map((a) => (
                <div key={a.ip} className="flex items-center gap-2 text-xs">
                  <span className="font-mono">{a.ip}</span>
                  <span className="truncate text-muted-foreground">{(a.users ?? []).slice(0, 4).join(", ")}</span>
                  <Badge tone="danger" className="ml-auto">{a.count}</Badge>
                </div>
              ))}
              {!s?.top_attackers?.length && <p className="text-xs text-muted-foreground">No failed logins.</p>}
            </div>
          </Panel>
        </div>
      )}
      {tab === "tls" && <TLSCertificates />}
    </>
  );
}

function TLSCertificates() {
  const q = useMetricQuery("min by (probe_name, probe_target) (probe_tls_cert_expiry)", 3600);
  const rows = (q.data?.series ?? [])
    .map((s) => ({ name: s.labels.probe_name, target: s.labels.probe_target, days: (s.points[s.points.length - 1]?.[1] ?? 0) / 86400 }))
    .sort((a, b) => a.days - b.days);
  if (q.error) return <ErrorBox error={q.error} />;
  if (!rows.length)
    return (
      <EmptyState title="No TLS probes" icon={Lock}>
        Add TLS probes to the agent configuration (<span className="font-mono">integrations.probes.tls</span>) to track certificate expiry.
      </EmptyState>
    );
  return (
    <div className="panel divide-y divide-border/60">
      {rows.map((r) => (
        <div key={`${r.name}|${r.target}`} className="flex items-center gap-3 px-3 py-2 text-sm">
          <Lock className="h-4 w-4 text-muted-foreground" />
          <span className="font-medium">{r.name}</span>
          <span className="font-mono text-xs text-muted-foreground">{r.target}</span>
          <Badge className="ml-auto" tone={r.days < 7 ? "danger" : r.days < 21 ? "warning" : "success"}>
            {r.days < 0 ? "expired" : `${Math.floor(r.days)} days`}
          </Badge>
        </div>
      ))}
    </div>
  );
}

/** Security tab of the server detail page. */
export function ServerSecurity({ serverId }: { serverId: string }) {
  const rep = useApi<SecurityReport>(`/security/servers/${serverId}`, {}, { retry: false });
  if (rep.isLoading) return <Skeleton className="h-64" />;
  if (rep.error || !rep.data)
    return (
      <EmptyState title="No security report for this server" icon={ShieldCheck}>
        The agent sends one every hour on Linux (collector <span className="font-mono">collectors.security</span>).
      </EmptyState>
    );
  const r = rep.data;
  const failed = r.checks.filter((c) => c.status === "fail" || c.status === "warn");
  const order = { critical: 0, high: 1, medium: 2, low: 3 } as Record<string, number>;
  return (
    <div className="space-y-3">
      <div className="grid gap-3 lg:grid-cols-[200px_minmax(0,1fr)]">
        <Panel title="Score">
          <Gauge value={r.summary?.score ?? 0} max={100} unit={(v) => v.toFixed(0)} thresholds={{ warn: 60, crit: 85 }} height={140} label={`collected ${timeAgo(r.collected_at)}`} />
        </Panel>
        <Panel title="Overview">
          <DefinitionList
            columns={4}
            items={[
              ["Platform", r.platform],
              ["Kernel", r.kernel],
              ["Firewall", r.firewall.known ? `${r.firewall.tool ?? "—"} ${r.firewall.active ? "active" : "inactive"} (${r.firewall.rules} rules)` : "unknown"],
              ["Reboot required", r.reboot_required ? "yes" : "no"],
              ["Updates", r.packages.checked ? `${r.packages.upgradable} (${r.packages.security} security, ${r.packages.manager})` : "not checked"],
              ["SSH", r.ssh.installed ? `port ${r.ssh.port}, root login ${r.ssh.permit_root_login}, password auth ${r.ssh.password_authentication}` : "not installed"],
              ["Failed SSH logins", `${r.ssh.failed_logins} in ${r.ssh.window_hours}h${r.ssh.log_source ? ` (${r.ssh.log_source})` : ""}`],
              ["Image scan", r.vulnerabilities.enabled ? `${r.vulnerabilities.scanner} · ${r.vulnerabilities.scanned_at ? timeAgo(r.vulnerabilities.scanned_at) : "pending"}` : "Trivy not installed"],
            ]}
          />
        </Panel>
      </div>
      {(r.errors ?? []).length > 0 && (
        <div className="rounded-md border border-warning/30 bg-warning/10 p-3 text-xs text-warning">
          <div className="mb-1 font-medium">Some checks could not run</div>
          <ul className="list-disc pl-5">
            {r.errors!.map((e, i) => (
              <li key={i}>{e}</li>
            ))}
          </ul>
        </div>
      )}
      <Panel title={`Findings (${failed.length})`}>
        <div className="divide-y divide-border/60">
          {[...failed].sort((a, b) => (order[a.severity] ?? 9) - (order[b.severity] ?? 9)).map((c) => (
            <div key={c.id} className="flex items-start gap-3 py-2 text-sm">
              <SevBadge s={c.severity} />
              <div className="min-w-0 flex-1">
                <div className="font-medium">
                  {c.title} {c.status === "warn" && <span className="text-xs text-warning">(warning)</span>}
                </div>
                {c.detail && <div className="text-xs text-muted-foreground">{c.detail}</div>}
                {c.remediation && <div className="mt-0.5 text-xs">→ {c.remediation}</div>}
              </div>
            </div>
          ))}
          {failed.length === 0 && <p className="py-2 text-sm text-success">All checks pass.</p>}
        </div>
        <details className="mt-2 text-xs">
          <summary className="cursor-pointer text-muted-foreground">All {r.checks.length} checks</summary>
          <div className="mt-2 grid gap-1 sm:grid-cols-2">
            {r.checks.map((c) => (
              <div key={c.id} className="flex items-center gap-2">
                <Badge tone={c.status === "pass" ? "success" : c.status === "fail" ? "danger" : c.status === "warn" ? "warning" : "neutral"}>{c.status}</Badge>
                {c.title}
              </div>
            ))}
          </div>
        </details>
      </Panel>
      <div className="grid gap-3 xl:grid-cols-2">
        <Panel title={`Pending updates (${r.packages.upgradable})`}>
          <div className="max-h-72 overflow-y-auto text-xs">
            {(r.updates ?? []).map((u) => (
              <div key={u.name} className="flex items-center gap-2 border-b border-border/50 py-1">
                <span className="font-mono">{u.name}</span>
                {u.security && <Badge tone="danger" className="py-0 text-[10px]">security</Badge>}
                <span className="ml-auto font-mono text-muted-foreground">{u.current ? `${u.current} → ` : ""}{u.candidate}</span>
              </div>
            ))}
            {!r.updates?.length && <p className="text-muted-foreground">{r.packages.checked ? "System is up to date." : "Package manager not supported or not readable."}</p>}
          </div>
        </Panel>
        <Panel title="Exposed on all interfaces">
          <div className="max-h-72 overflow-y-auto text-xs">
            {(r.exposed_ports ?? []).map((p) => (
              <div key={`${p.protocol}/${p.port}`} className="flex items-center gap-2 border-b border-border/50 py-1">
                <span className="w-20 font-mono">{p.protocol}/{p.port}</span>
                <span className="text-muted-foreground">{p.process}</span>
                {p.sensitive && <Badge tone="warning" className="ml-auto py-0 text-[10px]">{p.service}</Badge>}
              </div>
            ))}
            {!r.exposed_ports?.length && <p className="text-muted-foreground">Nothing listens on 0.0.0.0 / ::.</p>}
          </div>
        </Panel>
        <Panel title="Image vulnerabilities">
          <div className="max-h-72 space-y-2 overflow-y-auto text-xs">
            {(r.vulnerabilities.images ?? []).map((img) => (
              <details key={img.image} className="rounded border p-2">
                <summary className="flex cursor-pointer items-center gap-2">
                  <span className="font-mono">{img.image}</span>
                  {img.error ? <Badge tone="warning" className="ml-auto">scan failed</Badge> : (
                    <span className="ml-auto flex gap-1">
                      <Badge tone="danger">{img.critical} C</Badge>
                      <Badge tone="danger">{img.high} H</Badge>
                      <Badge tone="warning">{img.medium} M</Badge>
                    </span>
                  )}
                </summary>
                {img.error && <p className="mt-1 text-warning">{img.error}</p>}
                {(img.top ?? []).map((v) => (
                  <div key={v.id + v.package} className="mt-1 flex items-center gap-2">
                    <SevBadge s={v.severity} />
                    <span className="font-mono">{v.id}</span>
                    <span className="text-muted-foreground">{v.package} {v.installed}</span>
                    <span className="ml-auto font-mono text-success">{v.fixed}</span>
                  </div>
                ))}
              </details>
            ))}
            {!r.vulnerabilities.images?.length && <p className="text-muted-foreground">{r.vulnerabilities.enabled ? "No running containers." : "Install Trivy on this server to scan container images."}</p>}
          </div>
        </Panel>
        <Panel title="Privileged accounts & SSH attackers">
          <div className="space-y-1 text-xs">
            {(r.privileged_users ?? []).map((u) => (
              <div key={u.name + u.reason} className="flex items-center gap-2">
                <span className="font-mono">{u.name}</span>
                <Badge>{u.reason}</Badge>
              </div>
            ))}
            <div className="mt-2 font-medium">Failed login sources</div>
            {(r.failed_login_sources ?? []).slice(0, 10).map((a) => (
              <div key={a.ip} className="flex items-center gap-2">
                <span className="font-mono">{a.ip}</span>
                <span className="truncate text-muted-foreground">{(a.users ?? []).slice(0, 4).join(", ")}</span>
                <Badge tone="danger" className="ml-auto">{a.count}</Badge>
              </div>
            ))}
            {!r.failed_login_sources?.length && <p className="text-muted-foreground">None.</p>}
          </div>
        </Panel>
      </div>
    </div>
  );
}
