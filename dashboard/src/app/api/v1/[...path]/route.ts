// Runtime proxy from the dashboard origin to the Platform API. The browser
// never talks to VictoriaMetrics / Loki or agents directly (AGENTS.md §13.1);
// OBSERVEPILOT_API_URL is read at runtime so one image works everywhere.

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const API = (process.env.OBSERVEPILOT_API_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
const FORWARD_REQ = ["authorization", "content-type", "accept", "x-request-id"];
const FORWARD_RES = ["content-type", "cache-control", "x-request-id"];

async function proxy(req: Request, ctx: { params: Promise<{ path: string[] }> }) {
  const { path } = await ctx.params;
  const url = new URL(req.url);
  const target = `${API}/api/v1/${path.map(encodeURIComponent).join("/")}${url.search}`;
  const headers = new Headers();
  for (const h of FORWARD_REQ) {
    const v = req.headers.get(h);
    if (v) headers.set(h, v);
  }
  headers.set("x-forwarded-for", req.headers.get("x-forwarded-for") ?? "");
  const init: RequestInit & { duplex?: "half" } = { method: req.method, headers, redirect: "manual", cache: "no-store" };
  if (req.method !== "GET" && req.method !== "HEAD") {
    init.body = req.body;
    init.duplex = "half";
  }
  let res: Response;
  try {
    res = await fetch(target, init);
  } catch {
    return Response.json({ error: "unavailable", message: "Platform API unreachable" }, { status: 502 });
  }
  const out = new Headers();
  for (const h of FORWARD_RES) {
    const v = res.headers.get(h);
    if (v) out.set(h, v);
  }
  if (out.get("content-type")?.includes("text/event-stream")) out.set("x-accel-buffering", "no");
  return new Response(res.body, { status: res.status, headers: out });
}

export { proxy as GET, proxy as POST, proxy as PUT, proxy as DELETE, proxy as PATCH };
