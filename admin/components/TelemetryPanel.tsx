"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  adminAPI,
  AgentOperationsSummary,
  AgentTraceDetail,
  AgentTraceRun,
  AgentTraceSpan,
  ControlPlaneOverview,
  ControlPlaneStage,
  EnvFallbackInfo,
  MemoryFact,
  ProviderConnection,
  OperationsStageStat,
  RunAgentResult,
} from "@/lib/api";
import {
  Empty, Panel, Stat, Status, extractErr, fmtCost, fmtDate, fmtDuration, fmtEpoch,
} from "@/components/ui";
import {
  Badge, Btn, Field, FormGrid, InlineNote, Notice, Select, TextArea, TextInput, Toolbar,
  autonomyLabel, autonomyTone, statusTone,
} from "@/components/control-plane/shared";
import { Activity, Brain, Play, RefreshCw, Search } from "lucide-react";

type Props = { overview: ControlPlaneOverview; reload: () => Promise<void>; notify: (msg: string) => void };

const RANGES = [
  { label: "24h", hours: 24 },
  { label: "7d", hours: 168 },
  { label: "30d", hours: 720 },
];

export function TelemetryPanel({ overview, reload, notify }: Props) {
  const { operator, runtime } = overview;
  const stages = overview.catalog.stages;
  const activeAgents = useMemo(() => overview.agents.filter(a => a.status === "active"), [overview.agents]);
  const activeTeams = useMemo(() => overview.teams.filter(t => t.status === "active"), [overview.teams]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);
  const stageByKey = useMemo(() => new Map(stages.map(s => [s.key, s])), [stages]);

  // Telemetry state.
  const [rangeHours, setRangeHours] = useState(24);
  const [agentFilter, setAgentFilter] = useState("");
  const [summary, setSummary] = useState<AgentOperationsSummary | null>(null);
  const [traces, setTraces] = useState<AgentTraceRun[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const [selectedTraceID, setSelectedTraceID] = useState("");
  const [traceDetail, setTraceDetail] = useState<AgentTraceDetail | null>(null);
  const [spans, setSpans] = useState<AgentTraceSpan[]>([]);
  const [traceLoading, setTraceLoading] = useState(false);
  const [selectedStage, setSelectedStage] = useState("");

  // Run console state.
  const [runAgentID, setRunAgentID] = useState("");
  const [runTeamID, setRunTeamID] = useState("");
  const [runSession, setRunSession] = useState("console");
  const [runPrompt, setRunPrompt] = useState("");
  const [runBusy, setRunBusy] = useState(false);
  const [runError, setRunError] = useState("");
  const [runResult, setRunResult] = useState<RunAgentResult | null>(null);

  // Provider connections for the run console.
  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [envFallback, setEnvFallback] = useState<EnvFallbackInfo | null>(null);
  const [providersLoaded, setProvidersLoaded] = useState(false);
  const [runConnectionID, setRunConnectionID] = useState("");
  const [runModel, setRunModel] = useState("");

  // Memory explorer state.
  const [memoryAgentID, setMemoryAgentID] = useState("");
  const [memoryQuery, setMemoryQuery] = useState("");
  const [facts, setFacts] = useState<MemoryFact[]>([]);
  const [factsLoading, setFactsLoading] = useState(false);
  const [factsError, setFactsError] = useState("");

  useEffect(() => {
    if (!runAgentID && activeAgents.length > 0) setRunAgentID(activeAgents[0].id);
  }, [activeAgents, runAgentID]);
  useEffect(() => {
    if (!memoryAgentID && overview.agents.length > 0) {
      setMemoryAgentID((activeAgents[0] || overview.agents[0]).id);
    }
  }, [activeAgents, memoryAgentID, overview.agents]);

  // Load provider connections once and preselect the default connection/model.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const r = await adminAPI.listProviders();
        if (cancelled) return;
        const list = r.data.providers || [];
        setProviders(list);
        setEnvFallback(r.data.env_fallback);
        const preferred = list.find(p => p.is_default) || list[0];
        if (preferred) {
          setRunConnectionID(preferred.id);
          setRunModel(preferred.default_model || preferred.models[0] || "");
        }
      } catch {
        // Telemetry still works without provider metadata; the run console
        // shows a notice when no provider is available.
      } finally {
        if (!cancelled) setProvidersLoaded(true);
      }
    })();
    return () => { cancelled = true; };
  }, []);

  const loadTelemetry = useCallback(async () => {
    setLoading(true); setError("");
    try {
      const [ops, tr] = await Promise.all([
        adminAPI.getAgentOperations(rangeHours, agentFilter || undefined),
        adminAPI.listAgentTraces({ limit: 25, agent_id: agentFilter || undefined }),
      ]);
      setSummary(ops.data);
      setTraces(tr.data.traces || []);
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
    }
  }, [rangeHours, agentFilter]);

  useEffect(() => {
    void loadTelemetry();
    const id = setInterval(() => void loadTelemetry(), 30000);
    return () => clearInterval(id);
  }, [loadTelemetry]);

  // Keep a valid selected trace.
  useEffect(() => {
    if (selectedTraceID && traces.some(t => t.trace_id === selectedTraceID)) return;
    if (traces.length > 0) {
      setSelectedTraceID(traces[0].trace_id);
    } else {
      setSelectedTraceID(""); setTraceDetail(null); setSpans([]);
    }
  }, [traces, selectedTraceID]);

  // Load the selected trace detail.
  useEffect(() => {
    if (!selectedTraceID) return;
    let cancelled = false;
    setTraceLoading(true);
    (async () => {
      try {
        const r = await adminAPI.getAgentTrace(selectedTraceID);
        if (cancelled) return;
        setTraceDetail(r.data.trace);
        setSpans(r.data.spans || []);
      } catch {
        if (!cancelled) { setTraceDetail(null); setSpans([]); }
      } finally {
        if (!cancelled) setTraceLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [selectedTraceID]);

  // Focus the first workflow stage that has recorded spans for the selected trace.
  useEffect(() => {
    if (spans.length === 0) return;
    setSelectedStage(prev => {
      const prevDefinition = stages.find(s => s.key === prev);
      if (prevDefinition && spans.some(sp => prevDefinition.span_match.includes(sp.stage))) return prev;
      const firstMatched = stages.find(s => spans.some(sp => s.span_match.includes(sp.stage)));
      return firstMatched ? firstMatched.key : (prev || stages[0]?.key || "");
    });
  }, [spans, stages]);

  const loadFacts = useCallback(async () => {
    if (!memoryAgentID) { setFacts([]); return; }
    setFactsLoading(true); setFactsError("");
    try {
      const r = await adminAPI.listMemories(memoryAgentID, memoryQuery.trim(), 50);
      setFacts(r.data.facts || []);
    } catch (e: unknown) {
      setFactsError(extractErr(e));
    } finally {
      setFactsLoading(false);
    }
  }, [memoryAgentID, memoryQuery]);

  useEffect(() => { void loadFacts(); }, [loadFacts]);

  const selectedConnection = useMemo(() => providers.find(p => p.id === runConnectionID), [providers, runConnectionID]);
  const selectedRunAgent = runAgentID ? agentByID.get(runAgentID) : undefined;
  const providerUsable = providers.length > 0
    ? Boolean(selectedConnection) && (selectedConnection!.kind === "anthropic"
      ? selectedConnection!.has_api_key
      : selectedConnection!.has_api_key || !selectedConnection!.base_url.toLowerCase().includes("api.openai.com"))
    : Boolean(envFallback?.configured);
  const runModelOptions = useMemo(() => {
    const list: string[] = [];
    const add = (m?: string) => { const v = (m || "").trim(); if (v && !list.includes(v)) list.push(v); };
    if (selectedConnection) {
      add(selectedConnection.default_model);
      selectedConnection.models.forEach(m => add(m));
    } else if (envFallback?.model) {
      add(envFallback.model);
    }
    if (selectedRunAgent?.model) add(selectedRunAgent.model);
    return list;
  }, [selectedConnection, envFallback, selectedRunAgent]);
  const modelPlaceholder = selectedRunAgent?.model || selectedConnection?.default_model || selectedConnection?.models[0] || envFallback?.model || "model id";

  const selectRunConnection = (id: string) => {
    setRunConnectionID(id);
    const conn = providers.find(p => p.id === id);
    setRunModel(conn ? (conn.default_model || conn.models[0] || "") : "");
  };

  const runAgent = async () => {
    if (!runAgentID) { setRunError("Choose an active agent to run."); return; }
    if (!providerUsable) { setRunError("The selected model provider is not ready. Add or fix a provider connection in Model providers."); return; }
    if (!runPrompt.trim()) { setRunError("Enter a prompt for the agent."); return; }
    setRunBusy(true); setRunError(""); setRunResult(null);
    try {
      const r = await adminAPI.runAgent({
        agent_id: runAgentID,
        team_id: runTeamID || undefined,
        connection_id: providers.length > 0 && runConnectionID ? runConnectionID : undefined,
        model: runModel.trim() || undefined,
        prompt: runPrompt.trim(),
        session_id: runSession.trim() || undefined,
      });
      setRunResult(r.data);
      notify(`Agent run via ${r.data.connection_name || "Environment"} · ${r.data.model} completed in ${r.data.iterations} step${r.data.iterations === 1 ? "" : "s"} · trace ${r.data.trace_id.slice(0, 8)}…`);
      setSelectedTraceID(r.data.trace_id);
      await loadTelemetry();
      void reload();
      if (memoryAgentID === runAgentID) void loadFacts();
    } catch (e: unknown) {
      setRunError(extractErr(e));
    } finally {
      setRunBusy(false);
    }
  };

  const refreshAll = () => {
    void loadTelemetry();
    if (selectedTraceID) void adminAPI.getAgentTrace(selectedTraceID).then(r => { setTraceDetail(r.data.trace); setSpans(r.data.spans || []); }).catch(() => undefined);
    void loadFacts();
  };

  const tracesHealth = summary?.traces;
  const selectedAgentForFilter = agentFilter ? agentByID.get(agentFilter) : undefined;
  const readyStages = stages.filter(st => st.span_match.some(raw => (summary?.stages || []).some(s => s.stage === raw)));

  return (
    <div>
      {/* ── Run console ─────────────────────────────────────────────────── */}
      <Panel
        title="Run an agent"
        subtitle="Invoke an active agent through the built-in runtime. The control plane authorizes the run first and only exposes tools the agent's effective permissions allow."
        right={
          <Toolbar>
            <Badge tone="#60a5fa">{runtime.name}</Badge>
            <Badge>{runtime.connection_name || "Environment"} · {runtime.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}</Badge>
            <Badge>{runtime.model || "no default model"}</Badge>
            <Badge tone={runtime.llm_configured ? "#4ade80" : "#fbbf24"}>
              {runtime.llm_configured ? "default provider ready" : "default provider incomplete"}
            </Badge>
          </Toolbar>
        }
      >
        {!operator.can_mutate && (
          <div style={{ marginBottom: 10 }}>
            <Notice tone="info">Running agents requires the Agent Operations console permission. You can still inspect telemetry, traces and memory below.</Notice>
          </div>
        )}
        {providersLoaded && !providerUsable && (
          <div style={{ marginBottom: 10 }}>
            <Notice tone="warning">
              {providers.length === 0
                ? <>No model provider is configured. Add one in the <strong>Model providers</strong> tab (OpenAI, Anthropic, Gemini, OpenRouter, Ollama, vLLM, or any OpenAI-compatible endpoint), or set <code>MOORCTL_LLM_API_KEY</code> on the server.</>
                : <>The selected provider connection is not ready: its API key is missing. Edit it in <strong>Model providers</strong> or choose another connection.</>}
            </Notice>
          </div>
        )}
        {providersLoaded && providers.length === 0 && envFallback?.configured && (
          <div style={{ marginBottom: 10 }}>
            <Notice tone="info">
              Using the environment fallback provider ({envFallback.kind} · {envFallback.model || "no model"}). Add connections in <strong>Model providers</strong> to choose providers and models here.
            </Notice>
          </div>
        )}

        <FormGrid cols={3}>
          <Field label="Agent" hint={activeAgents.length === 0 ? "No active agents yet. Activate one in the AI Agents tab." : "Only active agents with a satisfied skill can run."}>
            <Select value={runAgentID} onChange={e => setRunAgentID(e.target.value)} disabled={!operator.can_mutate || activeAgents.length === 0}>
              {activeAgents.length === 0 && <option value="">No active agents</option>}
              {activeAgents.map(a => (
                <option key={a.id} value={a.id}>{a.name} · {autonomyLabel(a.autonomy)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Provider" hint={providers.length === 0 ? "Environment fallback configured on the server." : "Manage connections in the Model providers tab."}>
            {providers.length === 0 ? (
              <Select value="" disabled>
                <option value="">{envFallback?.configured ? `Environment · ${envFallback.kind}` : "No provider configured"}</option>
              </Select>
            ) : (
              <Select value={runConnectionID} onChange={e => selectRunConnection(e.target.value)} disabled={!operator.can_mutate}>
                {providers.map(p => (
                  <option key={p.id} value={p.id}>
                    {p.name}{p.is_default ? " · default" : ""} · {p.kind === "anthropic" ? "Anthropic" : "OpenAI-compatible"}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Field label="Model" hint={selectedConnection ? "Pick a saved model or type any model id the connection supports." : "Model used for this run."}>
            <TextInput
              list="run-model-options" value={runModel}
              onChange={e => setRunModel(e.target.value)}
              placeholder={modelPlaceholder} disabled={!operator.can_mutate}
            />
            <datalist id="run-model-options">
              {runModelOptions.map(m => <option key={m} value={m} />)}
            </datalist>
          </Field>
          <Field label="Team context" hint="Optional. Applies the team's ceiling and stricter guardrails.">
            <Select value={runTeamID} onChange={e => setRunTeamID(e.target.value)} disabled={!operator.can_mutate || activeTeams.length === 0}>
              <option value="">No team (agent permissions only)</option>
              {activeTeams.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
            </Select>
          </Field>
          <Field label="Session" hint="Conversation history and facts are scoped per agent + session.">
            <TextInput value={runSession} maxLength={80} onChange={e => setRunSession(e.target.value)} placeholder="console" disabled={!operator.can_mutate} />
          </Field>
        </FormGrid>
        {selectedConnection && (
          <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center", marginTop: 8, fontSize: 10, color: "var(--text-muted)" }}>
            <Badge tone={selectedConnection.kind === "anthropic" ? "#c084fc" : "#94a3b8"}>
              {selectedConnection.kind === "anthropic" ? "Anthropic Messages API" : "OpenAI-compatible"}
            </Badge>
            <span style={{ fontFamily: "monospace" }}>{selectedConnection.base_url}</span>
            <span>·</span>
            <span>{selectedConnection.has_api_key ? `API key saved (${selectedConnection.api_key_hint})` : "no API key (keyless endpoint)"}</span>
            <span>·</span>
            <span>{selectedConnection.models.length} saved model{selectedConnection.models.length === 1 ? "" : "s"}</span>
          </div>
        )}
        <div style={{ marginTop: 10 }}>
          <Field label="Prompt" required>
            <TextArea value={runPrompt} rows={3} maxLength={8000} onChange={e => setRunPrompt(e.target.value)}
              placeholder="e.g. Remember that my preferred currency is EUR, then confirm what you stored."
              disabled={!operator.can_mutate || runBusy} />
          </Field>
        </div>
        <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap", marginTop: 10 }}>
          <Btn variant="primary" onClick={() => void runAgent()} disabled={!operator.can_mutate || runBusy || !runAgentID || !providerUsable}>
            <Play size={12} /> {runBusy ? "Running…" : "Run agent"}
          </Btn>
          {runAgentID && agentByID.get(runAgentID) && (
            <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
              {(agentByID.get(runAgentID)?.effective_permissions || []).length} effective permissions · skills: {(agentByID.get(runAgentID)?.effective_skills || []).join(", ") || "none"}
            </span>
          )}
          <InlineNote>
            Try: “Remember that my preferred currency is EUR.” then “What is my preferred currency?” in the same session.
          </InlineNote>
        </div>
        {runError && (
          <div style={{ marginTop: 10, border: "1px solid #f8717155", borderRadius: 8, padding: "8px 10px", color: "#fca5a5", fontSize: 12, background: "var(--bg-primary)", whiteSpace: "pre-wrap", lineHeight: 1.5 }}>
            {runError}
          </div>
        )}
        {runResult && (
          <div style={{ marginTop: 12, border: "1px solid var(--border)", borderRadius: 10, padding: 12, background: "var(--bg-primary)" }}>
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
              <Badge tone={statusTone("active")}>{runResult.status}</Badge>
              <Badge>{runResult.model}</Badge>
              <Badge tone="#60a5fa">{runResult.connection_name || "Environment"} · {runResult.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}</Badge>
              {runResult.team_name && <Badge tone="#c084fc">team · {runResult.team_name}</Badge>}
              <Badge tone={autonomyTone(runResult.autonomy)}>{autonomyLabel(runResult.autonomy)}</Badge>
              {runResult.approval_required && <Badge tone="#fbbf24">human approval required for external actions</Badge>}
              <button type="button" onClick={() => setSelectedTraceID(runResult.trace_id)} style={traceLinkButton}>
                trace {runResult.trace_id.slice(0, 8)}… →
              </button>
            </div>
            <div style={{ display: "flex", gap: 12, flexWrap: "wrap", fontSize: 10, color: "var(--text-muted)", marginBottom: 8 }}>
              <span>steps: {runResult.iterations}</span>
              <span>tokens: {runResult.tokens_in} in / {runResult.tokens_out} out</span>
              <span>est. cost: {fmtCost(runResult.cost_usd)}</span>
              <span>duration: {fmtDuration(runResult.duration_ms)}</span>
              <span>session: {runResult.session_id}</span>
            </div>
            <div style={{ fontSize: 12.5, lineHeight: 1.6, color: "var(--text-primary)", whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
              {runResult.response}
            </div>
            {runResult.tool_calls.length > 0 && (
              <div style={{ marginTop: 10, borderTop: "1px solid var(--border)", paddingTop: 8 }}>
                <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.5, color: "var(--text-muted)", marginBottom: 5 }}>Tool calls</div>
                <div style={{ display: "grid", gap: 5 }}>
                  {runResult.tool_calls.map((tc, i) => (
                    <div key={i} style={{ fontSize: 11, lineHeight: 1.5 }}>
                      <span style={{ color: tc.ok ? "#4ade80" : "#f87171" }}>{tc.ok ? "✓" : "✕"}</span>{" "}
                      <strong style={{ fontFamily: "monospace" }}>{tc.name}</strong>
                      <span style={{ color: "var(--text-muted)" }}> ({fmtDuration(tc.duration_ms)})</span>{" "}
                      <span style={{ color: "var(--text-secondary)", fontFamily: "monospace", fontSize: 10 }}>{tc.arguments}</span>
                      <div style={{ color: tc.ok ? "var(--text-secondary)" : "#fca5a5", marginLeft: 14, whiteSpace: "pre-wrap" }}>{tc.result_preview}</div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </Panel>

      {/* ── Trace health ────────────────────────────────────────────────── */}
      <Panel
        title={`Trace health · ${RANGES.find(r => r.hours === rangeHours)?.label || `${rangeHours}h`}`}
        subtitle={selectedAgentForFilter
          ? `Durable root traces attributed to ${selectedAgentForFilter.name} in the selected window`
          : "Durable root traces started in the selected window"}
        right={
          <Toolbar>
            <Select value={agentFilter} onChange={e => setAgentFilter(e.target.value)} style={{ width: 190 }} aria-label="Telemetry agent filter">
              <option value="">All agents</option>
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            {RANGES.map(r => (
              <button key={r.hours} type="button" onClick={() => setRangeHours(r.hours)} style={{
                ...smallButton,
                background: rangeHours === r.hours ? "var(--accent)" : "var(--bg-secondary)",
                color: rangeHours === r.hours ? "#0f1117" : "var(--text-primary)",
              }}>{r.label}</button>
            ))}
            <Btn onClick={refreshAll} disabled={loading}><RefreshCw size={12} /> {loading ? "Refreshing…" : "Refresh"}</Btn>
          </Toolbar>
        }
      >
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{error}</div>}
        {!summary && !error && <Empty>Loading telemetry…</Empty>}
        {summary && (
          <>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 8 }}>
              <Stat label="Total traces" value={tracesHealth?.total ?? 0} />
              <Stat label="Succeeded" value={tracesHealth?.succeeded ?? 0} tone="var(--success, #4ade80)" />
              <Stat label="Failed" value={tracesHealth?.failed ?? 0} tone={tracesHealth?.failed ? "var(--danger, #f87171)" : undefined} />
              <Stat label="Running" value={tracesHealth?.running ?? 0} tone={tracesHealth?.running ? "var(--warning, #fbbf24)" : undefined} />
              <Stat label="Avg duration" value={tracesHealth?.total ? fmtDuration(tracesHealth.avg_duration_ms) : "—"} />
              <Stat label="Tokens" value={tracesHealth?.total_tokens ?? 0} />
              <Stat label="Estimated cost" value={tracesHealth?.total ? fmtCost(tracesHealth.total_cost_usd) : "—"} />
            </div>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0, lineHeight: 1.5 }}>{summary.cost_note}</p>
            <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 4, marginBottom: 0 }}>
              Service {summary.service.name} v{summary.service.version} · uptime {fmtDuration(summary.service.uptime_seconds * 1000)} · prompt template {summary.runtime.prompt_version}
            </p>
          </>
        )}
      </Panel>

      {/* ── 11-stage workflow for the selected trace ───────────────────── */}
      <Panel
        title="11-stage workflow"
        subtitle={`Select a trace to see its recorded stage path. Stages with no recorded spans are shown as skipped, not inferred.${summary && summary.stages.length > 0 && readyStages.length > 0 ? ` Stages with recorded spans in this window: ${readyStages.map(s => s.name).join(", ")}.` : ""}`}
        right={
          <Select value={selectedTraceID} onChange={e => setSelectedTraceID(e.target.value)} style={{ width: 300, maxWidth: "100%" }} aria-label="Select trace">
            <option value="">Select a trace</option>
            {traces.map(t => (
              <option key={t.trace_id} value={t.trace_id}>
                {t.kind} · {t.agent_name || "unknown agent"} · {t.trace_id.slice(0, 8)} · {t.status}
              </option>
            ))}
          </Select>
        }
      >
        {!selectedTraceID ? <Empty>No trace selected yet. Run an agent above to record one.</Empty> : (
          <div style={{ display: "grid", gap: 10 }}>
            {traceDetail && (
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                <Status value={traceDetail.status} />
                <strong>{traceDetail.agent_name || "Unknown agent"}</strong>
                {traceDetail.team_name && <Badge tone="#c084fc">team · {traceDetail.team_name}</Badge>}
                <span style={{ color: "var(--text-muted)" }}>{traceDetail.kind} · {traceDetail.model || "unknown model"}</span>
                <span style={{ color: "var(--text-muted)" }}>{fmtDuration(traceDetail.duration_ms)} · {traceDetail.total_tokens} tokens · {fmtCost(traceDetail.total_cost_usd)}</span>
                <span style={{ color: "var(--text-muted)" }}>started {fmtDate(traceDetail.started_at)}</span>
                {traceLoading && <span style={{ color: "var(--text-muted)" }}>loading spans…</span>}
              </div>
            )}
            {traceDetail?.error && <div style={{ color: "#fca5a5", fontSize: 11 }}>{traceDetail.error}</div>}
            <div style={{ display: "flex", gap: 6, overflowX: "auto", paddingBottom: 4 }}>
              {stages.map(stage => {
                const matched = spans.filter(s => stage.span_match.includes(s.stage));
                const failed = matched.some(s => s.status === "failed");
                const running = matched.some(s => s.status === "running");
                const status = failed ? "failed" : running ? "running" : matched.length ? "succeeded" : "skipped";
                const duration = matched.reduce((sum, s) => sum + s.duration_ms, 0);
                const tokens = matched.reduce((sum, s) => sum + s.tokens_in + s.tokens_out, 0);
                const cost = matched.reduce((sum, s) => sum + Number(s.cost_usd || 0), 0);
                return (
                  <button key={stage.key} type="button" onClick={() => setSelectedStage(stage.key)} style={{
                    minWidth: 128, padding: 8, borderRadius: 8, textAlign: "left", cursor: "pointer",
                    border: `1px solid ${selectedStage === stage.key ? "var(--accent)" : "var(--border)"}`,
                    background: selectedStage === stage.key ? "var(--bg-tertiary)" : "var(--bg-primary)",
                    color: "var(--text-primary)",
                  }}>
                    <div style={{ fontSize: 9, color: "var(--text-muted)", letterSpacing: 0.4 }}>{stage.label}</div>
                    <div style={{ marginTop: 4 }}><Status value={status} /></div>
                    <div style={{ fontSize: 9, color: "var(--text-muted)", marginTop: 4 }}>
                      {matched.length ? `${fmtDuration(duration)} · ${tokens} tok` : "no spans"}
                    </div>
                    <div style={{ fontSize: 9, color: "var(--text-muted)" }}>{cost ? fmtCost(cost) : "no cost"}</div>
                  </button>
                );
              })}
            </div>
            <StageDetail stage={stageByKey.get(selectedStage)} spans={spans} />
          </div>
        )}
      </Panel>

      {/* ── Topology ────────────────────────────────────────────────────── */}
      <Panel
        title="Agent topology"
        subtitle={selectedAgentForFilter
          ? "Stage-level summary of recorded spans for this agent in the selected window. The center is the runtime; outer nodes are recorded stages, not a live call graph."
          : "Stage-level summary of recorded spans in the selected window. The center is the runtime; outer nodes are recorded stages, not a live call graph."}>
        {!summary || summary.stages.length === 0 ? <Empty>No stage telemetry recorded in this window.</Empty> : (
          <>
            <Topology stages={summary.stages} workflowStages={stages} onSelect={key => setSelectedStage(key)} />
            <div style={{ display: "flex", gap: 14, flexWrap: "wrap", justifyContent: "center", marginTop: 10, fontSize: 10, color: "var(--text-muted)" }}>
              <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}><span style={{ ...legendDot, borderColor: "var(--accent)" }} /> recorded stage, no failures</span>
              <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}><span style={{ ...legendDot, borderColor: "#f87171" }} /> at least one failed span</span>
              <span>Dashed line = layout connector, not a recorded call path</span>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", gap: 10, marginTop: 12 }}>
              <div style={explainerCard}>
                <div style={explainerTitle}>Reading this view</div>
                <p style={explainerText}>
                  Each outer node aggregates recorded spans by runtime stage over the canonical pipeline: listen → identify → classify → research → match → evaluate value → draft → validate → approve → execute → learn. A stage appears only when telemetry was recorded for it; absent stages were skipped or not reached. This is recorded telemetry and never reruns or changes anything.
                </p>
              </div>
              <div style={explainerCard}>
                <div style={explainerTitle}>Runtime span stages</div>
                <p style={explainerText}>
                  Model calls record a <code>model_call</code> span (mapped to Draft), memory lookups record <code>retrieval</code> (Research), tool calls record <code>tool</code> (Research) and fact writes record <code>learning</code> (Learn). Connect your own executors to emit <code>execution</code>, <code>approval</code> and other stages through the same trace store.
                </p>
              </div>
            </div>
          </>
        )}
      </Panel>

      {/* ── Model usage and tool reliability ───────────────────────────── */}
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))", gap: 16 }}>
        <Panel title="Model usage" subtitle="Recorded provider calls with parsed usage metadata">
          {!summary || summary.models.length === 0 ? (
            <Empty>No model calls recorded in this window. Model telemetry is instrumented; this state means no calls occurred.</Empty>
          ) : (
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
          {!summary || summary.tools.length === 0 ? (
            <Empty>No tool spans recorded in this window. Tool telemetry is instrumented; this state means no tools were called.</Empty>
          ) : (
            <div style={{ overflowX: "auto" }}>
              <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
                <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                  <th style={th}>Tool</th><th style={th}>Calls</th><th style={th}>Failed</th><th style={th}>Failure rate</th><th style={th}>Avg duration</th>
                </tr></thead>
                <tbody>{summary.tools.map(t => (
                  <tr key={t.tool_name} style={{ borderTop: "1px solid var(--border)" }}>
                    <td style={td}><strong style={{ fontFamily: "monospace", fontSize: 11 }}>{t.tool_name}</strong></td>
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

      {/* ── Recent traces archive ──────────────────────────────────────── */}
      <Panel
        title="Recent traces"
        subtitle="Every run records a durable root trace with spans, token usage, estimated cost and clickable stage detail above."
        right={<Badge><Activity size={11} /> {traces.length} traces</Badge>}
      >
        {traces.length === 0 ? <Empty>No traces recorded in this window.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Trace</th><th style={th}>Kind</th><th style={th}>Agent</th><th style={th}>Status</th>
                <th style={th}>Duration</th><th style={th}>Tokens</th><th style={th}>Est. cost</th><th style={th}>Started</th>
              </tr></thead>
              <tbody>{traces.map(t => (
                <tr key={t.trace_id} onClick={() => setSelectedTraceID(t.trace_id)} style={{
                  borderTop: "1px solid var(--border)", cursor: "pointer",
                  background: selectedTraceID === t.trace_id ? "var(--bg-tertiary)" : "transparent",
                }}>
                  <td style={{ ...td, fontFamily: "monospace", color: "var(--accent)" }}>{t.trace_id.slice(0, 12)}…</td>
                  <td style={td}>{t.kind}</td>
                  <td style={td}>{t.agent_name || "—"}{t.team_name ? ` · ${t.team_name}` : ""}</td>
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

      {/* ── Sessions and recent turns ──────────────────────────────────── */}
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))", gap: 16 }}>
        <Panel title="Agent sessions" subtitle={selectedAgentForFilter ? `Conversation memory for ${selectedAgentForFilter.name}` : "Recorded conversation memory across agents"}>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(110px, 1fr))", gap: 8 }}>
            <Stat label="Sessions" value={summary?.sessions.sessions ?? 0} />
            <Stat label="Turns" value={summary?.sessions.turns ?? 0} />
            <Stat label="Tokens" value={summary?.sessions.tokens ?? 0} />
            <Stat label="Last turn" value={fmtEpoch(summary?.sessions.last_turn_at)} />
          </div>
          <p style={{ fontSize: 11, color: "var(--text-muted)", marginTop: 10, marginBottom: 0, lineHeight: 1.5 }}>
            Session telemetry comes from durable conversation turns stored per agent + session, not transient process counters.
          </p>
        </Panel>

        <Panel title="Trace kinds" subtitle="Root operation categories recorded in this window">
          {!summary || summary.kinds.length === 0 ? <Empty>No traces in this window.</Empty> : (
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
      </div>

      <Panel title="Recent agent turns" subtitle={selectedAgentForFilter ? `Newest recorded turns for ${selectedAgentForFilter.name}` : "Newest recorded turns across sessions"}>
        {!summary || summary.recent_turns.length === 0 ? <Empty>No agent turns recorded yet. Run an agent to start a session.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>When</th><th style={th}>Agent</th><th style={th}>Role</th><th style={th}>Session</th><th style={th}>Preview</th><th style={th}>Tokens</th>
              </tr></thead>
              <tbody>{summary.recent_turns.map(t => (
                <tr key={t.id} style={{ borderTop: "1px solid var(--border)" }}>
                  <td style={{ ...td, whiteSpace: "nowrap" }}>{fmtDate(t.created_at)}</td>
                  <td style={td}>{t.agent_name || "—"}</td>
                  <td style={td}><strong>{t.role}</strong></td>
                  <td style={{ ...td, fontFamily: "monospace", fontSize: 11 }}>{t.session_id}</td>
                  <td style={{ ...td, maxWidth: 520 }}>{t.content_preview || "—"}</td>
                  <td style={td}>{t.token_count}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      {/* ── Memory explorer ────────────────────────────────────────────── */}
      <Panel
        title="Memory facts"
        subtitle="Durable facts stored by agents through the store_memory tool. Facts are scoped per agent and injected into the prompt when relevant."
        right={
          <Toolbar>
            <Select value={memoryAgentID} onChange={e => setMemoryAgentID(e.target.value)} style={{ width: 190 }} aria-label="Memory agent filter">
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            <div style={{ position: "relative" }}>
              <Search size={12} style={{ position: "absolute", left: 8, top: 9, color: "var(--text-muted)" }} />
              <TextInput value={memoryQuery} onChange={e => setMemoryQuery(e.target.value)} placeholder="Search facts…" style={{ width: 200, paddingLeft: 26 }} />
            </div>
            <Btn onClick={() => void loadFacts()} disabled={factsLoading}><Brain size={12} /> {factsLoading ? "Loading…" : "Refresh"}</Btn>
          </Toolbar>
        }
      >
        {factsError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{factsError}</div>}
        {overview.agents.length === 0 ? <Empty>No agents exist yet.</Empty> : facts.length === 0 ? (
          <Empty>
            {factsLoading ? "Loading facts…" : memoryQuery.trim()
              ? "No stored facts match this search."
              : "No durable facts stored yet for this agent. Give it a skill that requires ai:memory.write (such as Memory capture) and ask it to remember something."}
          </Empty>
        ) : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Fact</th><th style={th}>Content</th><th style={th}>Updated</th>
              </tr></thead>
              <tbody>{facts.map(fact => (
                <tr key={fact.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, fontFamily: "monospace", fontSize: 11, whiteSpace: "nowrap" }}>{fact.key}</td>
                  <td style={{ ...td, maxWidth: 640, whiteSpace: "pre-wrap" }}>{fact.content}</td>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(fact.updated_at)}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      {/* ── Runtime tools reference ────────────────────────────────────── */}
      <Panel title="Runtime tools" subtitle="Built-in tools available to agents. Each tool is only offered when the agent's effective permissions include all of its requirements.">
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(250px, 1fr))", gap: 8 }}>
          {runtime.tools.map(tool => (
            <div key={tool.name} style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 9, background: "var(--bg-primary)" }}>
              <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                <strong style={{ fontSize: 12, fontFamily: "monospace" }}>{tool.name}</strong>
                {tool.required_permissions.length === 0
                  ? <Badge tone="#4ade80">no permission needed</Badge>
                  : tool.required_permissions.map(p => <Badge key={p} tone="#60a5fa">{p}</Badge>)}
              </div>
              <div style={{ fontSize: 11, color: "var(--text-muted)", lineHeight: 1.5 }}>{tool.description}</div>
            </div>
          ))}
        </div>
      </Panel>
    </div>
  );
}

// ── Stage detail ─────────────────────────────────────────────────────────────

function StageDetail({ stage, spans }: { stage?: ControlPlaneStage; spans: AgentTraceSpan[] }) {
  if (!stage) return null;
  const matched = spans.filter(s => stage.span_match.includes(s.stage));
  return (
    <div style={{ border: "1px solid var(--border)", borderRadius: 8, padding: 10, background: "var(--bg-primary)" }}>
      <div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 4, flexWrap: "wrap" }}>
        <strong style={{ fontSize: 12 }}>{stage.label} · {stage.name}</strong>
        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>{matched.length} span{matched.length === 1 ? "" : "s"}</span>
        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>recorded stages: {stage.span_match.join(", ")}</span>
      </div>
      <div style={{ fontSize: 11, color: "var(--text-muted)", marginBottom: 8, lineHeight: 1.5 }}>{stage.description}</div>
      {matched.length === 0 ? <Empty>No recorded span for this stage in the selected trace. It was skipped or not reached.</Empty> : (
        <div style={{ display: "grid", gap: 8 }}>
          {matched.map(span => (
            <div key={span.id} style={{ borderTop: "1px solid var(--border)", paddingTop: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", fontSize: 11 }}>
                <strong>{span.name}</strong>
                <Status value={span.status} />
                <span style={{ color: "var(--text-muted)" }}>{fmtDuration(span.duration_ms)}</span>
                {span.tool_name && <Badge tone="#94a3b8">tool · {span.tool_name}</Badge>}
                {span.model && <span style={{ color: "var(--text-muted)" }}>{span.model} · {span.prompt_version}</span>}
                {(span.tokens_in > 0 || span.tokens_out > 0) && <span style={{ color: "var(--text-muted)" }}>{span.tokens_in} in / {span.tokens_out} out · {fmtCost(span.cost_usd)}</span>}
              </div>
              {span.error && <div style={{ fontSize: 10, color: "#fca5a5", marginTop: 3 }}>{span.error}</div>}
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 8, marginTop: 6 }}>
                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>Input</div><JsonMini value={span.input} /></div>
                <div><div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>Output</div><JsonMini value={span.output} /></div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function JsonMini({ value }: { value: unknown }) {
  let text = "";
  try { text = typeof value === "string" ? value : JSON.stringify(value); } catch { text = String(value); }
  if (text.length > 500) text = text.slice(0, 500) + "…";
  return <pre style={{ margin: 0, padding: 6, borderRadius: 5, background: "var(--bg-secondary)", border: "1px solid var(--border)", fontSize: 10, overflowX: "auto", maxHeight: 140, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>{text || "—"}</pre>;
}

// ── Topology ─────────────────────────────────────────────────────────────────

function Topology({ stages, workflowStages, onSelect }: {
  stages: OperationsStageStat[];
  workflowStages: ControlPlaneStage[];
  onSelect: (key: string) => void;
}) {
  const width = 520;
  const height = 300;
  const cx = width / 2;
  const cy = height / 2;
  const radius = 98;
  const nodes = stages.slice(0, 12);
  return (
    <div style={{ overflowX: "auto" }}>
      <svg viewBox={`0 0 ${width} ${height}`} style={{ width: "100%", maxWidth: 520, minWidth: 320, height: "auto", display: "block", margin: "0 auto" }} role="img" aria-label="Agent topology">
        {nodes.map((stage, i) => {
          const angle = (i / Math.max(1, nodes.length)) * Math.PI * 2 - Math.PI / 2;
          const x = cx + radius * Math.cos(angle);
          const y = cy + radius * Math.sin(angle);
          const workflow = workflowStages.find(w => w.span_match.includes(stage.stage));
          return (
            <g key={stage.stage} onClick={() => workflow && onSelect(workflow.key)} style={{ cursor: "pointer" }}>
              <line x1={cx} y1={cy} x2={x} y2={y} stroke="var(--border)" strokeDasharray="4 4" />
              <circle cx={x} cy={y} r={20} fill={stage.failed ? "#451a03" : "var(--bg-secondary)"} stroke={stage.failed ? "#f87171" : "var(--accent)"} strokeWidth={1.4}>
                <title>{`${stage.stage} · ${stage.spans} span${stage.spans === 1 ? "" : "s"} · ${stage.failed} failed · avg ${Math.round(stage.avg_duration_ms)}ms`}</title>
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

// ── Styles ───────────────────────────────────────────────────────────────────

const th: React.CSSProperties = { padding: "6px 8px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap" };
const td: React.CSSProperties = { padding: "6px 8px", verticalAlign: "top" };
const smallButton: React.CSSProperties = {
  padding: "8px 10px", borderRadius: 8, border: "1px solid var(--border)",
  color: "var(--text-primary)", cursor: "pointer", fontSize: 12,
};
const traceLinkButton: React.CSSProperties = {
  background: "none", border: "none", padding: 0, cursor: "pointer", fontFamily: "monospace",
  fontSize: 11, color: "var(--accent)", textDecoration: "underline",
};
const legendDot: React.CSSProperties = { width: 9, height: 9, borderRadius: "50%", border: "1.5px solid", display: "inline-block" };
const explainerCard: React.CSSProperties = { border: "1px solid var(--border)", borderRadius: 8, padding: 9, background: "var(--bg-primary)" };
const explainerTitle: React.CSSProperties = { fontSize: 11, fontWeight: 700, marginBottom: 4 };
const explainerText: React.CSSProperties = { fontSize: 10, color: "var(--text-muted)", lineHeight: 1.5, margin: 0 };
