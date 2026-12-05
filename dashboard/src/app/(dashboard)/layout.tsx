"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { Loader2 } from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { ScopeProvider } from "@/lib/api/scope";
import { AppShell, Logo } from "@/components/layouts/app-shell";

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const { ready, authenticated } = useAuth();
  const router = useRouter();

  useEffect(() => {
    if (ready && !authenticated) router.replace("/login");
  }, [ready, authenticated, router]);

  if (!ready || !authenticated) {
    return (
      <div className="flex min-h-screen flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
        <Logo className="h-9 w-9" />
        <span className="flex items-center gap-2">
          <Loader2 className="h-4 w-4 animate-spin" /> Loading…
        </span>
      </div>
    );
  }
  return (
    <ScopeProvider>
      <AppShell>{children}</AppShell>
    </ScopeProvider>
  );
}
