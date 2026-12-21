"use client";

import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { ProvidersPanel } from "@/components/control-plane/ProvidersPanel";
import { Badge } from "@/components/control-plane/shared";
import { Cloud } from "lucide-react";

export function ProvidersPage() {
  const { overview, reload, notify } = useConsole();
  const healthy = overview.runtime.providers_count;
  return (
    <div>
      <PageHeader
        icon={<Cloud size={19} />}
        title="Model Providers"
        subtitle="Connect any OpenAI-compatible endpoint or native Anthropic from the console. API keys are write-only and encrypted at rest; the embedded worker probes connections for health and the Run Console lets you pick a provider and model per run."
        badge={<Badge tone="#60a5fa"><Cloud size={11} /> {healthy} connection{healthy === 1 ? "" : "s"} · {healthy === 0 ? "no provider connected" : `default ${overview.runtime.connection_name || "Environment"}`}</Badge>}
      />
      <ProvidersPanel overview={overview} reload={reload} notify={notify} />
    </div>
  );
}
