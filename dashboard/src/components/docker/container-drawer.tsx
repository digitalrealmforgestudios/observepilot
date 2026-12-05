"use client";

import { useMemo, useState } from "react";
import { Activity, Box, Braces, Cpu, FileJson, HardDrive, KeyRound, Network, RefreshCw, ScrollText, Shield, Tag, Terminal, X } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { useServerTask } from "@/lib/api/tasks";
import { useTimeRange } from "@/lib/ui-state";
import { MetricPanel, MetricStat, Panel } from "@/components/panels/panel";
import { StatusBadge } from "@/components/infrastructure/status";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { CodeView } from "@/components/code/code-view";
import { Badge, Button, DefinitionList, EmptyState, ErrorBox, Skeleton, Tabs } from "@/components/ui";
import { cn, formatBytes, formatDuration, promEscape, timeAgo } from "@/lib/utils";
import type { DockerInspectResult, Page, Resource, Server } from "@/types/api";

type Tab = "overview" | "inspect" | "logs";

/** Side drawer with live stats, `docker inspect` and logs of one container. */
export function ContainerDrawer({ container: c, serverId, onClose, initialTab = "overview" }: { container: Resource; serverId?: string; onClose: () => void; initialTab?: Tab }) {
  const [tab, setTab] = useState<Tab>(initialTab);
  const servers = useApi<Page<Server>>(serverId ? null : "/servers", { limit: 500 });
  const sid = serverId ?? servers.data?.items.find((s) => s.host_id === c.host_id)?.id;
  const a = c.attributes ?? {};
  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div className="absolute inset-0 bg-black/50 backdrop-blur-[2px]" onClick={onClose} />
      <div className="relative flex h-full w-full max-w-6xl flex-col overflow-y-auto border-l bg-background shadow-2xl">
        <div className="sticky top-0 z-10 border-b bg-background/95 backdrop-blur">
          <div className="flex items-center gap-3 px-5 pt-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg border bg-panel">
              <Box className="h-4 w-4 text-primary" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <span className="truncate font-semibold">{c.name}</span>
                <StatusBadge status={c.state} />
                {a["container.health"] && <StatusBadge status={a["container.health"]} />}
              </div>
              <div className="truncate font-mono text-xs text-muted-foreground">
                {(a["container.id"] ?? "").slice(0, 12)} · {a["container.image.name"]}
              </div>
            </div>
            <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close">
              <X className="h-4 w-4" />
            </Button>
          </div>
          <Tabs
            className="mt-2 border-b-0 px-3"
            value={tab}
            onChange={setTab}
            tabs={[
              { id: "overview", label: "Overview", icon: Activity },
              { id: "inspect", label: "Inspect", icon: Braces },
              { id: "logs", label: "Logs", icon: ScrollText },
            ]}
          />
        </div>
        <div className="space-y-3 p-5">
          {tab === "overview" && <Overview c={c} />}
          {tab === "inspect" && (sid ? <Inspect serverId={sid} container={c} /> : servers.isLoading ? <Skeleton className="h-64" /> : <EmptyState title="Server of this container not found" />)}
          {tab === "logs" && <LogViewer filter={{ container: c.name, source: "docker" }} height={620} />}
        </div>
      </div>
    </div>
  );
}

