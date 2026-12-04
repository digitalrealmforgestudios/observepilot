import { Card, CardContent } from "@/components/ui";
import { cn } from "@/lib/utils";

export function StatCard({ label, value, hint, tone }: { label: string; value: React.ReactNode; hint?: React.ReactNode; tone?: "danger" | "warning" | "success" }) {
  return (
    <Card>
      <CardContent className="p-4">
        <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</div>
        <div className={cn("mt-1 text-2xl font-semibold tabular-nums", tone === "danger" && "text-danger", tone === "warning" && "text-warning", tone === "success" && "text-success")}>
          {value}
        </div>
        {hint && <div className="mt-1 text-xs text-muted-foreground">{hint}</div>}
      </CardContent>
    </Card>
  );
}

export function UsageBar({ value }: { value?: number }) {
  if (value === undefined || value === null) return <span className="text-muted-foreground">—</span>;
  const pct = Math.min(100, Math.max(0, value * 100));
  const color = pct > 90 ? "bg-danger" : pct > 75 ? "bg-warning" : "bg-success";
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-24 overflow-hidden rounded bg-muted">
        <div className={cn("h-full", color)} style={{ width: `${pct}%` }} />
      </div>
      <span className="text-xs tabular-nums">{pct.toFixed(0)}%</span>
    </div>
  );
}
