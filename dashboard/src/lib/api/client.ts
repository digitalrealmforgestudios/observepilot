// Platform API client. Requests go to the dashboard origin and are proxied
// to the Platform API (next.config.mjs rewrites).

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

let tokenProvider: () => Promise<string | null> = async () => null;
let refreshToken: () => Promise<boolean> = async () => false;
let onUnauthorized: () => void = () => {};

export function configureApi(opts: { token: () => Promise<string | null>; refresh?: () => Promise<boolean>; unauthorized: () => void }) {
  tokenProvider = opts.token;
  refreshToken = opts.refresh ?? (async () => false);
  onUnauthorized = opts.unauthorized;
}

/** Sends an authenticated request. On a 401 the access token is refreshed
 * once and the request retried; only when that fails is the session ended. */
async function authFetch(url: string, init: RequestInit): Promise<Response> {
  const send = async () => {
    const token = await tokenProvider();
    const headers = new Headers(init.headers);
    if (token) headers.set("Authorization", `Bearer ${token}`);
    return fetch(url, { ...init, headers, cache: "no-store" });
  };
  let res = await send();
  if (res.status === 401 && (await refreshToken())) res = await send();
  if (res.status === 401) onUnauthorized();
  return res;
}

export type Query = Record<string, string | number | boolean | undefined | null>;

export function buildQuery(q?: Query): string {
  if (!q) return "";
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) {
    if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : "";
}

export async function api<T>(path: string, opts: { method?: string; query?: Query; body?: unknown } = {}): Promise<T> {
  const res = await authFetch(`/api/v1${path}${buildQuery(opts.query)}`, {
    method: opts.method ?? "GET",
    headers: {
      Accept: "application/json",
      ...(opts.body !== undefined ? { "Content-Type": "application/json" } : {}),
    },
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  });
  if (!res.ok) {
    let body: { error?: string; message?: string } = {};
    try {
      body = await res.json();
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, body.error ?? "error", body.message ?? res.statusText);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

/** Opens a Server-Sent Events stream (EventSource cannot send headers; the
 * API accepts access_token as a query parameter on /stream endpoints only). */
export async function openStream(path: string, query: Query, onData: (data: string) => void, onError: (msg: string) => void) {
  const token = await tokenProvider();
  const es = new EventSource(`/api/v1${path}${buildQuery({ ...query, access_token: token ?? undefined })}`);
  es.onmessage = (ev) => onData(ev.data);
  es.addEventListener("error", (ev) => {
    const data = (ev as MessageEvent).data;
    if (data) onError(String(data));
  });
  return () => es.close();
}

/** Authenticated GET returning the raw body text (e.g. terminal recordings). */
export async function apiText(path: string, query?: Query): Promise<string> {
  const res = await authFetch(`/api/v1${path}${buildQuery(query)}`, {});
  if (!res.ok) {
    let body: { error?: string; message?: string } = {};
    try {
      body = await res.json();
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, body.error ?? "error", body.message ?? res.statusText);
  }
  return res.text();
}

/** POSTs JSON and reads a Server-Sent Events response (EventSource cannot
 * POST). Each `data:` line is parsed as JSON and passed to onEvent. */
export async function apiStream<E>(path: string, query: Query, body: unknown, onEvent: (e: E) => void, signal?: AbortSignal): Promise<void> {
  const res = await authFetch(`/api/v1${path}${buildQuery(query)}`, {
    method: "POST",
    headers: { Accept: "text/event-stream", "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  if (!res.ok || !res.body) {
    let msg = res.statusText;
    try {
      const b = await res.json();
      msg = b.message ?? msg;
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, "error", msg);
  }
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let i: number;
    while ((i = buf.indexOf("\n\n")) >= 0) {
      const chunk = buf.slice(0, i);
      buf = buf.slice(i + 2);
      for (const line of chunk.split("\n")) {
        if (line.startsWith("data: ")) {
          try {
            onEvent(JSON.parse(line.slice(6)) as E);
          } catch {
            /* ignore malformed */
          }
        }
      }
    }
  }
}
