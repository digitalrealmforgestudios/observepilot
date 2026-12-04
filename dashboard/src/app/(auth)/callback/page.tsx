"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useAuth } from "@/lib/auth/auth-provider";
import { ErrorBox } from "@/components/ui";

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

  return <div className="flex min-h-screen items-center justify-center p-4">{err ? <ErrorBox error={err} /> : <p className="text-sm text-muted-foreground">Signing in…</p>}</div>;
}
