"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "next/navigation";
import {
  adminAPI, AgentTraceDetail, AgentTraceRun, AgentTraceSpan, ControlPlaneStage,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, JsonBlock, Panel, Status, extractErr, fmtCost, fmtDate, fmtDuration } from "@/components/ui";
import { Badge, Select, Toolbar } from "@/components/control-plane/shared";
import { JsonMini, StageDetail, TraceStageStrip } from "@/components/trace-view";
import { Activity } from "lucide-react";

export function TracesPage() {
  const { overview } = useConsole();
  const searchParams = useSearchParams();
  const stages = overview.catalog.stages;
  const stageByKey = useMemo(() => new Map(stages.map(s => [s.key, s])), [stages]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);

  const [statusFilter, setStatusFilter] = useState("");
  const [agentFilter, setAgentFilter] = useState("");
  const [traces, setTraces] = useState<AgentTraceRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const [selectedTraceID, setSelectedTraceID] = useState(searchParams.get("trace") || "");
  const [detail, setDetail] = useState<AgentTraceDetail | null>(null);
  const [spans, setSpans] = useState<AgentTraceSpan[]>([]);
  const [detailLoading, setDetailLoading] = useState(false);
  const [selectedStage, setSelectedStage] = useState("");

  const loadTraces = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listAgentTraces({
        limit: 50, status: statusFilter || undefined, agent_id: agentFilter || undefined,
      });
      setTraces(r.data.traces || []);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [statusFilter, agentFilter]);

  useEffect(() => { void loadTraces(); }, [loadTraces]);

  // Keep a valid selected trace (honouring ?trace=<id> deep links).
  useEffect(() => {
    if (selectedTraceID && traces.some(t => t.trace_id === selectedTraceID)) return;
    if (traces.length > 0) setSelectedTraceID(traces[0].trace_id);
    else if (!loading) { setDetail(null); setSpans([]); }
  }, [traces, selectedTraceID, loading]);

  useEffect(() => {
    if (!selectedTraceID) return;
    let cancelled = false;
    setDetailLoading(true);
    (async () => {
      try {
        const r = await adminAPI.getAgentTrace(selectedTraceID);
        if (cancelled) return;
        setDetail(r.data.trace);
        setSpans(r.data.spans || []);
      } catch {
        if (!cancelled) { setDetail(null); setSpans([]); }
      } finally {
        if (!cancelled) setDetailLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [selectedTraceID]);

  // Focus the first workflow stage that has recorded spans for this trace.
  useEffect(() => {
    if (spans.length === 0) return;
    setSelectedStage(prev => {
      const prevDefinition = stages.find(s => s.key === prev);
      if (prevDefinition && spans.some(sp => prevDefinition.span_match.includes(sp.stage))) return prev;
      const firstMatched = stages.find(s => spans.some(sp => s.span_match.includes(sp.stage)));
      return firstMatched ? firstMatched.key : (prev || stages[0]?.key || "");
    });
  }, [spans, stages]);

  const selectTrace = (id: string) => {
    setSelectedTraceID(id);
    setDetail(null);
    setSpans([]);
    window.history.replaceState(null, "", id ? `/traces?trace=${encodeURIComponent(id)}` : "/traces");
  };

  return (
    <div>
      <PageHeader
        icon={<Activity size={19} />}
        title="Execution Traces"
        subtitle="Every run records a durable root trace with spans, model calls, token usage, estimated cost and stage detail. Select a trace to inspect its workflow path; stages without recorded spans are shown as skipped, never inferred."
        badge={<Badge tone="#60a5fa"><Activity size={11} /> {traces.length} traces</Badge>}
        onRefresh={() => loadTraces(true)}
        refreshing={refreshing}
      />
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 10 }}>{error}</div>}

      <Panel
        title="Trace archive"
        subtitle="Newest root traces first. Filters apply to the archive query."
        right={
          <Toolbar>
            <Select value={statusFilter} onChange={e => setStatusFilter(e.target.value)} style={{ width: 140 }} aria-label="Filter by status">
              <option value="">All statuses</option>
              <option value="succeeded">succeeded</option>
              <option value="failed">failed</option>
              <option value="running">running</option>
              <option value="cancelled">cancelled</option>
            </Select>
            <Select value={agentFilter} onChange={e => setAgentFilter(e.target.value)} style={{ width: 180 }} aria-label="Filter by agent">
              <option value="">All agents</option>
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
          </Toolbar>
        }
      >
        {loading ? <Empty>Loading traces…</Empty> : traces.length === 0 ? <Empty>No traces match this query. Run an agent from the Run Console to record one.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Trace</th><th style={th}>Kind</th><th style={th}>Agent</th><th style={th}>Provider / model</th>
                <th style={th}>Status</th><th style={th}>Duration</th><th style={th}>Tokens</th><th style={th}>Est. cost</th><th style={th}>Started</th>
              </tr></thead>
              <tbody>{traces.map(t => (
                <tr key={t.trace_id} onClick={() => selectTrace(t.trace_id)} style={{
                  borderTop: "1px solid var(--border)", cursor: "pointer",
                  background: selectedTraceID === t.trace_id ? "var(--bg-tertiary)" : "transparent",
                }}>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", color: "var(--accent)" }}>{t.trace_id.slice(0, 12)}…</td>
                  <td style={td}>{t.kind}</td>
                  <td style={td}>{t.agent_name || "—"}{t.team_name ? ` · ${t.team_name}` : ""}</td>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 10 }}>{t.model || "unknown"}</td>
                  <td style={td}><Status value={t.status} /></td>
                  <td style={td}>{fmtDuration(t.duration_ms)}</td>
                  <td style={td}>{t.total_tokens}</td>
                  <td style={td}>{fmtCost(t.total_cost_usd)}</td>
                  <td style={{ ...td, whiteSpace: "nowrap" }}>{fmtDate(t.started_at)}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      {selectedTraceID && (
        <Panel
          title={`Trace detail · ${selectedTraceID.slice(0, 8)}…`}
          subtitle={detail
            ? `${detail.kind} · ${detail.agent_name || "Unknown agent"}${detail.team_name ? ` · team ${detail.team_name}` : ""} · prompt template ${detail.prompt_version || "—"}`
            : "Loading trace detail…"}
          right={detail ? (
            <Toolbar>
              <Status value={detail.status} />
              <Badge tone="#60a5fa">{detail.model || "unknown model"}</Badge>
              <Badge>{fmtDuration(detail.duration_ms)} · {detail.total_tokens} tok · {fmtCost(detail.total_cost_usd)}</Badge>
              {detailLoading && <span style={{ fontSize: 10, color: "var(--text-muted)" }}>refreshing…</span>}
            </Toolbar>
          ) : undefined}
        >
          {!detail ? <Empty>{detailLoading ? "Loading trace detail…" : "Trace not found."}</Empty> : (
            <div style={{ display: "grid", gap: 8 }}>
              {detail.error && <div style={{ color: "#fca5a5", fontSize: 11 }}>{detail.error}</div>}
              <div style={{ display: "flex", gap: 8, flexWrap: "wrap", fontSize: 10, color: "var(--text-muted)" }}>
                <span>started {fmtDate(detail.started_at)}</span>
                {detail.finished_at && <span>finished {fmtDate(detail.finished_at)}</span>}
                {detail.agent_id && <span>agent key: {agentByID.get(detail.agent_id)?.key || detail.agent_id.slice(0, 8)}</span>}
              </div>

              <div>
                <div className="section-title" style={{ marginBottom: 6 }}>Workflow path · recorded spans only</div>
                <TraceStageStrip stages={stages} spans={spans} selectedStage={selectedStage} onSelectStage={setSelectedStage} />
              </div>
              <StageDetail stage={stageByKey.get(selectedStage)} spans={spans} />

              <div>
                <div className="section-title" style={{ marginBottom: 6 }}>Spans ({spans.length})</div>
                {spans.length === 0 ? <Empty>No spans recorded for this trace.</Empty> : (
                  <div style={{ overflowX: "auto" }}>
                    <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
                      <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                        <th style={th}>#</th><th style={th}>Stage</th><th style={th}>Name</th><th style={th}>Status</th>
                        <th style={th}>Duration</th><th style={th}>Model / tool</th><th style={th}>Tokens</th><th style={th}>Est. cost</th><th style={th}>Detail</th>
                      </tr></thead>
                      <tbody>{spans.map((span, i) => (
                        <tr key={span.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                          <td style={td}>{i + 1}</td>
                          <td style={td}><Badge tone="#94a3b8">{span.stage}</Badge></td>
                          <td style={td}><strong>{span.name}</strong>{span.tool_name ? ` · ${span.tool_name}` : ""}</td>
                          <td style={td}><Status value={span.status} /></td>
                          <td style={td}>{fmtDuration(span.duration_ms)}</td>
                          <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 10 }}>{span.model || "—"}</td>
                          <td style={td}>{span.tokens_in + span.tokens_out || "—"}</td>
                          <td style={td}>{span.cost_usd ? fmtCost(span.cost_usd) : "—"}</td>
                          <td style={td}>
                            {span.error && <div style={{ color: "#fca5a5", fontSize: 10, marginBottom: 4 }}>{span.error}</div>}
                            <details>
                              <summary style={{ cursor: "pointer", color: "var(--accent)", fontSize: 10 }}>input / output</summary>
                              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(200px, 1fr))", gap: 6, marginTop: 5, minWidth: 280 }}>
                                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 2 }}>Input</div><JsonMini value={span.input} /></div>
                                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 2 }}>Output</div><JsonMini value={span.output} /></div>
                              </div>
                            </details>
                          </td>
                        </tr>
                      ))}</tbody>
                    </table>
                  </div>
                )}
              </div>

              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(280px, 1fr))", gap: 8 }}>
                <div><div className="kv-label" style={{ marginBottom: 4 }}>Trace input</div><JsonBlock value={detail.input} max={4000} /></div>
                <div><div className="kv-label" style={{ marginBottom: 4 }}>Trace output</div><JsonBlock value={detail.output} max={4000} /></div>
              </div>
            </div>
          )}
        </Panel>
      )}
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
