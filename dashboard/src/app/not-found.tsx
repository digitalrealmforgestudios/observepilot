import Link from "next/link";
import { Compass, LayoutDashboard, Server } from "lucide-react";

export default function NotFound() {
  return (
    <div className="relative flex min-h-screen items-center justify-center overflow-hidden p-6">
      <div className="bg-grid absolute inset-0 opacity-40 [mask-image:radial-gradient(ellipse_at_center,black,transparent_65%)]" />
      <div className="relative max-w-md text-center">
        <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-2xl border border-border bg-gradient-to-br from-primary/20 to-accent/10">
          <Compass className="h-7 w-7 text-primary" />
        </div>
        <div className="mt-6 bg-gradient-to-r from-[#8AB8FF] to-[#D0A5F0] bg-clip-text text-6xl font-semibold tracking-tight text-transparent">404</div>
        <h1 className="mt-2 text-xl font-semibold">Page not found</h1>
        <p className="mt-2 text-sm text-muted-foreground">The page you are looking for does not exist, was moved, or the resource was removed from the inventory.</p>
        <div className="mt-6 flex justify-center gap-2">
          <Link href="/overview" className="inline-flex h-9 items-center gap-2 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground hover:bg-primary/90">
            <LayoutDashboard className="h-4 w-4" /> Overview
          </Link>
          <Link href="/infrastructure" className="inline-flex h-9 items-center gap-2 rounded-md border border-border bg-panel px-4 text-sm font-medium hover:bg-muted">
            <Server className="h-4 w-4" /> Servers
          </Link>
        </div>
      </div>
    </div>
  );
}