function Overview({ c }: { c: Resource }) {
  const { rateWindow: w } = useTimeRange();
  const a = c.attributes ?? {};
  const id = promEscape(a["container.id"] ?? "");
  const sel = `{container_id="${id}"}`;
  const g = `ctr-${id.slice(0, 12)}`;
  return (
    <>
      <Panel>
        <DefinitionList
          columns={4}
          items={[
            ["Started", a["container.started_at"] ? `${timeAgo(a["container.started_at"])} (${formatDuration((Date.now() - new Date(a["container.started_at"]).getTime()) / 1000)})` : "—"],
            ["Restarts", a["container.restart_count"] ?? "0"],
            ["Restart policy", a["container.restart_policy"]],
            ["Log driver", a["container.log_driver"]],
            ["Compose", [a["compose.project"], a["compose.service"]].filter(Boolean).join(" / ") || "—"],
            ["Networks", a["container.networks"]],
            ["Ports", a["container.ports"] || "—"],
            ["Runtime", a["container.runtime"]],
          ]}
        />
      </Panel>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <MetricStat title="CPU" query={`sum(container_cpu_utilization${sel})`} unit="percent" thresholds={{ warn: 0.75, crit: 0.9 }} />
        <MetricStat title="Memory" query={`sum(container_memory_usage${sel})`} unit="bytes" color="#B877D9" />
        <MetricStat title="Memory of limit" query={`max(container_memory_utilization${sel})`} unit="percent" thresholds={{ warn: 0.8, crit: 0.95 }} sparkMax={1} />
        <MetricStat title="Processes" query={`max(container_pids_count${sel})`} unit="count" color="#5AC8C8" />
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <MetricPanel title="CPU" queries={[{ query: `sum(container_cpu_utilization${sel})`, name: "cpu" }]} unit="percent" min={0} height={170} group={g} />
        <MetricPanel
          title="Memory"
          queries={[
            { query: `sum(container_memory_usage${sel})`, name: "usage" },
            { query: `max(container_memory_limit${sel})`, name: "limit" },
          ]}
          unit="bytes"
          min={0}
          area={false}
          colors={{ usage: "#B877D9", limit: "#F2495C" }}
          height={170}
          group={g}
        />
        <MetricPanel
          title="Network"
          queries={[
            { query: `sum(rate(container_network_io{container_id="${id}",direction="receive"}[${w}]))`, name: "receive" },
            { query: `sum(rate(container_network_io{container_id="${id}",direction="transmit"}[${w}]))`, name: "transmit" },
          ]}
          unit="bits"
          min={0}
          colors={{ receive: "#73BF69", transmit: "#5794F2" }}
          height={170}
          group={g}
        />
        <MetricPanel
          title="Block I/O"
          queries={[{ query: `sum by (direction) (rate(container_blockio_io${sel}[${w}]))`, name: (l) => l.direction ?? "io" }]}
          unit="bytesRate"
          min={0}
          colors={{ read: "#5AC8C8", write: "#FF9830" }}
          height={170}
          group={g}
        />
      </div>
    </>
  );
}

// ── Inspect ──────────────────────────────────────────────────────────────

type Obj = Record<string, unknown>;
const o = (v: unknown): Obj => (v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {});
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const str = (v: unknown): string => (v === undefined || v === null || v === "" ? "—" : String(v));

