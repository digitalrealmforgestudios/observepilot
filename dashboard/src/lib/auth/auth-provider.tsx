"use client";

// Authentication: Keycloak OIDC (Authorization Code + PKCE via oidc-client-ts)
// or a development token when the platform runs with auth.mode=dev.

import { createContext, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { UserManager } from "oidc-client-ts";
import { configureApi } from "@/lib/api/client";
import type { AuthConfig } from "@/types/api";

const DEV_KEY = "observepilot.devToken";

interface AuthState {
  ready: boolean;
  authenticated: boolean;
  config?: AuthConfig;
  error?: string;
  login: (devToken?: string) => Promise<void>;
  logout: () => Promise<void>;
  completeLogin: () => Promise<void>;
}

const AuthContext = createContext<AuthState | null>(null);

async function loadConfig(): Promise<AuthConfig> {
  const res = await fetch("/api/v1/auth/config", { cache: "no-store" });
  if (!res.ok) throw new Error(`Platform API unreachable (${res.status})`);
  return res.json();
}

async function createManager(cfg: AuthConfig): Promise<UserManager> {
  const { UserManager, WebStorageStateStore } = await import("oidc-client-ts");
  return new UserManager({
    authority: cfg.issuer,
    client_id: cfg.web_client_id,
    redirect_uri: `${window.location.origin}/callback`,
    post_logout_redirect_uri: `${window.location.origin}/login`,
    response_type: "code",
    scope: "openid profile email",
    automaticSilentRenew: true,
    userStore: new WebStorageStateStore({ store: window.sessionStorage }),
  });
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [config, setConfig] = useState<AuthConfig>();
  const [ready, setReady] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [error, setError] = useState<string>();
  const manager = useRef<UserManager | null>(null);

  const configRef = useRef<AuthConfig | undefined>(undefined);
  configRef.current = config;

  // Register the token provider synchronously during the first render: child
  // components fire their first API requests from effects, which run before
  // this provider's own effects. Registering in an effect would let those
  // requests go out without a token (401) and log the user out.
  useState(() => {
    configureApi({
      token: async () => {
        const cfg = configRef.current;
        if (cfg?.mode === "dev") return sessionStorage.getItem(DEV_KEY);
        const user = await manager.current?.getUser();
        return user && !user.expired ? user.access_token : null;
      },
      unauthorized: () => {
        setAuthenticated(false);
        if (configRef.current?.mode === "dev") sessionStorage.removeItem(DEV_KEY);
      },
    });
    return true;
  });

  useEffect(() => {
    loadConfig()
      .then(async (cfg) => {
        setConfig(cfg);
        if (cfg.mode === "dev") {
          setAuthenticated(!!sessionStorage.getItem(DEV_KEY));
        } else {
          manager.current = await createManager(cfg);
          const user = await manager.current.getUser();
          setAuthenticated(!!user && !user.expired);
        }
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setReady(true));
  }, []);

  const value = useMemo<AuthState>(
    () => ({
      ready,
      authenticated,
      config,
      error,
      async login(devToken?: string) {
        if (config?.mode === "dev") {
          if (!devToken) throw new Error("Development token required");
          const res = await fetch("/api/v1/me", { headers: { Authorization: `Bearer ${devToken}` } });
          if (!res.ok) throw new Error("Token rejected by the platform");
          sessionStorage.setItem(DEV_KEY, devToken);
          setAuthenticated(true);
          return;
        }
        await manager.current?.signinRedirect();
      },
      async logout() {
        if (config?.mode === "dev") {
          sessionStorage.removeItem(DEV_KEY);
          setAuthenticated(false);
          return;
        }
        await manager.current?.signoutRedirect();
      },
      async completeLogin() {
        if (!manager.current && config) manager.current = await createManager(config);
        await manager.current?.signinRedirectCallback();
        setAuthenticated(true);
      },
    }),
    [ready, authenticated, config, error],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth outside AuthProvider");
  return ctx;
}
