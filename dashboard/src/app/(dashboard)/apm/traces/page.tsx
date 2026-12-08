import { Suspense } from "react";
import { TracesExplorer } from "@/features/apm/traces-explorer";

export default function Page() {
  return (
    <Suspense>
      <TracesExplorer />
    </Suspense>
  );
}
