"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI, AgentOperationsSummary, AgentTraceRun, EventCounts, EventRecord, Job, JobCounts,
  ProviderConnection, RuntimeConfig,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { extractErr, fmtCost, fmtDate, fmtDuration, Status } from "@/components/ui";
import { Badge, statusTone } from "@/components/control-plane/shared";
import {
  ArrowRight, Bot, Cloud, Database, GitBranch, LayoutDashboard, Play, ScrollText, ShieldCheck, Users, Wrench,
} from "lucide-react";

function timeAgo(iso: string | null | undefined): string {
  if (!iso) return "never";
  const t = new Date(iso).getTime();
  if (isNaN(t)) return "never";
  const sec = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (sec < 60) return `${sec}s ago`;
  if (sec < 3600) return `${Math.round(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.round(sec / 3600)}h ago`;
  return `${Math.round(sec / 86400)}d ago`;
}

function Metric({ label, value, tone, sub }: { label: string; value: React.ReactNode; tone?: string; sub?: string }) {
  return (
    <div style={{ minWidth: 0 }}>
      <div className="kv-label" style={{ marginBottom: 4 }}>{label}</div>
      <div style={{ fontSize: 22, fontWeight: 700, color: tone, fontVariantNumeric: "tabular-nums", lineHeight: 1.1 }}>{value}</div>
      {sub && <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 3 }}>{sub}</div>}
    </div>
  );
}

