"use client";

import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { SecurityPanel } from "@/components/control-plane/SecurityPanel";
import { Badge } from "@/components/control-plane/shared";
import { ShieldCheck } from "lucide-react";

export function PoliciesPage() {
  const { overview } = useConsole();
  return (
    <div>
      <PageHeader
        icon={<ShieldCheck size={19} />}
        title="Policies & Permissions"
        subtitle="Human console tabs and AI capability grants are two independent layers. Run the permission simulator, review the AI permission catalog, manage operator accounts and read the rules the server enforces."
        badge={<Badge tone="#60a5fa">{overview.policy_version}</Badge>}
      />
      <SecurityPanel overview={overview} />
    </div>
  );
}
