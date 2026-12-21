import { Suspense } from "react";
import { OperationsPage } from "@/components/pages/OperationsPage";

export default function Page() {
  return (
    <Suspense fallback={null}>
      <OperationsPage />
    </Suspense>
  );
}
