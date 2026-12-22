"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI, AgentOperationsSummary, AgentTraceRun, ChannelConnection, EventCounts, EventRecord, Job, JobCounts,
  ProviderConnection, RuntimeConfig,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Panel, Stat, extractErr, fmtCost, fmtDate, fmtDuration } from "@/components/ui";
import { Badge, statusTone } from "@/components/control-plane/shared";
import { ConnectModelModal } from "@/components/control-plane/ConnectModelModal";
import { ConnectChannelModal } from "@/components/control-plane/ConnectChannelModal";
import { kindLabel, healthTone } from "@/components/control-plane/providerPresets";
import {
  ArrowRight, Bot, Cloud, Database, GitBranch, LayoutDashboard, MessageSquare, Play, ScrollText, ShieldCheck, Star, Users, Wrench,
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

function MiniStat({ label, value, tone }: { label: string; value: React.ReactNode; tone?: string }) {
  return (
    <div style={{ border: "1px solid var(--border)", padding: "5px 7px", background: "var(--tint-neutral-strong)", minWidth: 0 }}>
      <div className="kv-label" style={{ fontSize: 8.5, letterSpacing: "0.1em", marginBottom: 1 }}>{label}</div>
      <div style={{ fontSize: 17, fontWeight: 700, color: tone, fontVariantNumeric: "tabular-nums", lineHeight: 1.25 }}>{value}</div>
    </div>
  );
}

function channelCapLabel(cap: string): string {
  switch (cap) {
    case "imessage": return "iMessage";
    case "sms": return "SMS/RCS";
    case "whatsapp": return "WhatsApp";
    case "telegram": return "Telegram";
    case "email": return "Email";
    default: return cap;
  }
}

function StateText({ tone, children }: { tone: string; children: React.ReactNode }) {
  return (
    <span style={{ color: tone, fontWeight: 600, fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em" }}>
      {children}
    </span>
  );
}

const workspaceLink: React.CSSProperties = {
  border: "1px solid var(--border)", background: "var(--tint-neutral-strong)", padding: "4px 6px",
  fontSize: 11, display: "inline-flex", alignItems: "center", gap: 5,
};

export function CommandCentre() {
  const { overview, notify, reload } = useConsole();
  const { operator, runtime, catalog } = overview;

  const [ops, setOps] = useState<AgentOperationsSummary | null>(null);
  const [traces, setTraces] = useState<AgentTraceRun[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobCounts, setJobCounts] = useState<JobCounts | null>(null);
  const [events, setEvents] = useState<EventRecord[]>([]);
  const [eventCounts, setEventCounts] = useState<EventCounts | null>(null);
  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [channels, setChannels] = useState<ChannelConnection[]>([]);
  const [pendingApprovals, setPendingApprovals] = useState(0);
  const [cfg, setCfg] = useState<RuntimeConfig | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [connectOpen, setConnectOpen] = useState(false);
  const closeConnect = useCallback(() => setConnectOpen(false), []);
  const [channelOpen, setChannelOpen] = useState(false);
  const closeChannel = useCallback(() => setChannelOpen(false), []);

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const [opsRes, trRes, jobsRes, evRes, provRes, chanRes, apprRes, cfgRes] = await Promise.all([
        adminAPI.getAgentOperations(24),
        adminAPI.listAgentTraces({ limit: 6 }),
        adminAPI.listJobs({ limit: 6 }),
        adminAPI.listEvents({ limit: 6 }),
        adminAPI.listProviders(),
        adminAPI.listChannels(),
        adminAPI.listApprovals("pending", 100),
        adminAPI.getConfig(),
      ]);
      setOps(opsRes.data);
      setTraces(trRes.data.traces || []);
      setJobs(jobsRes.data.jobs || []);
      setJobCounts(jobsRes.data.counts);
      setEvents(evRes.data.events || []);
      setEventCounts(evRes.data.counts);
      setProviders(provRes.data.providers || []);
      setChannels(chanRes.data.channels || []);
      setPendingApprovals((apprRes.data.approvals || []).length);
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

  // Light provider + channel poll so health badges, default changes and
  // inbound webhook evidence show up without a full dashboard reload.
  useEffect(() => {
    const id = setInterval(() => {
      adminAPI.listProviders().then(r => setProviders(r.data.providers || [])).catch(() => undefined);
      adminAPI.listChannels().then(r => setChannels(r.data.channels || [])).catch(() => undefined);
      adminAPI.listApprovals("pending", 100).then(r => setPendingApprovals((r.data.approvals || []).length)).catch(() => undefined);
    }, 8000);
    return () => clearInterval(id);
  }, []);

  const handleProvidersChanged = useCallback(async () => {
    await Promise.all([load(), reload()]);
    // The worker probe usually lands a couple of seconds after the event.
    setTimeout(() => { void load(); }, 4000);
  }, [load, reload]);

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
  const tone = degraded ? "#f87171" : "#4ade80";
  const noProvider = !runtime.llm_configured && runtime.providers_count === 0;

  const actionCards: Array<{ href: string; title: string; body: string; icon: typeof Play; color: string }> = [
    { href: "/run", title: "Run an agent", body: "Execute an active agent with any provider connection.", icon: Play, color: "#2dd4bf" },
    { href: "/operations?tab=agents", title: "Inspect agents", body: "Skills, AI permissions, teams and workflow sequences.", icon: Bot, color: "#fbbf24" },
    { href: "/audit", title: "Review audit", body: "Operator changes with before/after snapshots.", icon: ScrollText, color: "#60a5fa" },
  ];
  const connectedProvider = defaultProvider;
  const connectedChannel = useMemo(() => channels.find(c => c.is_default) || channels[0], [channels]);

  return (
    <div>
      <PageHeader
        icon={<LayoutDashboard size={19} />}
        title="Command Centre"
        subtitle="Live operational state for moorCtlr: runtime, model providers, agents, workflow sequences, memory, jobs and events."
        badge={
          <span style={{
            display: "inline-flex", alignItems: "center", gap: 4, padding: "4px 7px",
            border: `1px solid ${tone}66`, background: `${tone}14`, color: tone, fontSize: 11, fontWeight: 700,
          }}>
            <span style={{ width: 7, height: 7, background: tone }} />
            {degraded ? "degraded" : "operational"}
          </span>
        }
        onRefresh={() => load(true)}
        refreshing={refreshing}
      />

      {error && <div style={{ color: "#fca5a5", fontSize: 11.5, marginBottom: 8 }}>{error}</div>}
      {loading && !ops ? <div style={{ color: "var(--text-muted)", fontSize: 12 }}>Loading command centre…</div> : (
        <>
          <div style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 7 }}>
            {degraded
              ? `${failed24h} failed trace${failed24h === 1 ? "" : "s"} · ${deadJobs} dead job${deadJobs === 1 ? "" : "s"} · ${deadEvents} dead event${deadEvents === 1 ? "" : "s"} · ${unhealthyProviders} unhealthy provider${unhealthyProviders === 1 ? "" : "s"} in the last 24 hours.`
              : "No failed traces, dead queues or unhealthy providers in the last 24 hours."}
          </div>

          {/* Action cards: hairline + 2px rail, no fills, no gradients. The
              model card comes first and doubles as connection status + the
              quick connect entry point (no separate page needed). */}
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(210px, 1fr))", gap: 6, marginBottom: 9 }}>
            <button
              type="button"
              onClick={() => setConnectOpen(true)}
              className="card-link command-card"
              title={connectedProvider ? "Add another model or change the default" : "Connect a model provider"}
              style={{
                borderLeft: "2px solid #fb923c", textAlign: "left", width: "100%", fontFamily: "inherit",
                color: "inherit", cursor: "pointer",
              }}
            >
              <Cloud size={16} style={{ color: "#fb923c", flexShrink: 0, marginTop: 1 }} />
              {connectedProvider ? (
                <span style={{ flex: 1, minWidth: 0 }}>
                  <span className="kv-label" style={{ display: "block", fontSize: 8.5, letterSpacing: "0.1em", marginBottom: 1 }}>Model connected</span>
                  <span style={{ display: "flex", alignItems: "center", gap: 4, flexWrap: "wrap" }}>
                    <span style={{ fontSize: 12, fontWeight: 700 }}>{connectedProvider.name}</span>
                    {connectedProvider.is_default
                      ? <Badge tone="#60a5fa"><Star size={9} /> default</Badge>
                      : <Badge tone="#fbbf24">not default</Badge>}
                    <Badge tone={healthTone(connectedProvider.health_status)}>{connectedProvider.health_status}</Badge>
                  </span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-secondary)", marginTop: 2, lineHeight: 1.4, fontFamily: "var(--font-mono)", wordBreak: "break-word" }}>
                    {connectedProvider.default_model || connectedProvider.models[0] || "no default model"} · {kindLabel(connectedProvider.kind)}
                  </span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 1, lineHeight: 1.4 }}>
                    {providers.length > 1 ? `${providers.length} connections · ` : ""}Click to connect another or change the default.
                  </span>
                </span>
              ) : (
                <span style={{ flex: 1, minWidth: 0 }}>
                  <span style={{ display: "block", fontSize: 12, fontWeight: 700 }}>Connect a model</span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.4 }}>
                    {operator.can_mutate
                      ? "OpenAI, Anthropic, Gemini, vLLM, Ollama or any endpoint — connect right here."
                      : "No model connected yet. Connecting requires Agent Operations."}
                  </span>
                </span>
              )}
            </button>
            <button
              type="button"
              onClick={() => setChannelOpen(true)}
              className="card-link command-card"
              title={connectedChannel ? "Manage the SMS / iMessage channel or connect another" : "Connect SMS / iMessage (Photon)"}
              style={{
                borderLeft: "2px solid #a78bfa", textAlign: "left", width: "100%", fontFamily: "inherit",
                color: "inherit", cursor: "pointer",
              }}
            >
              <MessageSquare size={16} style={{ color: "#a78bfa", flexShrink: 0, marginTop: 1 }} />
              {connectedChannel ? (
                <span style={{ flex: 1, minWidth: 0 }}>
                  <span className="kv-label" style={{ display: "block", fontSize: 8.5, letterSpacing: "0.1em", marginBottom: 1 }}>Channel connected</span>
                  <span style={{ display: "flex", alignItems: "center", gap: 4, flexWrap: "wrap" }}>
                    <span style={{ fontSize: 12, fontWeight: 700 }}>{connectedChannel.name}</span>
                    {connectedChannel.is_default
                      ? <Badge tone="#60a5fa"><Star size={9} /> default</Badge>
                      : <Badge tone="#fbbf24">not default</Badge>}
                    <Badge tone="#a78bfa">Photon</Badge>
                    {connectedChannel.status === "disabled" && <Badge tone="#94a3b8">disabled</Badge>}
                  </span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-secondary)", marginTop: 2, lineHeight: 1.4, fontFamily: "var(--font-mono)", wordBreak: "break-word" }}>
                    {connectedChannel.capabilities.map(channelCapLabel).join(" · ") || "no capabilities selected"}
                  </span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 1, lineHeight: 1.4 }}>
                    {connectedChannel.last_event_at ? `Last webhook ${timeAgo(connectedChannel.last_event_at)} · ` : "No webhook events yet · "}
                    {channels.length > 1 ? `${channels.length} channels · ` : ""}Click to manage.
                  </span>
                </span>
              ) : (
                <span style={{ flex: 1, minWidth: 0 }}>
                  <span style={{ display: "block", fontSize: 12, fontWeight: 700 }}>Connect SMS / iMessage</span>
                  <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.4 }}>
                    {operator.can_mutate
                      ? "Photon for iMessage + SMS/RCS — set up the channel right here."
                      : "No SMS / iMessage channel yet. Connecting requires Agent Operations."}
                  </span>
                </span>
              )}
            </button>
            {actionCards.map(card => {
              const Icon = card.icon;
              return (
                <Link key={card.href} href={card.href} className="card-link command-card" style={{ borderLeft: `2px solid ${card.color}` }}>
                  <Icon size={16} style={{ color: card.color, flexShrink: 0, marginTop: 1 }} />
                  <span style={{ flex: 1, minWidth: 0 }}>
                    <span style={{ display: "block", fontSize: 12, fontWeight: 700 }}>{card.title}</span>
                    <span style={{ display: "block", fontSize: 10, color: "var(--text-muted)", marginTop: 2, lineHeight: 1.4 }}>{card.body}</span>
                  </span>
                </Link>
              );
            })}
          </div>

          <ConnectModelModal
            open={connectOpen}
            canMutate={operator.can_mutate}
            initialProviders={providers}
            onClose={closeConnect}
            onChanged={handleProvidersChanged}
            notify={notify}
          />
          <ConnectChannelModal
            open={channelOpen}
            canMutate={operator.can_mutate}
            initialChannels={channels}
            onClose={closeChannel}
            onChanged={handleProvidersChanged}
            notify={notify}
          />

          {/* Runtime identity strip */}
          <section className="hairline-panel">
            <div className="panel-title" style={{ color: "var(--text-primary)" }}>One runtime · Any provider</div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "3px 0 8px", lineHeight: 1.45 }}>
              The run console, provider transports, permissioned tools, memory and traces share one runtime identity. Stored provider connections take precedence over the environment fallback.
            </p>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: "6px 10px", marginBottom: 7 }}>
              <div><div className="kv-label">Model</div><div style={{ fontSize: 11.5, marginTop: 2 }}>{runtime.model || (noProvider ? "not connected" : "not set")}</div></div>
              <div><div className="kv-label">Provider</div><div style={{ fontSize: 11.5, marginTop: 2 }}>{noProvider ? "No provider connected" : `${runtime.connection_name || "Environment"} · ${runtime.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}`}</div></div>
              <div><div className="kv-label">Prompt template</div><div style={{ fontSize: 11.5, marginTop: 2, fontFamily: "var(--font-mono)" }}>{runtime.prompt_version}</div></div>
              <div><div className="kv-label">Tools</div><div style={{ fontSize: 11.5, marginTop: 2 }}>{runtime.tools.length} registered</div></div>
              <div><div className="kv-label">Memory scopes</div><div style={{ fontSize: 11.5, marginTop: 2 }}>{runtime.memory_scopes.join(" + ")}</div></div>
              <div><div className="kv-label">Connections</div><div style={{ fontSize: 11.5, marginTop: 2 }}>{runtime.providers_count} stored{runtime.from_environment ? (runtime.llm_configured ? " · env fallback" : " · env fallback not configured") : ""}</div></div>
            </div>
            <div style={{ display: "grid", gap: 2, fontSize: 10, color: "var(--text-muted)" }}>
              <div><strong style={{ color: "var(--text-primary)" }}>Runtime</strong> · {runtime.runtime_capabilities.join(" · ")}</div>
              <div><strong style={{ color: "var(--text-primary)" }}>Console</strong> · {["command_centre", "agent_operations", "providers", "traces", "jobs_events", "memory", "tools", "analytics", "audit", "config"].join(" · ")}</div>
            </div>
          </section>

          {/* Priority workspaces */}
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 6, flexWrap: "wrap", marginBottom: 5 }}>
            <h2 className="panel-title" style={{ color: "var(--text-primary)" }}>Priority workspaces</h2>
            <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Live summaries from recorded state</span>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(360px, 1fr))", gap: 8, marginBottom: 10 }}>
            <section className="hairline-section" style={{ borderLeft: "2px solid #fb923c" }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginBottom: 3 }}>
                <span className="panel-title" style={{ color: "#fdba74" }}>AI agents &amp; orchestration</span>
                <Link href="/operations" className="soft-link" style={{ color: "#fdba74" }}>Open workspace <ArrowRight size={11} /></Link>
              </div>
              <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "0 0 6px" }}>Agents, skills, AI teams and workflow sequences. Open one directly.</p>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(4, minmax(0, 1fr))", gap: 4, marginBottom: 7 }}>
                <MiniStat label="Agents" value={`${counts.agents_active}/${counts.agents}`} />
                <MiniStat label="Skills" value={counts.skills} />
                <MiniStat label="Teams" value={`${counts.teams_active}/${counts.teams}`} />
                <MiniStat label="Workflows" value={`${counts.workflows_published}/${counts.workflows}`} />
              </div>
              <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                {[
                  { href: "/operations?tab=agents", label: "AI Agents", icon: Bot },
                  { href: "/operations?tab=teams", label: "AI Teams", icon: Users },
                  { href: "/operations?tab=workflows", label: "Workflows & Sequences", icon: GitBranch },
                  { href: "/operations?tab=skills", label: "Skills Registry", icon: Wrench },
                ].map(link => (
                  <Link key={link.href} href={link.href} className="card-link" style={workspaceLink}>
                    <link.icon size={12} /> {link.label}
                  </Link>
                ))}
              </div>
              {counts.sensitive_grants > 0 && (
                <div style={{ marginTop: 6, fontSize: 10.5, color: "var(--text-muted)" }}>
                  {counts.sensitive_grants} sensitive AI grant{counts.sensitive_grants === 1 ? "" : "s"} held by agents · {counts.external_grants} external · {counts.auto_execution_agents} auto-execution
                </div>
              )}
            </section>

            <section className="hairline-section" style={{ borderLeft: "2px solid #2dd4bf" }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginBottom: 3 }}>
                <span className="panel-title" style={{ color: "#5eead4" }}>Model providers &amp; health</span>
                <Link href="/providers" className="soft-link" style={{ color: "#5eead4" }}>Open providers <ArrowRight size={11} /></Link>
              </div>
              <p style={{ fontSize: 11, color: "var(--text-muted)", margin: "0 0 6px" }}>
                Stored connections, default model and background probe results. {providers.length === 0 && (cfg?.model_fallback.configured ? "Environment fallback is active." : "No provider configured yet.")}
              </p>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(4, minmax(0, 1fr))", gap: 4, marginBottom: 7 }}>
                <MiniStat label="Connections" value={providers.length} />
                <MiniStat label="Healthy" value={healthyProviders} tone="#4ade80" />
                <MiniStat label="Unhealthy" value={unhealthyProviders} tone={unhealthyProviders > 0 ? "#f87171" : undefined} />
                <MiniStat label="Default model" value={<span style={{ fontSize: 11, wordBreak: "break-word", fontWeight: 600 }}>{defaultProvider?.default_model || runtime.model || "—"}</span>} />
              </div>
              <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                <Link href="/providers" className="card-link" style={workspaceLink}>
                  <Cloud size={12} /> Model Providers
                </Link>
                <Link href="/jobs" className="card-link" style={workspaceLink}>
                  <Database size={12} /> Jobs &amp; Events
                </Link>
                <Link href="/policies" className="card-link" style={workspaceLink}>
                  <ShieldCheck size={12} /> Policies &amp; Permissions
                </Link>
                <button type="button" className="card-link" onClick={() => setChannelOpen(true)} style={{ ...workspaceLink, fontFamily: "inherit", color: "inherit", cursor: "pointer" }}>
                  <MessageSquare size={12} /> SMS / iMessage
                </button>
              </div>
            </section>
          </div>

          {/* Today */}
          <Panel title="Today" subtitle="Rolling 24 hours · zero means no matching records">
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(120px, 1fr))", gap: 6 }}>
              <Stat label="Runs" value={ops?.traces.total ?? 0} />
              <Stat label="Succeeded" value={ops?.traces.succeeded ?? 0} tone="#4ade80" />
              <Stat label="Failed" value={ops?.traces.failed ?? 0} tone={(ops?.traces.failed || 0) > 0 ? "#f87171" : undefined} />
              <Stat label="Tokens" value={ops?.traces.total_tokens ?? 0} />
              <Stat label="Est. cost" value={fmtCost(ops?.traces.total_cost_usd || 0)} />
              <Stat label="Tool calls" value={toolCalls24h} />
              <Stat label="Turns stored" value={ops?.sessions.turns ?? 0} />
              <Stat label="Audit entries" value={ops?.audit_24h ?? 0} />
            </div>
          </Panel>

          {/* Operational state */}
          <Panel tint="accent" title="Operational state" subtitle="Durable counts from traces, jobs, events, provider probes and the audit log">
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(125px, 1fr))", gap: 6 }}>
              <Stat label="Running traces" value={running} tone={running > 0 ? "#60a5fa" : undefined} />
              <Stat label="Failed traces · 24h" value={failed24h} tone={failed24h > 0 ? "#f87171" : undefined} />
              <Stat label="Pending jobs" value={pendingJobs} tone={pendingJobs > 0 ? "#fbbf24" : undefined} />
              <Stat label="Dead jobs" value={deadJobs} tone={deadJobs > 0 ? "#f87171" : undefined} />
              <Stat label="Pending events" value={pendingEvents} tone={pendingEvents > 0 ? "#fbbf24" : undefined} />
              <Stat label="Dead events" value={deadEvents} tone={deadEvents > 0 ? "#f87171" : undefined} />
              <Stat label="Unhealthy providers" value={unhealthyProviders} tone={unhealthyProviders > 0 ? "#f87171" : undefined} />
              <Stat label="Pending approvals" value={pendingApprovals} tone={pendingApprovals > 0 ? "#fbbf24" : undefined} />
              <Stat label="Audit · 24h" value={ops?.audit_24h ?? 0} />
            </div>
          </Panel>

          {/* Agent runtime table */}
          <Panel title="Agent runtime" subtitle="Configured components and recorded evidence. A component is not marked ready unless there is evidence.">
            <div style={{ overflowX: "auto" }}>
              <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11.5 }}>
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
                    <td style={td}><StateText tone="#4ade80">running</StateText></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>v{cfg?.service.version || ops?.service.version || "0.1.0"} · uptime {fmtDuration(serviceUptime * 1000)}</td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Embedded worker</strong></td>
                    <td style={td}>Events → jobs · provider probes</td>
                    <td style={td}><Badge tone="#94a3b8">at-least-once</Badge></td>
                    <td style={td}>{cfg?.worker.enabled
                      ? <StateText tone="#4ade80">running</StateText>
                      : <StateText tone="#fbbf24">disabled</StateText>}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>
                      tick {cfg?.worker.interval_seconds ?? "—"}s · probe every {cfg ? Math.round(cfg.worker.provider_probe_interval_seconds / 60) : "—"}m · {jobCounts?.succeeded ?? 0} jobs succeeded
                    </td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>PostgreSQL</strong></td>
                    <td style={td}>Control plane, traces, memory, queues</td>
                    <td style={td}><Badge tone="#94a3b8">durable</Badge></td>
                    <td style={td}><StateText tone="#4ade80">running</StateText></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>{ops?.traces.total ?? 0} traces · {ops?.sessions.turns ?? 0} turns · {counts.agents} agents · {counts.workflows} workflows</td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Default provider</strong></td>
                    <td style={td}>{noProvider ? "Not connected" : `${runtime.connection_name || "Environment"} · ${runtime.provider === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible"}`}</td>
                    <td style={td}><Badge tone="#94a3b8">per run</Badge></td>
                    <td style={td}>{runtime.llm_configured
                      ? <StateText tone="#4ade80">ready</StateText>
                      : <StateText tone="#fbbf24">incomplete</StateText>}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>
                      {noProvider
                        ? "Click Connect a model above, or set MOORCTL_LLM_API_KEY on the server"
                        : <>{runtime.model || "no default model"}{defaultProvider ? ` · probe ${defaultProvider.health_status} (${timeAgo(defaultProvider.last_checked_at)})` : " · environment fallback"}</>}
                    </td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Messaging channel</strong></td>
                    <td style={td}>{connectedChannel ? `${connectedChannel.name} · Photon` : "Not connected"}</td>
                    <td style={td}><Badge tone="#94a3b8">webhook + API</Badge></td>
                    <td style={td}>{connectedChannel
                      ? connectedChannel.status === "configured"
                        ? <StateText tone="#4ade80">ready</StateText>
                        : <StateText tone="#fbbf24">disabled</StateText>
                      : <StateText tone="#fbbf24">not connected</StateText>}</td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>
                      {connectedChannel
                        ? <>{connectedChannel.capabilities.map(channelCapLabel).join(" · ")}{connectedChannel.is_default ? " · default" : " · not default"} · {connectedChannel.last_event_at ? `last webhook ${timeAgo(connectedChannel.last_event_at)}` : "no webhook events yet"}</>
                        : "Click Connect SMS / iMessage above. A webhook URL is ready as soon as Photon is connected."}
                    </td>
                  </tr>
                  <tr style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong>Control plane</strong></td>
                    <td style={td}>Catalog + policy engine</td>
                    <td style={td}><Badge tone="#94a3b8">deterministic</Badge></td>
                    <td style={td}><StateText tone="#4ade80">running</StateText></td>
                    <td style={{ ...td, color: "var(--text-muted)" }}>{catalog.stages.length} stages · {catalog.ai_permissions.length} AI permissions · policy {overview.policy_version}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </Panel>

          {/* Recent activity */}
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))", gap: 8 }}>
            <section className="hairline-panel" style={{ marginBottom: 0 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 5 }}>
                <span className="panel-title">Recent traces</span>
                <Link href="/traces" className="soft-link">Execution Traces <ArrowRight size={11} /></Link>
              </div>
              {traces.length === 0 ? <p style={{ fontSize: 11, color: "var(--text-muted)", padding: "4px 0" }}>No traces recorded yet. Run an agent to create one.</p> : (
                <div style={{ overflowX: "auto" }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11.5 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}><th style={th}>Trace</th><th style={th}>Agent</th><th style={th}>Model</th><th style={th}>Status</th><th style={th}>Duration</th></tr></thead>
                    <tbody>{traces.map(t => (
                      <tr key={t.trace_id} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><Link href={`/traces?trace=${encodeURIComponent(t.trace_id)}`} className="soft-link" style={{ fontFamily: "var(--font-mono)" }}>{t.trace_id.slice(0, 8)}…</Link></td>
                        <td style={td}>{t.agent_name || "—"}</td>
                        <td style={{ ...td, fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>{t.model || "—"}</td>
                        <td style={td}><span style={{ color: statusTone(t.status), fontWeight: 600, fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em" }}>{t.status}</span></td>
                        <td style={td}>{fmtDuration(t.duration_ms)}</td>
                      </tr>
                    ))}</tbody>
                  </table>
                </div>
              )}
            </section>

            <section className="hairline-panel" style={{ marginBottom: 0 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 5 }}>
                <span className="panel-title">Recent jobs &amp; events</span>
                <Link href="/jobs" className="soft-link">Jobs &amp; Events <ArrowRight size={11} /></Link>
              </div>
              {jobs.length === 0 && events.length === 0 ? <p style={{ fontSize: 11, color: "var(--text-muted)", padding: "4px 0" }}>No jobs or events recorded yet.</p> : (
                <div style={{ display: "grid", gap: 0 }}>
                  {jobs.slice(0, 3).map(j => (
                    <div key={j.id} className="rule-row" style={{ borderTop: "1px solid var(--border)" }}>
                      <Badge tone="#60a5fa">job</Badge>
                      <span style={{ fontFamily: "var(--font-mono)", fontSize: 10, flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{j.kind}</span>
                      <span style={{ color: statusTone(j.status), fontWeight: 600, fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em" }}>{j.status}</span>
                      <span style={{ color: "var(--text-muted)", fontSize: 10, whiteSpace: "nowrap" }}>{fmtDate(j.created_at)}</span>
                    </div>
                  ))}
                  {events.slice(0, 4).map(ev => (
                    <div key={ev.id} className="rule-row" style={{ borderTop: "1px solid var(--border)" }}>
                      <Badge tone="#c084fc">event</Badge>
                      <span style={{ fontFamily: "var(--font-mono)", fontSize: 10, flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{ev.topic}</span>
                      <span style={{ color: statusTone(ev.status), fontWeight: 600, fontFamily: "var(--font-mono)", fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em" }}>{ev.status}</span>
                      <span style={{ color: "var(--text-muted)", fontSize: 10, whiteSpace: "nowrap" }}>{fmtDate(ev.created_at)}</span>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>

          {!operator.can_mutate && (
            <div style={{ marginTop: 10, fontSize: 11, color: "var(--text-muted)" }}>
              You are signed in with read-only console tabs. Mutations and agent runs require Agent Operations.
            </div>
          )}
        </>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
