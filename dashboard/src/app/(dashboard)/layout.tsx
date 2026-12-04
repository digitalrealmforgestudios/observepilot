"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useAuth } from "@/lib/auth/auth-provider";
import { ScopeProvider } from "@/lib/api/scope";
import { AppShell } from "@/components/layouts/app-shell";

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const { ready, authenticated } = useAuth();
  const router = useRouter();

  useEffect(() => {
    if (ready && !authenticated) router.replace("/login");
  }, [ready, authenticated, router]);

  if (!ready || !authenticated) {
    return <div className="flex min-h-screen items-center justify-center text-sm text-muted-foreground">Loading…</div>;
  }
  return (
    <ScopeProvider>
      <AppShell>{children}</AppShell>
    </ScopeProvider>
  );
}
