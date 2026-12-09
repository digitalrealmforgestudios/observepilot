"use client";

// Backwards-compatible entry point (used by the server detail page): the
// resource browser with its own Kubernetes context.

import { K8sProvider } from "./context";
import { ResourceBrowser } from "./resource-browser";

export { parseConfigMapData } from "./resource-detail";

export function K8sExplorer({ nodeName, initialKind = "deployment" }: { nodeName?: string; initialKind?: string }) {
  return (
    <K8sProvider initial={{}}>
      <ResourceBrowser nodeName={nodeName} initialKind={initialKind} />
    </K8sProvider>
  );
}
