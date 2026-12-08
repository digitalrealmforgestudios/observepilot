import { Suspense } from "react";
import { ServiceDetail } from "@/features/apm/service-detail";

export default async function Page({ params }: { params: Promise<{ service: string }> }) {
  const { service } = await params;
  return (
    <Suspense>
      <ServiceDetail service={decodeURIComponent(service)} />
    </Suspense>
  );
}
