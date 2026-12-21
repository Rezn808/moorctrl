"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { adminAPI, RuntimeConfig } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDuration } from "@/components/ui";
import { Badge, Btn, Toolbar } from "@/components/control-plane/shared";
import { Cloud, Cpu, Database, Gauge, Settings, ShieldCheck } from "lucide-react";

const KEY_SOURCE_TEXT: Record<string, string> = {
  dedicated: "MOORCTL_SECRET_KEY is set. Provider API keys saved from the console are encrypted with this dedicated key.",
  "jwt-secret-fallback": "MOORCTL_SECRET_KEY is not set; provider keys are encrypted with a key derived from MOORCTL_JWT_SECRET. Changing the JWT secret makes previously saved provider keys undecryptable — re-save them in Model Providers.",
  "local-generated": "MOORCTL_SECRET_KEY is not set (ephemeral development mode). A random encryption key was generated and stored in agent_meta so saved provider keys survive restarts. Set MOORCTL_SECRET_KEY for production deployments.",
};

const LIMIT_LABELS: Record<string, string> = {
  max_workflow_blocks: "Max blocks per workflow",
  max_team_members: "Max members per team",
  max_actions_per_day: "Max guardrail actions per day",
  max_instructions_len: "Max agent instructions length",
  max_provider_models: "Max saved models per connection",
  max_prompt_chars: "Max run prompt length",
  max_agent_iterations: "Max agent iterations",
};

function Row({ label, value, hint }: { label: string; value: React.ReactNode; hint?: string }) {
  return (
    <div style={{ padding: "5px 0", borderBottom: "1px solid var(--border)" }}>
      <div style={{ display: "flex", gap: 8, alignItems: "baseline", justifyContent: "space-between", flexWrap: "wrap" }}>
        <span style={{ fontSize: 11, color: "var(--text-muted)", minWidth: 180 }}>{label}</span>
        <span style={{ fontSize: 12, color: "var(--text-primary)", fontFamily: "var(--font-mono)", wordBreak: "break-word", textAlign: "right" }}>{value}</span>
      </div>
      {hint && <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.45 }}>{hint}</div>}
    </div>
  );
}