export function CommandCentre() {
  const { overview, notify } = useConsole();
  const { operator, runtime, catalog } = overview;

  const [ops, setOps] = useState<AgentOperationsSummary | null>(null);
  const [traces, setTraces] = useState<AgentTraceRun[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobCounts, setJobCounts] = useState<JobCounts | null>(null);
  const [events, setEvents] = useState<EventRecord[]>([]);
  const [eventCounts, setEventCounts] = useState<EventCounts | null>(null);
  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [cfg, setCfg] = useState<RuntimeConfig | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const [opsRes, trRes, jobsRes, evRes, provRes, cfgRes] = await Promise.all([
        adminAPI.getAgentOperations(24),
        adminAPI.listAgentTraces({ limit: 6 }),
        adminAPI.listJobs({ limit: 6 }),
        adminAPI.listEvents({ limit: 6 }),
        adminAPI.listProviders(),
        adminAPI.getConfig(),
      ]);
      setOps(opsRes.data);
      setTraces(trRes.data.traces || []);
      setJobs(jobsRes.data.jobs || []);
      setJobCounts(jobsRes.data.counts);
      setEvents(evRes.data.events || []);
      setEventCounts(evRes.data.counts);
      setProviders(provRes.data.providers || []);
      setCfg(cfgRes.data);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 30000);
    return () => clearInterval(id);
  }, [load]);

  const counts = overview.security.totals;
  const pendingJobs = (jobCounts?.queued || 0) + (jobCounts?.running || 0);
  const pendingEvents = (eventCounts?.pending || 0) + (eventCounts?.processing || 0);
  const deadJobs = jobCounts?.dead || 0;
  const deadEvents = eventCounts?.dead || 0;
  const unhealthyProviders = providers.filter(p => p.health_status === "unhealthy").length;
  const failed24h = ops?.traces.failed || 0;
  const running = ops?.traces.running || 0;
  const degraded = failed24h > 0 || deadJobs > 0 || deadEvents > 0 || unhealthyProviders > 0;
  const healthyProviders = providers.filter(p => p.health_status === "healthy").length;
  const defaultProvider = useMemo(() => providers.find(p => p.is_default) || providers[0], [providers]);

  const toolCalls24h = (ops?.tools || []).reduce((sum, t) => sum + t.calls, 0);
  const serviceUptime = ops?.service.uptime_seconds ?? cfg?.service.uptime_seconds ?? 0;

  return (
    <div>
      <PageHeader
        icon={<LayoutDashboard size={19} />}
        title="Command Centre"
        subtitle="Live operational state for moorCtlr: runtime, model providers, agents, workflow sequences, memory, jobs and events."
        badge={
          <span style={{
            display: "inline-flex", alignItems: "center", gap: 6, padding: "6px 10px", borderRadius: 7,
            border: `1px solid ${degraded ? "#f8717166" : "#4ade8066"}`,
            background: degraded ? "rgba(248,113,113,0.10)" : "rgba(74,222,128,0.10)",
            color: degraded ? "#fca5a5" : "#4ade80", fontSize: 11, fontWeight: 700,
          }}>
            <span style={{ width: 6, height: 6, borderRadius: "50%", background: degraded ? "#f87171" : "#4ade80" }} />
            {degraded ? "degraded" : "operational"}
          </span>
        }
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />

      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 10 }}>{error}</div>}
      {loading && !ops ? <div style={{ color: "var(--text-muted)", fontSize: 12 }}>Loading command centre…</div> : (
        <>
          <div style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 12 }}>
            {degraded
              ? `${failed24h} failed trace${failed24h === 1 ? "" : "s"} · ${deadJobs} dead job${deadJobs === 1 ? "" : "s"} · ${deadEvents} dead event${deadEvents === 1 ? "" : "s"} · ${unhealthyProviders} unhealthy provider${unhealthyProviders === 1 ? "" : "s"} in the last 24 hours.`
              : "No failed traces, dead queues or unhealthy providers in the last 24 hours."}
          </div>

          {/* Action cards */}
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(230px, 1fr))", gap: 10, marginBottom: 16 }}>
            <Link href="/run" className="card-link command-card" style={{ borderColor: "#2dd4bf55", background: "linear-gradient(135deg, rgba(45,212,191,0.10), var(--bg-secondary) 70%)" }}>
              <Play size={16} style={{ color: "#2dd4bf", flexShrink: 0 }} />
              <span style={{ flex: 1, minWidth: 0 }}>
                <span style={{ display: "block", fontSize: 12.5, fontWeight: 700 }}>Run an agent</span>
                <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2 }}>Execute an active agent with any provider connection</span>
              </span>
              <ArrowRight size={14} style={{ color: "var(--text-muted)" }} />
            </Link>
            <Link href="/providers" className="card-link command-card" style={{ borderColor: "#fb923c55", background: "linear-gradient(135deg, rgba(251,146,60,0.10), var(--bg-secondary) 70%)" }}>
              <Cloud size={16} style={{ color: "#fb923c", flexShrink: 0 }} />
              <span style={{ flex: 1, minWidth: 0 }}>
                <span style={{ display: "block", fontSize: 12.5, fontWeight: 700 }}>Connect a model</span>
                <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2 }}>OpenAI, Anthropic, Gemini, vLLM, Ollama or any endpoint</span>
              </span>
              <ArrowRight size={14} style={{ color: "var(--text-muted)" }} />
            </Link>
            <Link href="/operations?tab=agents" className="card-link command-card" style={{ borderColor: "#fbbf2455", background: "linear-gradient(135deg, rgba(251,191,36,0.10), var(--bg-secondary) 70%)" }}>
              <Bot size={16} style={{ color: "#fbbf24", flexShrink: 0 }} />
              <span style={{ flex: 1, minWidth: 0 }}>
                <span style={{ display: "block", fontSize: 12.5, fontWeight: 700 }}>Inspect agents</span>
                <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2 }}>Skills, AI permissions, teams and workflow sequences</span>
              </span>
              <ArrowRight size={14} style={{ color: "var(--text-muted)" }} />
            </Link>
            <Link href="/audit" className="card-link command-card" style={{ borderColor: "#60a5fa55", background: "linear-gradient(135deg, rgba(96,165,250,0.10), var(--bg-secondary) 70%)" }}>
              <ScrollText size={16} style={{ color: "#60a5fa", flexShrink: 0 }} />
              <span style={{ flex: 1, minWidth: 0 }}>
                <span style={{ display: "block", fontSize: 12.5, fontWeight: 700 }}>Review audit</span>
                <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2 }}>Operator changes with before/after snapshots</span>
              </span>
              <ArrowRight size={14} style={{ color: "var(--text-muted)" }} />
            </Link>
          </div>

          {/* Runtime identity strip */}
          <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14, marginBottom: 16 }}>
            <div className="section-title">One runtime · Any provider</div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "5px 0 12px", lineHeight: 1.5 }}>
              The run console, provider transports, permissioned tools, memory and traces share one runtime identity. Stored provider connections take precedence over the environment fallback.
            </p>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 10, marginBottom: 10 }}>
              <div><div className="kv-label">Model</div><div style={{ fontSize: 12, marginTop: 3 }}>{runtime.model || "not set"}</div></div>
              <div><div className="kv-label">Provider</div><div style={{ fontSize: 12, marginTop: 3 }}>{runtime.connection_name || "Environment"} · {runtime.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}</div></div>
              <div><div className="kv-label">Prompt template</div><div style={{ fontSize: 12, marginTop: 3, fontFamily: "monospace" }}>{runtime.prompt_version}</div></div>
              <div><div className="kv-label">Tools</div><div style={{ fontSize: 12, marginTop: 3 }}>{runtime.tools.length} registered</div></div>
              <div><div className="kv-label">Memory scopes</div><div style={{ fontSize: 12, marginTop: 3 }}>{runtime.memory_scopes.join(" + ")}</div></div>
              <div><div className="kv-label">Connections</div><div style={{ fontSize: 12, marginTop: 3 }}>{runtime.providers_count} stored{runtime.from_environment ? " · env fallback" : ""}</div></div>
            </div>
            <div style={{ display: "grid", gap: 4, fontSize: 10.5, color: "var(--text-muted)" }}>
              <div><span style={{ color: "var(--text-secondary)", fontWeight: 700 }}>Runtime</span> &nbsp;{runtime.runtime_capabilities.join(" · ")}</div>
              <div><span style={{ color: "var(--text-secondary)", fontWeight: 700 }}>Console</span> &nbsp;{["command_centre", "agent_operations", "providers", "traces", "jobs_events", "memory", "tools", "analytics", "audit", "config"].join(" · ")}</div>
            </div>
          </section>

          {/* Priority workspaces */}
          <div className="section-title" style={{ marginBottom: 8 }}>Priority workspaces</div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(360px, 1fr))", gap: 14, marginBottom: 16 }}>
            <section style={{ border: "1px solid #fb923c44", borderLeft: "3px solid #fb923c", borderRadius: 10, background: "linear-gradient(135deg, rgba(251,146,60,0.08), var(--bg-secondary) 55%)", padding: 14 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginBottom: 4 }}>
                <span className="section-title" style={{ color: "#fdba74" }}>AI agents &amp; orchestration</span>
                <Link href="/operations" className="soft-link" style={{ color: "#fdba74" }}>Open workspace <ArrowRight size={11} /></Link>
              </div>
              <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "0 0 10px" }}>Agents, skills, AI teams and workflow sequences. Open one directly.</p>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(4, 1fr)", gap: 8, marginBottom: 12 }}>
                <Metric label="Agents" value={`${counts.agents_active}/${counts.agents}`} sub="active" />
                <Metric label="Skills" value={counts.skills} sub={`${counts.custom_skills} custom`} />
                <Metric label="Teams" value={`${counts.teams_active}/${counts.teams}`} sub="active" />
                <Metric label="Workflows" value={`${counts.workflows_published}/${counts.workflows}`} sub="published" />
              </div>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                {[
                  { href: "/operations?tab=agents", label: "AI Agents", icon: Bot },
                  { href: "/operations?tab=teams", label: "AI Teams", icon: Users },
                  { href: "/operations?tab=workflows", label: "Workflows & Sequences", icon: GitBranch },
                  { href: "/operations?tab=skills", label: "Skills Registry", icon: Wrench },
                ].map(link => (
                  <Link key={link.href} href={link.href} className="card-link" style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: "6px 9px", fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5 }}>
                    <link.icon size={12} /> {link.label}
                  </Link>
                ))}
              </div>
              {counts.sensitive_grants > 0 && (
                <div style={{ marginTop: 10, fontSize: 10.5, color: "#fdba74" }}>
                  {counts.sensitive_grants} sensitive AI grant{counts.sensitive_grants === 1 ? "" : "s"} held by agents · {counts.external_grants} external · {counts.auto_execution_agents} auto-execution
                </div>
              )}
            </section>

            <section style={{ border: "1px solid #2dd4bf44", borderLeft: "3px solid #2dd4bf", borderRadius: 10, background: "linear-gradient(135deg, rgba(45,212,191,0.08), var(--bg-secondary) 55%)", padding: 14 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginBottom: 4 }}>
                <span className="section-title" style={{ color: "#5eead4" }}>Model providers &amp; health</span>
                <Link href="/providers" className="soft-link" style={{ color: "#5eead4" }}>Open providers <ArrowRight size={11} /></Link>
              </div>
              <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "0 0 10px" }}>
                Stored connections, default model and background probe results. {providers.length === 0 && (cfg?.model_fallback.configured ? "Environment fallback is active." : "No provider configured yet.")}
              </p>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(4, 1fr)", gap: 8, marginBottom: 12 }}>
                <Metric label="Connections" value={providers.length} sub="stored" />
                <Metric label="Healthy" value={healthyProviders} tone="#4ade80" sub="last probe ok" />
                <Metric label="Unhealthy" value={unhealthyProviders} tone={unhealthyProviders > 0 ? "#f87171" : undefined} sub="last probe failed" />
                <Metric label="Default model" value={<span style={{ fontSize: 12, wordBreak: "break-word" }}>{defaultProvider?.default_model || runtime.model || "—"}</span>} sub={defaultProvider?.name || (cfg?.model_fallback.configured ? "env fallback" : "no provider")} />
              </div>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                <Link href="/providers" className="card-link" style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: "6px 9px", fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5 }}>
                  <Cloud size={12} /> Model Providers
                </Link>
                <Link href="/jobs" className="card-link" style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: "6px 9px", fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5 }}>
                  <Database size={12} /> Jobs &amp; Events
                </Link>
                <Link href="/policies" className="card-link" style={{ border: "1px solid var(--border)", background: "var(--bg-primary)", padding: "6px 9px", fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5 }}>
                  <ShieldCheck size={12} /> Policies &amp; Permissions
                </Link>
              </div>
            </section>
          </div>

          {/* Today */}
          <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14, marginBottom: 14 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 8, flexWrap: "wrap" }}>
              <div className="section-title">Today</div>
              <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Rolling 24 hours · zero means no matching records</span>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(125px, 1fr))", gap: 12, marginTop: 12 }}>
              <Metric label="Runs" value={ops?.traces.total ?? 0} />
              <Metric label="Succeeded" value={ops?.traces.succeeded ?? 0} tone="#4ade80" />
              <Metric label="Failed" value={ops?.traces.failed ?? 0} tone={(ops?.traces.failed || 0) > 0 ? "#f87171" : undefined} />
              <Metric label="Tokens" value={ops?.traces.total_tokens ?? 0} />
              <Metric label="Est. cost" value={fmtCost(ops?.traces.total_cost_usd || 0)} />
              <Metric label="Tool calls" value={toolCalls24h} />
              <Metric label="Turns stored" value={ops?.sessions.turns ?? 0} />
              <Metric label="Audit entries" value={ops?.audit_24h ?? 0} />
            </div>
          </section>

          {/* Operational state */}
          <section style={{ border: "1px solid var(--border)", borderLeft: "3px solid #2dd4bf", borderRadius: 10, background: "var(--bg-secondary)", padding: 14, marginBottom: 14 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 8, flexWrap: "wrap" }}>
              <span className="section-title" style={{ color: "#5eead4" }}>Operational state</span>
              <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Durable counts from traces, jobs, events, provider probes and the audit log</span>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(125px, 1fr))", gap: 12, marginTop: 12 }}>
              <Metric label="Running traces" value={running} tone={running > 0 ? "#60a5fa" : undefined} />
              <Metric label="Failed traces · 24h" value={failed24h} tone={failed24h > 0 ? "#f87171" : undefined} />
              <Metric label="Pending jobs" value={pendingJobs} tone={pendingJobs > 0 ? "#fbbf24" : undefined} />
              <Metric label="Dead jobs" value={deadJobs} tone={deadJobs > 0 ? "#f87171" : undefined} />
              <Metric label="Pending events" value={pendingEvents} tone={pendingEvents > 0 ? "#fbbf24" : undefined} />
              <Metric label="Dead events" value={deadEvents} tone={deadEvents > 0 ? "#f87171" : undefined} />
              <Metric label="Unhealthy providers" value={unhealthyProviders} tone={unhealthyProviders > 0 ? "#f87171" : undefined} />
              <Metric label="Audit · 24h" value={ops?.audit_24h ?? 0} />
            </div>
          </section>

          {/* Agent runtime table */}
          <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14, marginBottom: 14 }}>
            <div className="section-title">Agent runtime</div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "4px 0 10px" }}>Configured components and recorded evidence. A component is not marked ready unless there is evidence.</p>
            <div style={{ overflowX: "auto" }}>
              <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                <thead>
                  <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                    <th style={th}>Component</th><th style={th}>Role</th><th style={th}>Mode</th><th style={th}>State</th><th style={th}>Recorded evidence</th>
                  </tr>
                </thead>
                <tbody>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Agent API</strong></td>
                    <td style={td}>REST JSON API</td>
                    <td style={td}><Badge tone="#94a3b8">deterministic</Badge></td>
                    <td style={td}><span style={{ color: "#4ade80", fontWeight: 600 }}>running</span></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>v{cfg?.service.version || ops?.service.version || "0.1.0"} · uptime {fmtDuration(serviceUptime * 1000)}</td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Embedded worker</strong></td>
                    <td style={td}>Events → jobs · provider probes</td>
                    <td style={td}><Badge tone="#94a3b8">at-least-once</Badge></td>
                    <td style={td}>{cfg?.worker.enabled
                      ? <span style={{ color: "#4ade80", fontWeight: 600 }}>running</span>
                      : <span style={{ color: "#fbbf24", fontWeight: 600 }}>disabled</span>}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>
                      tick {cfg?.worker.interval_seconds ?? "—"}s · probe every {cfg ? Math.round(cfg.worker.provider_probe_interval_seconds / 60) : "—"}m · {jobCounts?.succeeded ?? 0} jobs succeeded
                    </td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>PostgreSQL</strong></td>
                    <td style={td}>Control plane, traces, memory, queues</td>
                    <td style={td}><Badge tone="#94a3b8">durable</Badge></td>
                    <td style={td}><span style={{ color: "#4ade80", fontWeight: 600 }}>running</span></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>{ops?.traces.total ?? 0} traces · {ops?.sessions.turns ?? 0} turns · {counts.agents} agents · {counts.workflows} workflows</td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Default provider</strong></td>
                    <td style={td}>{runtime.connection_name || "Environment"} · {runtime.provider === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible"}</td>
                    <td style={td}><Badge tone="#94a3b8">per run</Badge></td>
                    <td style={td}>{runtime.llm_configured
                      ? <span style={{ color: "#4ade80", fontWeight: 600 }}>ready</span>
                      : <span style={{ color: "#fbbf24", fontWeight: 600 }}>incomplete</span>}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>
                      {runtime.model || "no default model"}{defaultProvider ? ` · probe ${defaultProvider.health_status} (${timeAgo(defaultProvider.last_checked_at)})` : " · environment fallback"}
                    </td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Control plane</strong></td>
                    <td style={td}>Catalog + policy engine</td>
                    <td style={td}><Badge tone="#94a3b8">deterministic</Badge></td>
                    <td style={td}><span style={{ color: "#4ade80", fontWeight: 600 }}>running</span></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>{catalog.stages.length} stages · {catalog.ai_permissions.length} AI permissions · policy {overview.policy_version}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          {/* Recent activity */}
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))", gap: 14 }}>
            <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
                <span className="section-title">Recent traces</span>
                <Link href="/traces" className="soft-link">Execution Traces <ArrowRight size={11} /></Link>
              </div>
              {traces.length === 0 ? <div style={{ fontSize: 11, color: "var(--text-muted)" }}>No traces recorded yet. Run an agent to create one.</div> : (
                <div style={{ overflowX: "auto" }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}><th style={th}>Trace</th><th style={th}>Agent</th><th style={th}>Model</th><th style={th}>Status</th><th style={th}>Duration</th></tr></thead>
                    <tbody>{traces.map(t => (
                      <tr key={t.trace_id} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><Link href={`/traces?trace=${encodeURIComponent(t.trace_id)}`} className="soft-link" style={{ fontFamily: "monospace" }}>{t.trace_id.slice(0, 8)}…</Link></td>
                        <td style={td}>{t.agent_name || "—"}</td>
                        <td style={{ ...td, fontSize: 10, color: "var(--text-muted)" }}>{t.model || "—"}</td>
                        <td style={td}><Status value={t.status} /></td>
                        <td style={td}>{fmtDuration(t.duration_ms)}</td>
                      </tr>
                    ))}</tbody>
                  </table>
                </div>
              )}
            </section>

            <section style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 14 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
                <span className="section-title">Recent jobs &amp; events</span>
                <Link href="/jobs" className="soft-link">Jobs &amp; Events <ArrowRight size={11} /></Link>
              </div>
              {jobs.length === 0 && events.length === 0 ? <div style={{ fontSize: 11, color: "var(--text-muted)" }}>No jobs or events recorded yet.</div> : (
                <div style={{ display: "grid", gap: 5 }}>
                  {jobs.slice(0, 3).map(j => (
                    <div key={j.id} style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 11, borderTop: "1px solid var(--border)", paddingTop: 5 }}>
                      <Badge tone="#60a5fa">job</Badge>
                      <span style={{ fontFamily: "monospace", fontSize: 10, flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{j.kind}</span>
                      <span style={{ color: statusTone(j.status), fontWeight: 600 }}>{j.status}</span>
                      <span style={{ color: "var(--text-muted)", fontSize: 10, whiteSpace: "nowrap" }}>{fmtDate(j.created_at)}</span>
                    </div>
                  ))}
                  {events.slice(0, 4).map(ev => (
                    <div key={ev.id} style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 11, borderTop: "1px solid var(--border)", paddingTop: 5 }}>
                      <Badge tone="#c084fc">event</Badge>
                      <span style={{ fontFamily: "monospace", fontSize: 10, flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{ev.topic}</span>
                      <span style={{ color: statusTone(ev.status), fontWeight: 600 }}>{ev.status}</span>
                      <span style={{ color: "var(--text-muted)", fontSize: 10, whiteSpace: "nowrap" }}>{fmtDate(ev.created_at)}</span>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>

          {!operator.can_mutate && (
            <div style={{ marginTop: 14, fontSize: 11, color: "var(--text-muted)" }}>
              You are signed in with read-only console tabs. Mutations and agent runs require Agent Operations.
            </div>
          )}
        </>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "6px 8px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "7px 8px", verticalAlign: "top" };
