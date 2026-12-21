"use client";

import { useEffect, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Badge } from "@/components/control-plane/shared";
import { AgentsPanel } from "@/components/control-plane/AgentsPanel";
import { SkillsPanel } from "@/components/control-plane/SkillsPanel";
import { TeamsPanel } from "@/components/control-plane/TeamsPanel";
import { WorkflowsPanel } from "@/components/control-plane/WorkflowsPanel";
import { Bot, Cpu, GitBranch, Users, Wrench } from "lucide-react";

type TabKey = "agents" | "skills" | "teams" | "workflows";
const TABS: Array<{ key: TabKey; label: string; icon: typeof Bot }> = [
  { key: "agents", label: "AI agents", icon: Bot },
  { key: "skills", label: "Skills", icon: Wrench },
  { key: "teams", label: "AI teams", icon: Users },
  { key: "workflows", label: "Workflows & sequences", icon: GitBranch },
];

export function OperationsPage() {
  const { overview, reload, notify } = useConsole();
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const requested = searchParams.get("tab") || "";

  const initial: TabKey = (TABS.some(t => t.key === requested) ? requested : "agents") as TabKey;
  const [tab, setTab] = useState<TabKey>(initial);

  // Legacy deep links: ?tab=security now lives on /policies.
  useEffect(() => {
    if (requested === "security") {
      router.replace("/policies");
      return;
    }
    if (!requested) {
      if (tab !== "agents") setTab("agents");
      return;
    }
    if (TABS.some(t => t.key === requested) && requested !== tab) {
      setTab(requested as TabKey);
    }
  }, [requested, router, tab]);

  const selectTab = (next: TabKey) => {
    setTab(next);
    router.replace(`${pathname}?tab=${next}`, { scroll: false });
  };

  const counts: Record<TabKey, number> = {
    agents: overview.agents.length,
    skills: overview.skills.length,
    teams: overview.teams.length,
    workflows: overview.workflows.length,
  };

  return (
    <div>
      <PageHeader
        icon={<Cpu size={19} />}
        title="Agent Operations"
        subtitle="Govern and compose AI agents, skills, AI teams and workflow sequences. New agents and teams start as drafts; activation enforces every invariant."
        badge={<Badge tone="#60a5fa">{overview.catalog.ai_permissions.length} AI permissions · {overview.catalog.stages.length} stages</Badge>}
      />

      <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 14, borderBottom: "1px solid var(--border)", paddingBottom: 8 }}>
        {TABS.map(t => {
          const Icon = t.icon;
          const active = tab === t.key;
          return (
            <button key={t.key} type="button" onClick={() => selectTab(t.key)} style={{
              display: "inline-flex", alignItems: "center", gap: 6, padding: "7px 11px", borderRadius: 8,
              fontSize: 12, fontWeight: active ? 700 : 500, cursor: "pointer",
              border: `1px solid ${active ? "var(--accent)" : "var(--border)"}`,
              background: active ? "var(--bg-tertiary)" : "var(--bg-secondary)",
              color: active ? "var(--accent)" : "var(--text-secondary)",
            }}>
              <Icon size={14} /> {t.label}
              <span style={{
                fontSize: 10, padding: "0 5px", borderRadius: 999, background: "var(--bg-primary)",
                border: "1px solid var(--border)", color: "var(--text-muted)",
              }}>{counts[t.key]}</span>
            </button>
          );
        })}
      </div>

      {tab === "agents" && <AgentsPanel overview={overview} reload={reload} notify={notify} />}
      {tab === "skills" && <SkillsPanel overview={overview} reload={reload} notify={notify} />}
      {tab === "teams" && <TeamsPanel overview={overview} reload={reload} notify={notify} />}
      {tab === "workflows" && <WorkflowsPanel overview={overview} reload={reload} notify={notify} />}
    </div>
  );
}