function Inspect({ serverId, container }: { serverId: string; container: Resource }) {
  const id = container.attributes?.["container.id"] ?? "";
  const q = useServerTask<DockerInspectResult>(serverId, "docker.inspect", { container_id: id });
  const [raw, setRaw] = useState(false);
  const d = q.data?.inspect;
  const json = useMemo(() => (d ? JSON.stringify(d, null, 2) : ""), [d]);
  if (q.isLoading) return <Skeleton className="h-96" />;
  if (q.error) return <ErrorBox error={q.error} />;
  if (!d) return <EmptyState title="No inspect data" />;

  const state = o(d.State);
  const cfg = o(d.Config);
  const host = o(d.HostConfig);
  const health = o(state.Health);
  const env = arr(cfg.Env).map(String);
  const labels = Object.entries(o(cfg.Labels)).map(([k, v]) => [k, String(v)] as [string, string]);
  const mounts = arr(d.Mounts).map(o);
  const nets: (Obj & { name: string })[] = Object.entries(o(o(d.NetworkSettings).Networks)).map(([name, v]) => ({ ...o(v), name }));
  const ports = Object.entries(o(o(d.NetworkSettings).Ports)).map(([p, b]) => ({ port: p, bindings: arr(b).map(o) }));
  const sec = arr(host.SecurityOpt).map(String);

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        {q.data!.redacted > 0 && (
          <Badge tone="warning">
            <KeyRound className="h-3 w-3" /> {q.data!.redacted} sensitive value{q.data!.redacted > 1 ? "s" : ""} redacted by the agent
          </Badge>
        )}
        <div className="ml-auto flex gap-2">
          <Button size="sm" variant="outline" onClick={() => q.refetch()}>
            <RefreshCw className={cn("h-3.5 w-3.5", q.isFetching && "animate-spin")} /> Refresh
          </Button>
          <Button size="sm" variant={raw ? "subtle" : "outline"} onClick={() => setRaw((r) => !r)}>
            <FileJson className="h-3.5 w-3.5" /> {raw ? "Structured view" : "Raw JSON"}
          </Button>
        </div>
      </div>
      {raw ? (
        <CodeView code={json} filename={`${container.name}-inspect.json`} height={640} />
      ) : (
        <>
          <div className="grid gap-3 lg:grid-cols-2">
            <Panel title="State" icon={Activity}>
              <DefinitionList
                columns={2}
                items={[
                  ["Status", <StatusBadge key="s" status={str(state.Status)} />],
                  ["PID", str(state.Pid)],
                  ["Started", state.StartedAt ? new Date(String(state.StartedAt)).toLocaleString() : "—"],
                  ["Finished", state.FinishedAt && !String(state.FinishedAt).startsWith("0001") ? new Date(String(state.FinishedAt)).toLocaleString() : "—"],
                  ["Exit code", str(state.ExitCode)],
                  ["OOM killed", state.OOMKilled ? <span key="oom" className="text-danger">yes</span> : "no"],
                  ["Restarts", str(d.RestartCount)],
                  ["Health", health.Status ? <StatusBadge key="h" status={String(health.Status)} /> : "no healthcheck"],
                ]}
              />
              {arr(health.Log).length > 0 && (
                <div className="mt-3 space-y-1">
                  <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Last health checks</div>
                  {arr(health.Log)
                    .slice(-3)
                    .map(o)
                    .map((h, i) => (
                      <div key={i} className="flex gap-2 rounded bg-panel-2 px-2 py-1 font-mono text-[11px]">
                        <span className={Number(h.ExitCode) === 0 ? "text-success" : "text-danger"}>exit {str(h.ExitCode)}</span>
                        <span className="truncate text-muted-foreground">{String(h.Output ?? "").trim()}</span>
                      </div>
                    ))}
                </div>
              )}
            </Panel>
            <Panel title="Image & command" icon={Terminal}>
              <DefinitionList
                columns={1}
                items={[
                  ["Image", <span key="i" className="font-mono text-xs">{str(cfg.Image)}</span>],
                  ["Image ID", <span key="id" className="font-mono text-xs">{str(d.Image).replace("sha256:", "").slice(0, 24)}</span>],
                  ["Entrypoint", <span key="e" className="font-mono text-xs">{arr(cfg.Entrypoint).join(" ") || "—"}</span>],
                  ["Command", <span key="c" className="font-mono text-xs">{arr(cfg.Cmd).join(" ") || "—"}</span>],
                  ["Working dir / user", `${str(cfg.WorkingDir)} · ${str(cfg.User) === "—" ? "root (default)" : str(cfg.User)}`],
                  ["Created", d.Created ? new Date(String(d.Created)).toLocaleString() : "—"],
                ]}
              />
            </Panel>
          </div>

          <Panel title={`Environment (${env.length})`} icon={KeyRound} description="Values of sensitive-looking variables are redacted on the agent.">
            {env.length === 0 ? (
              <p className="text-sm text-muted-foreground">No environment variables.</p>
            ) : (
              <div className="grid gap-x-6 gap-y-1 font-mono text-[12px] md:grid-cols-2">
                {env.map((e) => {
                  const [k, ...rest] = e.split("=");
                  const v = rest.join("=");
                  return (
                    <div key={e} className="flex min-w-0 gap-2 border-b border-border/40 py-1">
                      <span className="shrink-0 text-[#8AB8FF]">{k}</span>
                      <span className={cn("truncate", v.includes("••••") ? "text-warning" : "text-muted-foreground")} title={v}>
                        {v || '""'}
                      </span>
                    </div>
                  );
                })}
              </div>
            )}
          </Panel>

          <div className="grid gap-3 lg:grid-cols-2">
            <Panel title={`Ports (${ports.length})`} icon={Network}>
              {ports.length === 0 ? (
                <p className="text-sm text-muted-foreground">No exposed ports.</p>
              ) : (
                <div className="space-y-1.5">
                  {ports.map((p) => (
                    <div key={p.port} className="flex flex-wrap items-center gap-2 text-xs">
                      <Badge tone="info">{p.port}</Badge>
                      {p.bindings.length === 0 ? (
                        <span className="text-muted-foreground">exposed only (not published)</span>
                      ) : (
                        p.bindings.map((b, i) => (
                          <span key={i} className="font-mono">
                            → {str(b.HostIp) === "—" ? "0.0.0.0" : String(b.HostIp)}:{str(b.HostPort)}
                          </span>
                        ))
                      )}
                    </div>
                  ))}
                </div>
              )}
            </Panel>
            <Panel title={`Networks (${nets.length})`} icon={Network}>
              <div className="space-y-2">
                {nets.map((n) => (
                  <div key={n.name} className="rounded-md border border-border/60 bg-panel-2 px-3 py-2 text-xs">
                    <div className="font-medium">{n.name}</div>
                    <div className="mt-0.5 grid grid-cols-2 gap-x-3 font-mono text-[11px] text-muted-foreground">
                      <span>ip {str(n.IPAddress)}</span>
                      <span>gw {str(n.Gateway)}</span>
                      <span>mac {str(n.MacAddress)}</span>
                      <span>aliases {arr(n.Aliases).join(", ") || "—"}</span>
                    </div>
                  </div>
                ))}
              </div>
            </Panel>
          </div>

          <Panel title={`Mounts (${mounts.length})`} icon={HardDrive}>
            {mounts.length === 0 ? (
              <p className="text-sm text-muted-foreground">No mounts.</p>
            ) : (
              <table className="w-full text-xs">
                <thead className="text-left text-[11px] uppercase tracking-wider text-muted-foreground">
                  <tr>
                    <th className="py-1 pr-3 font-medium">Type</th>
                    <th className="py-1 pr-3 font-medium">Source</th>
                    <th className="py-1 pr-3 font-medium">Destination</th>
                    <th className="py-1 font-medium">Mode</th>
                  </tr>
                </thead>
                <tbody>
                  {mounts.map((m, i) => (
                    <tr key={i} className="border-t border-border/50">
                      <td className="py-1.5 pr-3">
                        <Badge tone={m.Type === "bind" ? "warning" : "info"}>{str(m.Type)}</Badge>
                      </td>
                      <td className="max-w-xs truncate py-1.5 pr-3 font-mono" title={str(m.Source)}>
                        {str(m.Name ?? m.Source)}
                      </td>
                      <td className="py-1.5 pr-3 font-mono">{str(m.Destination)}</td>
                      <td className="py-1.5">{m.RW ? "read-write" : <span className="text-success">read-only</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </Panel>

          <div className="grid gap-3 lg:grid-cols-2">
            <Panel title="Resources & security" icon={Shield}>
              <DefinitionList
                columns={2}
                items={[
                  ["CPU limit", host.NanoCpus ? `${Number(host.NanoCpus) / 1e9} cores` : host.CpuQuota ? `${Number(host.CpuQuota) / Number(host.CpuPeriod || 100000)} cores` : "unlimited"],
                  ["Memory limit", host.Memory ? formatBytes(Number(host.Memory)) : "unlimited"],
                  ["Restart policy", `${str(o(host.RestartPolicy).Name)}${o(host.RestartPolicy).MaximumRetryCount ? ` (max ${o(host.RestartPolicy).MaximumRetryCount})` : ""}`],
                  ["Network mode", str(host.NetworkMode)],
                  ["Privileged", host.Privileged ? <span key="p" className="font-medium text-danger">yes</span> : "no"],
                  ["Read-only rootfs", host.ReadonlyRootfs ? "yes" : "no"],
                  ["Cap add", arr(host.CapAdd).join(", ") || "—"],
                  ["Cap drop", arr(host.CapDrop).join(", ") || "—"],
                  ["Security opts", sec.join(", ") || "—"],
                  ["PID / IPC mode", `${str(host.PidMode)} / ${str(host.IpcMode)}`],
                ]}
              />
            </Panel>
            <Panel title={`Labels (${labels.length})`} icon={Tag}>
              {labels.length === 0 ? (
                <p className="text-sm text-muted-foreground">No labels.</p>
              ) : (
                <div className="max-h-72 space-y-1 overflow-y-auto font-mono text-[11px]">
                  {labels.map(([k, v]) => (
                    <div key={k} className="flex min-w-0 gap-2 border-b border-border/40 py-0.5">
                      <span className="shrink-0 text-[#8AB8FF]">{k}</span>
                      <span className="truncate text-muted-foreground" title={v}>
                        {v}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </Panel>
          </div>
          <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
            <Cpu className="h-3 w-3" /> Fetched live from the Docker Engine by the agent over the control stream.
          </p>
        </>
      )}
    </div>
  );
}
