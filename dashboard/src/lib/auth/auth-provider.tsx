"use client";

// Authentication: Keycloak OIDC (Authorization Code + PKCE via oidc-client-ts)
// or a development token when the platform runs with auth.mode=dev.
//
// Session lifetime: the access token is short-lived (minutes) while the
// refresh token lives as long as the Keycloak SSO session (hours). Browsers
// throttle timers in background tabs and stop them while the machine sleeps,
// so the library's automatic renew timer cannot be relied on alone: whenever
// a token is needed and the access token is expired (or about to be), it is
// refreshed on demand with the refresh token. The user is sent back to the
// login page only when the refresh token itself is rejected.

import { createContext, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { User, UserManager } from "oidc-client-ts";
import { configureApi } from "@/lib/api/client";
import type { AuthConfig } from "@/types/api";

const DEV_KEY = "observepilot.devToken";
const REFRESH_LOCK = "observepilot.token-refresh";
/** Refresh this long before the access token expires. */
const EXPIRY_MARGIN_S = 60;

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
  // Earlier versions kept the session in sessionStorage: carry it over so
  // signed-in users are not asked to log in again.
  try {
    for (let i = sessionStorage.length - 1; i >= 0; i--) {
      const key = sessionStorage.key(i);
      if (!key?.startsWith("oidc.user:")) continue;
      if (!localStorage.getItem(key)) localStorage.setItem(key, sessionStorage.getItem(key) ?? "");
      sessionStorage.removeItem(key);
    }
  } catch {
    /* storage unavailable */
  }
  return new UserManager({
    authority: cfg.issuer,
    client_id: cfg.web_client_id,
    redirect_uri: `${window.location.origin}/callback`,
    post_logout_redirect_uri: `${window.location.origin}/login`,
    response_type: "code",
    scope: "openid profile email",
    // Renewal is driven by AuthProvider (expiring event + on demand) so it
    // goes through the cross-tab lock.
    automaticSilentRenew: false,
    accessTokenExpiringNotificationTimeInSeconds: EXPIRY_MARGIN_S,
    // localStorage: the session survives new tabs and browser restarts until
    // the refresh token (Keycloak SSO session) expires.
    userStore: new WebStorageStateStore({ store: window.localStorage }),
  });
}

function isFresh(user: User | null | undefined): user is User {
  return !!user && !user.expired && (user.expires_in === undefined || user.expires_in > EXPIRY_MARGIN_S);
}

/** Runs fn while holding a lock shared by every tab of this origin, so two
 * tabs never redeem the same (rotating) refresh token concurrently. */
async function withTabLock<T>(fn: () => Promise<T>): Promise<T> {
  const locks = typeof navigator !== "undefined" ? navigator.locks : undefined;
  if (!locks) return fn();
  return locks.request(REFRESH_LOCK, fn);
}

/** Thrown when the refresh token was rejected: the session is over. */
class SessionEndedError extends Error {}

