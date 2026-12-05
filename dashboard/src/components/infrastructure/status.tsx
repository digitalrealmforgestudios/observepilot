import { Badge, StatusDot } from "@/components/ui";

export type Tone = "success" | "warning" | "danger" | "neutral" | "info";

const tones: Record<string, Tone> = {
  online: "success",
  running: "success",
  active: "success",
  ready: "success",
  healthy: "success",
  supported: "success",
  ok: "success",
  resolved: "success",
  enabled: "success",
  succeeded: "success",
  bound: "success",
  up: "success",
  pending: "warning",
  degraded: "warning",
  not_ready: "warning",
  restarting: "warning",
  paused: "warning",
  created: "info",
  warning: "warning",
  unsupported: "warning",
  requires_integration: "info",
  info: "info",
  starting: "info",
  offline: "danger",
  failed: "danger",
  firing: "danger",
  unhealthy: "danger",
  critical: "danger",
  permission_denied: "danger",
  error: "danger",
  dead: "danger",
  oomkilled: "danger",
  crashloopbackoff: "danger",
  revoked: "neutral",
  stopped: "neutral",
  exited: "neutral",
  inactive: "neutral",
  unavailable: "neutral",
  disabled: "neutral",
  removed: "neutral",
  unknown: "neutral",
};

export function toneOf(status?: string): Tone {
  if (!status) return "neutral";
  return tones[status.toLowerCase()] ?? "neutral";
}

export function StatusBadge({ status, dot = true }: { status?: string; dot?: boolean }) {
  if (!status) return <span className="text-muted-foreground">—</span>;
  const tone = toneOf(status);
  return (
    <Badge tone={tone}>
      {dot && <StatusDot tone={tone} pulse={status === "firing"} className="h-1.5 w-1.5 shadow-none" />}
      {status.replace(/_/g, " ")}
    </Badge>
  );
}
