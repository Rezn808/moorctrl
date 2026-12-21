"use client";

import { useEffect, useState } from "react";
import { adminAPI, RuntimeConfig } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { AuditPanel } from "@/components/AuditPanel";
import { Badge } from "@/components/control-plane/shared";
import { fmtDuration } from "@/components/ui";
import { ScrollText } from "lucide-react";

export function AuditPage() {
  const { overview } = useConsole();
  const { runtime, policy_version } = overview;
  const [cfg, setCfg] = useState<RuntimeConfig | null>(null);

  useEffect(() => {
    let cancelled = false;
    adminAPI.getConfig().then(r => { if (!cancelled) setCfg(r.data); }).catch(() => undefined);
    return () => { cancelled = true; };
  }, []);

  const rows: Array<[string, string]> = [
    ["Runtime", runtime.name],
    ["Default provider", `${runtime.connection_name || "Environment"} · ${runtime.provider === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible"}`],
    ["Default model", runtime.model || "not set"],
    ["Provider ready", runtime.llm_configured ? "yes" : "no"],
    ["Prompt template", runtime.prompt_version],
    ["Policy version", policy_version],
    ["Tools registered", `${runtime.tools.length}`],
    ["Memory scopes", runtime.memory_scopes.join(", ")],
    ["Service", cfg ? `v${cfg.service.version} · ${cfg.service.app_env} · uptime ${fmtDuration(cfg.service.uptime_seconds * 1000)}` : "—"],
    ["Worker", cfg ? (cfg.worker.enabled ? `running · tick ${cfg.worker.interval_seconds}s · probe every ${Math.round(cfg.worker.provider_probe_interval_seconds / 60)}m` : "disabled") : "—"],
  ];

  return (
    <div>
      <PageHeader
        icon={<ScrollText size={19} />}
        title="Audit & Debug"
        subtitle="Every control-plane, provider and operator mutation records actor, target, reason and before/after snapshots with secrets redacted. The debug panel shows the runtime identity and wiring evidence operators usually need when investigating a run."
        badge={<Badge tone="#60a5fa">{overview.agents.length} agents · {runtime.providers_count} providers</Badge>}
      />

      <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14, marginBottom: 16 }}>
        <div className="section-title" style={{ marginBottom: 10 }}>Runtime debug</div>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: "6px 18px" }}>
          {rows.map(([label, value]) => (
            <div key={label} style={{ display: "flex", gap: 10, fontSize: 11, padding: "3px 0", borderBottom: "1px solid var(--border)" }}>
              <span style={{ color: "var(--text-muted)", minWidth: 120 }}>{label}</span>
              <span style={{ color: "var(--text-secondary)", wordBreak: "break-word" }}>{value}</span>
            </div>
          ))}
        </div>
      </section>

      <AuditPanel />
    </div>
  );
}
