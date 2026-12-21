"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, AgentOperationsSummary, ControlPlaneStage, OperationsStageStat } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, Stat, Status, extractErr, fmtCost, fmtDuration, fmtEpoch } from "@/components/ui";
import { Badge, Select } from "@/components/control-plane/shared";
import { BarChart3 } from "lucide-react";

const RANGES = [
  { label: "24h", hours: 24 },
  { label: "7d", hours: 168 },
  { label: "30d", hours: 720 },
];

export function AnalyticsPage() {
  const { overview } = useConsole();
  const stages = overview.catalog.stages;
  const [rangeHours, setRangeHours] = useState(24);
  const [agentFilter, setAgentFilter] = useState("");
  const [summary, setSummary] = useState<AgentOperationsSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.getAgentOperations(rangeHours, agentFilter || undefined);
      setSummary(r.data);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [rangeHours, agentFilter]);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 30000);
    return () => clearInterval(id);
  }, [load]);

  const selectedAgent = useMemo(() => overview.agents.find(a => a.id === agentFilter), [overview.agents, agentFilter]);
  const rangeLabel = RANGES.find(r => r.hours === rangeHours)?.label || `${rangeHours}h`;
  const health = summary?.traces;

  return (
    <div>
      <PageHeader
        icon={<BarChart3 size={19} />}
        title="Analytics & Outcomes"
        subtitle="Execution health, model usage, tool reliability, session activity and recorded stage coverage — all computed from durable telemetry, never from inferred activity."
        badge={<Badge tone="#60a5fa">{rangeLabel} · {selectedAgent ? selectedAgent.name : "all agents"}</Badge>}
        onRefresh={() => load(true)}
        refreshing={refreshing}
        actions={
          <>
            <Select value={agentFilter} onChange={e => setAgentFilter(e.target.value)} style={{ width: 170 }} aria-label="Analytics agent filter">
              <option value="">All agents</option>
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            {RANGES.map(r => (
              <button key={r.hours} type="button" onClick={() => setRangeHours(r.hours)} className="pill-button" style={{
                background: rangeHours === r.hours ? "var(--accent)" : "var(--bg-secondary)",
                color: rangeHours === r.hours ? "#0f1117" : "var(--text-primary)",
                borderColor: rangeHours === r.hours ? "var(--accent)" : "var(--border)",
              }}>{r.label}</button>
            ))}
          </>
        }
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 10 }}>{error}</div>}
      {loading && !summary ? <div style={{ color: "var(--text-muted)", fontSize: 12 }}>Loading analytics…</div> : summary && (
        <>
          <Panel title={`Trace health · ${rangeLabel}`} subtitle={selectedAgent ? `Durable root traces attributed to ${selectedAgent.name}` : "Durable root traces in the selected window"}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 8 }}>
              <Stat label="Total traces" value={health?.total ?? 0} />
              <Stat label="Succeeded" value={health?.succeeded ?? 0} tone="#4ade80" />
              <Stat label="Failed" value={health?.failed ?? 0} tone={health?.failed ? "#f87171" : undefined} />
              <Stat label="Running" value={health?.running ?? 0} tone={health?.running ? "#fbbf24" : undefined} />
              <Stat label="Avg duration" value={health?.total ? fmtDuration(health.avg_duration_ms) : "—"} />
              <Stat label="Tokens" value={health?.total_tokens ?? 0} />
              <Stat label="Estimated cost" value={health?.total ? fmtCost(health.total_cost_usd) : "—"} />
              <Stat label="Audit entries · 24h" value={summary.audit_24h ?? 0} />
            </div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0, lineHeight: 1.5 }}>{summary.cost_note}</p>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 4, marginBottom: 0 }}>
              Service {summary.service.name} v{summary.service.version} · uptime {fmtDuration(summary.service.uptime_seconds * 1000)} · prompt template {summary.runtime.prompt_version}
              {health && health.total > 0 ? ` · success rate ${((health.succeeded / health.total) * 100).toFixed(1)}%` : ""}
            </p>
          </Panel>

          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))", gap: 8 }}>
            <Panel title="Model usage" subtitle="Recorded provider calls with parsed usage metadata">
              {summary.models.length === 0 ? <Empty>No model calls recorded in this window.</Empty> : (
                <div style={{ overflowX: "auto" }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                      <th style={th}>Provider / model</th><th style={th}>Calls</th><th style={th}>Failed</th>
                      <th style={th}>Tokens in</th><th style={th}>Tokens out</th><th style={th}>Est. cost</th><th style={th}>Avg duration</th>
                    </tr></thead>
                    <tbody>{summary.models.map(m => (
                      <tr key={`${m.provider}/${m.model}`} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><strong>{m.model || "unknown"}</strong><div style={{ fontSize: 10, color: "var(--text-muted)" }}>{m.provider}</div></td>
                        <td style={td}>{m.calls}</td>
                        <td style={td}>{m.failed > 0 ? <span style={{ color: "#f87171", fontWeight: 600 }}>{m.failed} failed</span> : <span style={{ color: "var(--text-muted)" }}>0</span>}</td>
                        <td style={td}>{m.tokens_in}</td>
                        <td style={td}>{m.tokens_out}</td>
                        <td style={td}>{fmtCost(m.cost_usd)}</td>
                        <td style={td}>{fmtDuration(m.avg_duration_ms)}</td>
                      </tr>
                    ))}</tbody>
                  </table>
                </div>
              )}
            </Panel>

            <Panel title="Tool reliability" subtitle="Tool spans recorded during agent runs">
              {summary.tools.length === 0 ? <Empty>No tool spans recorded in this window.</Empty> : (
                <div style={{ overflowX: "auto" }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                      <th style={th}>Tool</th><th style={th}>Calls</th><th style={th}>Failed</th><th style={th}>Failure rate</th><th style={th}>Avg duration</th>
                    </tr></thead>
                    <tbody>{summary.tools.map(t => (
                      <tr key={t.tool_name} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><strong style={{ fontFamily: "var(--font-mono)", fontSize: 11 }}>{t.tool_name}</strong></td>
                        <td style={td}>{t.calls}</td>
                        <td style={td}>{t.failed}</td>
                        <td style={td}>{t.calls ? `${((t.failed / t.calls) * 100).toFixed(1)}%` : "—"}</td>
                        <td style={td}>{fmtDuration(t.avg_duration_ms)}</td>
                      </tr>
                    ))}</tbody>
                  </table>
                </div>
              )}
            </Panel>
          </div>

          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(340px, 1fr))", gap: 8 }}>
            <Panel title="Trace kinds" subtitle="Root operation categories recorded in this window">
              {summary.kinds.length === 0 ? <Empty>No traces in this window.</Empty> : (
                <div style={{ overflowX: "auto" }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                      <th style={th}>Kind</th><th style={th}>Total</th><th style={th}>Failed</th><th style={th}>Running</th><th style={th}>Avg</th>
                    </tr></thead>
                    <tbody>{summary.kinds.map(k => (
                      <tr key={k.kind} style={{ borderTop: "1px solid var(--border)" }}>
                        <td style={td}><strong>{k.kind}</strong></td>
                        <td style={td}>{k.total}</td>
                        <td style={td}>{k.failed}</td>
                        <td style={td}>{k.running}</td>
                        <td style={td}>{fmtDuration(k.avg_duration_ms)}</td>
                      </tr>
                    ))}</tbody>
                  </table>
                </div>
              )}
            </Panel>

            <Panel title="Conversation sessions" subtitle="Recorded conversation memory">
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(110px, 1fr))", gap: 8 }}>
                <Stat label="Sessions" value={summary.sessions.sessions} />
                <Stat label="Turns" value={summary.sessions.turns} />
                <Stat label="Tokens" value={summary.sessions.tokens} />
                <Stat label="Last turn" value={fmtEpoch(summary.sessions.last_turn_at)} />
              </div>
              <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0, lineHeight: 1.5 }}>
                Session counts come from durable conversation turns stored per agent + session. Explore them in Memory Explorer.
              </p>
            </Panel>
          </div>

          <Panel
            title="Recorded stage topology"
            subtitle={selectedAgent ? `Stage-level summary of recorded spans for ${selectedAgent.name}. Outer nodes are recorded stages, not a live call graph.` : "Stage-level summary of recorded spans. Outer nodes are recorded stages, not a live call graph."}
          >
            {summary.stages.length === 0 ? <Empty>No stage telemetry recorded in this window.</Empty> : (
              <>
                <Topology stages={summary.stages} workflowStages={stages} />
                <div style={{ display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "center", marginTop: 10, fontSize: 10, color: "var(--text-muted)" }}>
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}><span style={{ ...legendDot, borderColor: "var(--accent)" }} /> recorded stage, no failures</span>
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}><span style={{ ...legendDot, borderColor: "#f87171" }} /> at least one failed span</span>
                  <span>Dashed line = layout connector, not a recorded call path</span>
                </div>
                <div style={{ overflowX: "auto", marginTop: 8 }}>
                  <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                    <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                      <th style={th}>Recorded span stage</th><th style={th}>Workflow stage</th><th style={th}>Spans</th><th style={th}>Failed</th><th style={th}>Avg duration</th>
                    </tr></thead>
                    <tbody>{summary.stages.map(st => {
                      const mapped = stages.find(w => w.span_match.includes(st.stage));
                      return (
                        <tr key={st.stage} style={{ borderTop: "1px solid var(--border)" }}>
                          <td style={td}><Badge tone="#94a3b8">{st.stage}</Badge></td>
                          <td style={td}>{mapped ? `${mapped.label} · ${mapped.name}` : "—"}</td>
                          <td style={td}>{st.spans}</td>
                          <td style={td}>{st.failed > 0 ? <span style={{ color: "#f87171", fontWeight: 600 }}>{st.failed}</span> : <Status value="succeeded" />}</td>
                          <td style={td}>{fmtDuration(st.avg_duration_ms)}</td>
                        </tr>
                      );
                    })}</tbody>
                  </table>
                </div>
              </>
            )}
          </Panel>
        </>
      )}
    </div>
  );
}

