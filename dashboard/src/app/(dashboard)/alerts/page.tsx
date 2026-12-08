import { Suspense } from "react";
import { AlertsView } from "@/features/alerts/alerts-view";

export default function Page() {
  return (
    <Suspense>
      <AlertsView />
    </Suspense>
  );
}
