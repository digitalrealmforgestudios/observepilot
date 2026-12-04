import { Badge } from "@/components/ui";

const tones: Record<string, "success" | "warning" | "danger" | "neutral" | "info"> = {
  online: "success",
  running: "success",
  active: "success",
  ready: "success",
  healthy: "success",
  supported: "success",
  ok: "success",
  resolved: "success",
  pending: "warning",
  degraded: "warning",
  not_ready: "warning",
  restarting: "warning",
  warning: "warning",
  requires_integration: "info",
  info: "info",
  offline: "danger",
  failed: "danger",
  firing: "danger",
  unhealthy: "danger",
  critical: "danger",
  permission_denied: "danger",
  unsupported: "warning",
  error: "danger",
  revoked: "neutral",
  stopped: "neutral",
  exited: "neutral",
  inactive: "neutral",
  unavailable: "neutral",
  disabled: "neutral",
  removed: "neutral",
};

export function StatusBadge({ status }: { status?: string }) {
  if (!status) return <span className="text-muted-foreground">—</span>;
  return <Badge tone={tones[status] ?? "neutral"}>{status.replace(/_/g, " ")}</Badge>;
}