export function ConfigPage() {
  const { overview } = useConsole();
  const [cfg, setCfg] = useState<RuntimeConfig | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.getConfig();
      setCfg(r.data);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  return (
    <div>
      <PageHeader
        icon={<Settings size={19} />}
        title="Configuration"
        subtitle="Read-only runtime configuration resolved from environment variables and stored connections. Secrets are never shown — only presence flags and the source of the encryption key."
        badge={<Badge tone="#60a5fa">{cfg ? `v${cfg.service.version} · ${cfg.service.app_env}` : overview.policy_version}</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 10 }}>{error}</div>}
      {loading && !cfg ? <Empty>Loading configuration…</Empty> : cfg && (
        <>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(360px, 1fr))", gap: 8 }}>
            <Panel title="Service & policy" subtitle="Runtime identity and catalog sizes" right={<Badge><Cpu size={11} /> {cfg.service.name}</Badge>}>
              <Row label="Version" value={cfg.service.version} />
              <Row label="Environment" value={cfg.service.app_env} hint="MOORCTL_APP_ENV" />
              <Row label="Uptime" value={fmtDuration(cfg.service.uptime_seconds * 1000)} />
              <Row label="Policy version" value={cfg.policy_version} hint="Shared by the simulator, control plane and runtime authorization." />
              <Row label="Runtime identity" value={`${cfg.runtime.name} · ${cfg.runtime.prompt_version}`} />
              <Row label="Catalogs" value={`${cfg.catalogs.stages} stages · ${cfg.catalogs.ai_permissions} AI permissions · ${cfg.catalogs.builtin_skills} built-in skills · ${cfg.catalogs.tools} tools · ${cfg.catalogs.console_tabs} console tabs`} />
              <Row label="Provider connections" value={`${cfg.catalogs.provider_connections} stored`} />
            </Panel>

            <Panel
              title="Model provider fallback (environment)"
              subtitle="Used only when no provider connection is stored"
              right={<Toolbar><Link href="/providers" className="soft-link">Model Providers →</Link></Toolbar>}
            >
              <Row label="MOORCTL_LLM_BASE_URL" value={cfg.model_fallback.base_url || "—"} />
              <Row label="MOORCTL_LLM_MODEL" value={cfg.model_fallback.model || "—"} />
              <Row label="MOORCTL_LLM_API_KEY" value={cfg.model_fallback.has_api_key ? "set (hidden)" : "not set"} />
              <Row label="Fallback usable" value={cfg.model_fallback.configured ? "yes" : "no"} hint="Keyless local OpenAI-compatible servers count as usable; api.openai.com requires a key." />
              <Row label="MOORCTL_LLM_TIMEOUT_SECONDS" value={`${cfg.model_fallback.timeout_seconds}s`} />
              <Row label="MOORCTL_MAX_AGENT_ITERATIONS" value={`${cfg.model_fallback.max_agent_iterations}`} />
              <Row label="Active provider" value={`${cfg.runtime.connection_name || "Environment"} · ${cfg.runtime.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"} · ${cfg.runtime.model || "no default model"}`} hint={cfg.runtime.from_environment ? "No stored connection exists; the environment fallback is active." : "A stored provider connection takes precedence over the environment fallback."} />
            </Panel>

            <Panel title="Provider key encryption" subtitle="How API keys saved in Model Providers are protected at rest" right={<Badge tone={cfg.secret_encryption.key_source === "dedicated" ? "#4ade80" : "#fbbf24"}><ShieldCheck size={11} /> {cfg.secret_encryption.key_source}</Badge>}>
              <Row label="Algorithm" value={cfg.secret_encryption.algorithm} hint="Keys are sealed before storage, never returned by the API, and never written to audit entries or traces." />
              <Row label="Key source" value={cfg.secret_encryption.key_source} hint={KEY_SOURCE_TEXT[cfg.secret_encryption.key_source] || "Unknown key source."} />
              <Row label="MOORCTL_SECRET_KEY" value={cfg.secret_encryption.key_source === "dedicated" ? "set (hidden)" : "not set"} hint="Generate with: openssl rand -hex 32" />
            </Panel>

            <Panel title="Background worker & queues" subtitle="Embedded event and job processor" right={<Toolbar><Link href="/jobs" className="soft-link">Jobs & Events →</Link></Toolbar>}>
              <Row label="MOORCTL_WORKER_ENABLED" value={cfg.worker.enabled ? "true" : "false"} />
              <Row label="MOORCTL_WORKER_INTERVAL_SECONDS" value={`${cfg.worker.interval_seconds}s`} hint="How often due events and jobs are claimed." />
              <Row label="MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS" value={`${cfg.worker.provider_probe_interval_seconds}s (${Math.round(cfg.worker.provider_probe_interval_seconds / 60)}m)`} hint="How often provider connections are re-probed for health." />
              <Row label="Job kinds" value="provider.probe" hint="Provider probes list models using the stored connection and record health (healthy / unhealthy)." />
              <Row label="Event topics" value="provider.created · provider.updated · provider.deleted · agent.run.completed · agent.run.failed" hint="Events are recorded before side effects; the worker turns provider changes and failed runs into probe jobs with bounded retries." />
            </Panel>
          </div>

          <Panel title="Limits" subtitle="Server-side bounds applied to requests and stored definitions" right={<Badge><Gauge size={11} /> enforced server-side</Badge>}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(240px, 1fr))", gap: "4px 18px" }}>
              {Object.entries(cfg.limits).map(([key, value]) => (
                <div key={key} style={{ display: "flex", justifyContent: "space-between", gap: 8, padding: "7px 0", borderBottom: "1px solid var(--border)", fontSize: 11 }}>
                  <span style={{ color: "var(--text-muted)" }} title={key}>{LIMIT_LABELS[key] || key}</span>
                  <span style={{ fontFamily: "var(--font-mono)", color: "var(--text-primary)" }}>{value}</span>
                </div>
              ))}
            </div>
          </Panel>

          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", fontSize: 10.5, color: "var(--text-muted)", marginTop: 8 }}>
            <span><Cloud size={11} style={{ verticalAlign: "-1px" }} /> Model providers and fallback are documented in <code>docs/api.md</code>.</span>
            <span><Database size={11} style={{ verticalAlign: "-1px" }} /> Durable queues are managed from Jobs &amp; Events.</span>
            <span><Btn variant="ghost" onClick={() => load(true)} disabled={refreshing}>Reload config</Btn></span>
          </div>
        </>
      )}
    </div>
  );
}