/** Whether a failed refresh means the session is gone (vs. a network blip). */
function isSessionRejected(err: unknown): boolean {
  const e = err as { error?: string; message?: string } | undefined;
  const code = e?.error ?? "";
  if (["invalid_grant", "login_required", "interaction_required", "consent_required", "unauthorized_client"].includes(code)) return true;
  return /invalid_grant|session not active|token is not active|refresh token/i.test(e?.message ?? "");
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [config, setConfig] = useState<AuthConfig>();
  const [ready, setReady] = useState(false);
  const [authenticated, setAuthenticated] = useState(false);
  const [error, setError] = useState<string>();
  const manager = useRef<UserManager | null>(null);
  const inflight = useRef<Promise<User | null> | null>(null);

  const configRef = useRef<AuthConfig | undefined>(undefined);
  configRef.current = config;

  /** Returns a user with a valid access token, refreshing it when needed.
   * Resolves null when there is no session; rejects with SessionEndedError
   * when the refresh token was rejected; rejects with the original error on
   * transient failures (network), leaving the session in place. */
  const ensureUser = useRef(async (force = false): Promise<User | null> => {
    const mgr = manager.current;
    if (!mgr) return null;
    const user = await mgr.getUser();
    if (!user) return null;
    if (!force && isFresh(user)) return user;
    if (!user.refresh_token) {
      if (!user.expired) return user;
      throw new SessionEndedError("Session expired");
    }
    // One refresh at a time in this tab…
    inflight.current ??= withTabLock(async () => {
      // …and across tabs: another tab may have refreshed while we waited.
      const latest = await mgr.getUser();
      if (!latest) return null;
      if (latest.access_token !== user.access_token && isFresh(latest)) return latest;
      try {
        return await mgr.signinSilent(); // refresh_token grant when one is stored
      } catch (err) {
        if (isSessionRejected(err)) {
          await mgr.removeUser();
          throw new SessionEndedError("Session expired");
        }
        throw err;
      }
    }).finally(() => {
      inflight.current = null;
    });
    return inflight.current;
  }).current;

  const endSession = useRef(() => {
    setAuthenticated(false);
    if (configRef.current?.mode === "dev") sessionStorage.removeItem(DEV_KEY);
  }).current;

  // Register the token provider synchronously during the first render: child
  // components fire their first API requests from effects, which run before
  // this provider's own effects. Registering in an effect would let those
  // requests go out without a token (401) and log the user out.
  useState(() => {
    configureApi({
      token: async () => {
        const cfg = configRef.current;
        if (cfg?.mode === "dev") return sessionStorage.getItem(DEV_KEY);
        try {
          const user = await ensureUser();
          return user?.access_token ?? null;
        } catch (err) {
          if (err instanceof SessionEndedError) endSession();
          return null;
        }
      },
      // Called on a 401: refresh once; the request is retried with the new
      // token when this returns true.
      refresh: async () => {
        if (configRef.current?.mode === "dev") return false;
        try {
          return !!(await ensureUser(true));
        } catch (err) {
          if (err instanceof SessionEndedError) endSession();
          return false;
        }
      },
      unauthorized: endSession,
    });
    return true;
  });

  useEffect(() => {
    loadConfig()
      .then(async (cfg) => {
        setConfig(cfg);
        if (cfg.mode === "dev") {
          setAuthenticated(!!sessionStorage.getItem(DEV_KEY));
          return;
        }
        const mgr = await createManager(cfg);
        manager.current = mgr;
        // Renew shortly before the access token expires. A transient failure
        // is not a logout: the next request refreshes on demand and decides
        // whether the session is really over.
        mgr.events.addAccessTokenExpiring(() => {
          ensureUser().catch((err) => err instanceof SessionEndedError && endSession());
        });
        mgr.events.addUserSignedOut(() => endSession());
        try {
          // An expired access token with a valid refresh token is still a
          // session: refresh it instead of asking for a login.
          setAuthenticated(!!(await ensureUser()));
        } catch (err) {
          // Offline at startup: keep the stored session; it is refreshed
          // once the network is back.
          setAuthenticated(!(err instanceof SessionEndedError) && !!(await mgr.getUser()));
        }
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setReady(true));
  }, [ensureUser, endSession]);

  // Coming back to a tab that was hidden or asleep: renew right away instead
  // of waiting for the first request to find an expired token.
  useEffect(() => {
    if (config?.mode !== "oidc" || !authenticated) return;
    const wake = () => {
      if (document.visibilityState !== "visible") return;
      ensureUser().catch((err) => err instanceof SessionEndedError && endSession());
    };
    document.addEventListener("visibilitychange", wake);
    window.addEventListener("online", wake);
    window.addEventListener("focus", wake);
    return () => {
      document.removeEventListener("visibilitychange", wake);
      window.removeEventListener("online", wake);
      window.removeEventListener("focus", wake);
    };
  }, [config?.mode, authenticated, ensureUser, endSession]);

  // Another tab signed out (removed the stored user): follow it.
  useEffect(() => {
    if (config?.mode !== "oidc") return;
    const onStorage = (e: StorageEvent) => {
      if (e.key === null || e.key.startsWith("oidc.user:")) {
        manager.current?.getUser().then((u) => !u && endSession());
      }
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [config?.mode, endSession]);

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
        const mgr = manager.current;
        if (!mgr) return;
        const user = await mgr.getUser();
        await mgr.removeUser();
        await mgr.signoutRedirect({ id_token_hint: user?.id_token });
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
