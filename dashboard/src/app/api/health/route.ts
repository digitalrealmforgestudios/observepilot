// Liveness endpoint for the dashboard container.
export const dynamic = "force-dynamic";

export function GET() {
  return Response.json({ status: "ok" });
}