function Topology({ stages, workflowStages }: { stages: OperationsStageStat[]; workflowStages: ControlPlaneStage[] }) {
  const width = 520;
  const height = 300;
  const cx = width / 2;
  const cy = height / 2;
  const radius = 98;
  const nodes = stages.slice(0, 12);
  return (
    <div style={{ overflowX: "auto" }}>
      <svg viewBox={`0 0 ${width} ${height}`} style={{ width: "100%", maxWidth: 520, minWidth: 320, height: "auto", display: "block", margin: "0 auto" }} role="img" aria-label="Stage topology">
        {nodes.map((stage, i) => {
          const angle = (i / Math.max(1, nodes.length)) * Math.PI * 2 - Math.PI / 2;
          const x = cx + radius * Math.cos(angle);
          const y = cy + radius * Math.sin(angle);
          const workflow = workflowStages.find(w => w.span_match.includes(stage.stage));
          return (
            <g key={stage.stage} style={{ cursor: "default" }}>
              <line x1={cx} y1={cy} x2={x} y2={y} stroke="var(--border)" strokeDasharray="4 4" />
              <circle cx={x} cy={y} r={20} fill={stage.failed ? "#451a03" : "var(--bg-secondary)"} stroke={stage.failed ? "#f87171" : "var(--accent)"} strokeWidth={1.4}>
                <title>{`${stage.stage}${workflow ? ` → ${workflow.label}` : ""} · ${stage.spans} span${stage.spans === 1 ? "" : "s"} · ${stage.failed} failed · avg ${Math.round(stage.avg_duration_ms)}ms`}</title>
              </circle>
              <text x={x} y={y + 2.5} textAnchor="middle" fontSize={6.5} fill="var(--text-primary)">{stage.stage.slice(0, 12)}</text>
              <text x={x} y={y + 31} textAnchor="middle" fontSize={7} fill="var(--text-muted)">{stage.spans} span{stage.spans === 1 ? "" : "s"}</text>
            </g>
          );
        })}
        <circle cx={cx} cy={cy} r={32} fill="var(--accent)" fillOpacity={0.15} stroke="var(--accent)" />
        <text x={cx} y={cy - 3} textAnchor="middle" fontSize={7.5} fill="var(--text-primary)">Agent</text>
        <text x={cx} y={cy + 7} textAnchor="middle" fontSize={7.5} fill="var(--text-primary)">runtime</text>
      </svg>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
const legendDot: React.CSSProperties = { width: 9, height: 9, borderRadius: 0, border: "1.5px solid", display: "inline-block" };
