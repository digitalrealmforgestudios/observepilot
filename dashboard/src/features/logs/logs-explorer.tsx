"use client";

import { useState } from "react";
import { PageHeader } from "@/components/layouts/app-shell";
import { LogViewer, type LogFilter } from "@/components/infrastructure/log-viewer";
import { Card, CardContent, Input, Select } from "@/components/ui";

export function LogsExplorer() {
  const [f, setF] = useState<LogFilter>({});
  const set = (k: keyof LogFilter) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF((x) => ({ ...x, [k]: e.target.value || undefined }));
  return (
    <div>
      <PageHeader title="Logs explorer" description="Search container, Kubernetes, journald and file logs (Loki, tenant-isolated per organization)." />
      <Card className="mb-4">
        <CardContent className="grid gap-2 sm:grid-cols-3 lg:grid-cols-6">
          <Input placeholder="Server (host name)" onChange={set("server")} />
          <Select onChange={set("source")} aria-label="Source" defaultValue="">
            <option value="">All sources</option>
            <option value="docker">Docker</option>
            <option value="kubernetes">Kubernetes</option>
            <option value="kubernetes_events">Kubernetes events</option>
            <option value="journald">journald</option>
            <option value="file">Log files</option>
          </Select>
          <Input placeholder="Container" onChange={set("container")} />
          <Input placeholder="Namespace" onChange={set("namespace")} />
          <Input placeholder="Pod" onChange={set("pod")} />
          <Input placeholder="Service" onChange={set("service")} />
        </CardContent>
      </Card>
      <LogViewer filter={f} height={560} />
    </div>
  );
}
