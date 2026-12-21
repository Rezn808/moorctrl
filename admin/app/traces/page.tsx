import { Suspense } from "react";
import { TracesPage } from "@/components/pages/TracesPage";

export default function Page() {
  return (
    <Suspense fallback={null}>
      <TracesPage />
    </Suspense>
  );
}
