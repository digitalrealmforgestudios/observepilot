"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Activity, Bell, Boxes, Container, Gauge, LogOut, ScrollText, Server, ShipWheel, Bot } from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { useScope } from "@/lib/api/scope";
import { Button, Select } from "@/components/ui";
import { cn } from "@/lib/utils";

const NAV = [
  { href: "/overview", label: "Overview", icon: Gauge },
  { href: "/infrastructure", label: "Infrastructure", icon: Server },
  { href: "/docker", label: "Docker", icon: Container },
  { href: "/kubernetes", label: "Kubernetes", icon: ShipWheel },
  { href: "/metrics", label: "Metrics", icon: Activity },
  { href: "/logs", label: "Logs", icon: ScrollText },
  { href: "/alerts", label: "Alerts", icon: Bell },
  { href: "/agents", label: "Agents", icon: Bot },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const { logout } = useAuth();
  const { me, org, project, projects, setOrg, setProject } = useScope();

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-56 shrink-0 flex-col bg-sidebar text-sidebar-foreground md:flex">
        <div className="flex items-center gap-2 px-4 py-4 text-base font-semibold">
          <Boxes className="h-5 w-5 text-primary" /> ObservePilot
        </div>
        <nav className="flex-1 space-y-0.5 px-2">
          {NAV.map(({ href, label, icon: Icon }) => (
            <Link
              key={href}
              href={href}
              className={cn(
                "flex items-center gap-2.5 rounded-md px-3 py-2 text-sm text-sidebar-foreground/75 hover:bg-white/10 hover:text-sidebar-foreground",
                path.startsWith(href) && "bg-white/10 font-medium text-sidebar-foreground",
              )}
            >
              <Icon className="h-4 w-4" /> {label}
            </Link>
          ))}
        </nav>
        <div className="border-t border-white/10 p-3 text-xs text-sidebar-foreground/60">
          <div className="truncate">{me?.email ?? me?.subject}</div>
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex flex-wrap items-center gap-2 border-b bg-card px-4 py-2">
          <Select value={org ?? ""} onChange={(e) => setOrg(e.target.value)} aria-label="Organization">
            {me?.organizations.map((o) => (
              <option key={o.organization_id} value={o.organization_id}>
                {o.organization_slug} ({o.role})
              </option>
            ))}
          </Select>
          <Select value={project ?? ""} onChange={(e) => setProject(e.target.value || undefined)} aria-label="Project">
            <option value="">All projects</option>
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
          <nav className="flex gap-1 overflow-x-auto md:hidden">
            {NAV.map(({ href, label }) => (
              <Link key={href} href={href} className={cn("rounded px-2 py-1 text-xs", path.startsWith(href) && "bg-muted font-medium")}>
                {label}
              </Link>
            ))}
          </nav>
          <div className="ml-auto">
            <Button variant="ghost" size="sm" onClick={() => logout()}>
              <LogOut className="h-4 w-4" /> Sign out
            </Button>
          </div>
        </header>
        <main className="min-w-0 flex-1 p-4 md:p-6">{children}</main>
      </div>
    </div>
  );
}

export function PageHeader({ title, description, actions }: { title: string; description?: string; actions?: React.ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}
