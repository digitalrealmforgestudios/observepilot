import { ServerDetail } from "@/features/infrastructure/server-detail";

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ServerDetail id={id} />;
}
