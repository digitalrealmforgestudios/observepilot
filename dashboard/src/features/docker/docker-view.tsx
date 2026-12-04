"use client";

import { useState } from "react";
import { X } from "lucide-react";
import { useApi } from "@/hooks/use-api";
import { PageHeader } from "@/components/layouts/app-shell";
import { DataTable } from "@/components/tables/data-table";
import { columns } from "@/components/infrastructure/resource-columns";
import { LogViewer } from "@/components/infrastructure/log-viewer";
import { TimeSeriesChart } from "@/components/charts/time-series-chart";
import { TimeRange } from "@/components/filters/time-range";
import { Button, Card, CardContent, CardHeader, CardTitle, ErrorBox, Tabs } from "@/components/ui";
import { formatBytes, formatPercent } from "@/lib/utils";
import type { MetricSeries, Page, Resource } from "@/types/api";

type Tab = "containers" | "compose" | "images" | "volumes" | "networks" | "engines";

export function DockerView() {
  const [tab, setTab] = useState<Tab>("containers");
  const [selected, setSelected] = useState<Resource>();
  const path = { containers: "/docker/containers", compose: "/docker/compose", images: "/docker/images", volumes: "/docker/volumes", networks: "/docker/networks", engines: "/docker/engines" }[tab];
  const q = useApi<Page<Resource>>(path, { limit: 5000 }, { refetchInterval: 30_000 });
  const cols = {
    containers: columns.container,
    compose: columns.compose,
    images: columns.image,
    volumes: columns.volume,
    networks: columns.dockerNetwork,
    engines: [
      { header: "Host", accessorKey: "host_id" },
      { header: "Version", accessorFn: (r: Resource) => r.attributes?.["docker.version"] },
      { header: "Storage", accessorFn: (r: Resource) => r.attributes?.["docker.storage_driver"] },
      { header: "Logging driver", accessorFn: (r: Resource) => r.attributes?.["docker.logging_driver"] },
      { header: "Containers", accessorFn: (r: Resource) => r.attributes?.["docker.containers"] },
    ],
  }[tab];

  return (
    <div>
      <PageHeader title="Docker" description="Containers, Compose projects, images, volumes and networks discovered on every Docker host." />
      <Tabs
        value={tab}
        onChange={(t) => {
          setTab(t);
          setSelected(undefined);
        }}
        tabs={[
          { id: "containers", label: "Containers" },
          { id: "compose", label: "Compose projects" },
          { id: "images", label: "Images" },
          { id: "volumes", label: "Volumes" },
          { id: "networks", label: "Networks" },
          { id: "engines", label: "Docker hosts" },
        ]}
      />
      <div className="mt-4 space-y-4">
        {q.error && <ErrorBox error={q.error} />}
        {selected && <ContainerPanel container={selected} onClose={() => setSelected(undefined)} />}
        <DataTable data={q.data?.items ?? []} columns={cols as never} onRowClick={tab === "containers" ? setSelected : undefined} />
      </div>
    </div>
  );
}

function ContainerPanel({ container, onClose }: { container: Resource; onClose: () => void }) {
  const [range, setRange] = useState("1h");
  const stats = useApi<{ series: Record<string, MetricSeries[]> }>(`/docker/containers/${container.id}/stats`, { period: range }, { retry: false, refetchInterval: 30_000 });
  const s = stats.data?.series ?? {};
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          {container.name} <span className="font-normal text-muted-foreground">· {container.attributes?.["container.image.name"]}</span>
        </CardTitle>
        <div className="flex items-center gap-2">
          <TimeRange value={range} onChange={setRange} />
          <Button variant="ghost" size="icon" onClick={onClose} aria-label="Close">
            <X className="h-4 w-4" />
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {stats.error && <ErrorBox error={stats.error} />}
        <div className="grid gap-4 lg:grid-cols-3">
          <div>
            <div className="mb-1 text-xs font-medium text-muted-foreground">CPU</div>
            <TimeSeriesChart series={s.cpu ?? []} format={formatPercent} height={160} />
          </div>
          <div>
            <div className="mb-1 text-xs font-medium text-muted-foreground">Memory</div>
            <TimeSeriesChart series={s.memory ?? []} format={(v) => formatBytes(v)} height={160} />
          </div>
          <div>
            <div className="mb-1 text-xs font-medium text-muted-foreground">Network RX / TX</div>
            <TimeSeriesChart series={[...(s.net_rx ?? []), ...(s.net_tx ?? [])]} format={(v) => formatBytes(v, "/s")} height={160} />
          </div>
        </div>
        <LogViewer filter={{ container: container.name, source: "docker" }} height={320} />
      </CardContent>
    </Card>
  );
}
