"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { Boxes } from "lucide-react";
import { useAuth } from "@/lib/auth/auth-provider";
import { Button, Card, CardContent, ErrorBox, Input } from "@/components/ui";

export default function LoginPage() {
  const { ready, authenticated, config, error, login } = useAuth();
  const router = useRouter();
  const [token, setToken] = useState("");
  const [err, setErr] = useState<string>();

  useEffect(() => {
    if (ready && authenticated) router.replace("/overview");
  }, [ready, authenticated, router]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErr(undefined);
    try {
      await login(token);
      router.replace("/overview");
    } catch (ex) {
      setErr((ex as Error).message);
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <CardContent className="space-y-5 p-6">
          <div className="flex items-center gap-2 text-lg font-semibold">
            <Boxes className="h-6 w-6 text-primary" /> ObservePilot
          </div>
          {error && <ErrorBox error={error} />}
          {!ready && <p className="text-sm text-muted-foreground">Connecting to the platform…</p>}
          {ready && config?.mode === "oidc" && (
            <div className="space-y-3">
              <p className="text-sm text-muted-foreground">Sign in with your organization account.</p>
              <Button className="w-full" onClick={() => login()}>
                Sign in with Keycloak
              </Button>
            </div>
          )}
          {ready && config?.mode === "dev" && (
            <form onSubmit={submit} className="space-y-3">
              <p className="text-sm text-muted-foreground">The platform runs in development mode. Enter the development token.</p>
              <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Development token" autoFocus />
              {err && <ErrorBox error={err} />}
              <Button className="w-full" type="submit">
                Sign in
              </Button>
            </form>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
