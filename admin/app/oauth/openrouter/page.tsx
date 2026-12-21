import { Suspense } from "react";
import { OpenRouterCallback } from "@/components/pages/OpenRouterCallback";

export default function Page() {
  return (
    <Suspense fallback={null}>
      <OpenRouterCallback />
    </Suspense>
  );
}
