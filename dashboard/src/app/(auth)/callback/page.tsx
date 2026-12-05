"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { Loader2 } from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { Logo } from "@/components/layouts/app-shell";
import { Button, ErrorBox } from "@/components/ui";

export default function CallbackPage() {
  const { ready, completeLogin } = useAuth();
  const router = useRouter();
  const [err, setErr] = useState<string>();
  const done = useRef(false);

  useEffect(() => {
    if (!ready || done.current) return;
    done.current = true;
    completeLogin()
      .then(() => router.replace("/overview"))
      .catch((e: Error) => setErr(e.message));
  }, [ready, completeLogin, router]);

  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-4 p-4">
      <Logo className="h-10 w-10" />
      {err ? (
        <div className="w-full max-w-md space-y-3">
          <ErrorBox error={err} />
          <Button variant="outline" className="w-full" onClick={() => router.replace("/login")}>
            Back to sign in
          </Button>
        </div>
      ) : (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" /> Signing in…
        </p>
      )}
    </div>
  );
}
