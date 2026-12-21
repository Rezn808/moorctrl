"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import {
  adminAPI, EnvFallbackInfo, ProviderConnection, RunAgentResult,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { Panel, extractErr, fmtCost, fmtDuration } from "@/components/ui";
import {
  Badge, Btn, Field, FormGrid, InlineNote, Notice, Select, TextArea, TextInput, Toolbar,
  autonomyLabel, autonomyTone, statusTone,
} from "@/components/control-plane/shared";
import { Play } from "lucide-react";

export function RunConsole({ onRunComplete }: { onRunComplete?: (result: RunAgentResult) => void }) {
  const { overview, reload, notify } = useConsole();
  const { operator, runtime } = overview;
  const activeAgents = useMemo(() => overview.agents.filter(a => a.status === "active"), [overview.agents]);
  const activeTeams = useMemo(() => overview.teams.filter(t => t.status === "active"), [overview.teams]);
  const agentByID = useMemo(() => new Map(overview.agents.map(a => [a.id, a])), [overview.agents]);

  const [providers, setProviders] = useState<ProviderConnection[]>([]);
  const [envFallback, setEnvFallback] = useState<EnvFallbackInfo | null>(null);
  const [providersLoaded, setProvidersLoaded] = useState(false);
  const [runConnectionID, setRunConnectionID] = useState("");
  const [runModel, setRunModel] = useState("");

  const [runAgentID, setRunAgentID] = useState("");
  const [runTeamID, setRunTeamID] = useState("");
  const [runSession, setRunSession] = useState("console");
  const [runPrompt, setRunPrompt] = useState("");
  const [runBusy, setRunBusy] = useState(false);
  const [runError, setRunError] = useState("");
  const [runResult, setRunResult] = useState<RunAgentResult | null>(null);

  useEffect(() => {
    if (!runAgentID && activeAgents.length > 0) setRunAgentID(activeAgents[0].id);
  }, [activeAgents, runAgentID]);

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
    if (!providerUsable) { setRunError("The selected model provider is not ready. Use Connect a model on the Command Centre, or fix the connection in Model Providers."); return; }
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
      await reload();
      onRunComplete?.(r.data);
    } catch (e: unknown) {
      setRunError(extractErr(e));
    } finally {
      setRunBusy(false);
    }
  };

  return (
    <Panel
      title="Run an agent"
      subtitle="Invoke an active agent through the built-in runtime. The control plane authorizes the run first and only exposes tools the agent's effective permissions allow."
      right={
        <Toolbar>
          <Badge tone="#60a5fa">{runtime.name}</Badge>
          {runtime.providers_count === 0 && !runtime.llm_configured
            ? <Badge>no provider connected</Badge>
            : <Badge>{runtime.connection_name || "Environment"} · {runtime.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}</Badge>}
          {runtime.model && <Badge>{runtime.model}</Badge>}
          <Badge tone={runtime.llm_configured ? "#4ade80" : "#fbbf24"}>
            {runtime.llm_configured ? "default provider ready" : "default provider incomplete"}
          </Badge>
        </Toolbar>
      }
    >
      {!operator.can_mutate && (
        <div style={{ marginBottom: 10 }}>
          <Notice tone="info">Running agents requires the Agent Operations console permission. You can still inspect telemetry, traces and memory.</Notice>
        </div>
      )}
      {providersLoaded && !providerUsable && (
        <div style={{ marginBottom: 10 }}>
          <Notice tone="warning">
            {providers.length === 0
              ? <>No model provider is configured. Use <strong>Connect a model</strong> on the Command Centre (OpenAI, Anthropic, Gemini, OpenRouter, Ollama, vLLM, or any OpenAI-compatible endpoint), or set <code>MOORCTL_LLM_API_KEY</code> on the server.</>
              : <>The selected provider connection is not ready: its API key is missing. Edit it in <strong>Model Providers</strong> or choose another connection.</>}
          </Notice>
        </div>
      )}
      {providersLoaded && providers.length === 0 && envFallback?.configured && (
        <div style={{ marginBottom: 10 }}>
          <Notice tone="info">
            Using the environment fallback provider ({envFallback.kind} · {envFallback.model || "no model"}). Use <strong>Connect a model</strong> on the Command Centre to choose providers and models here.
          </Notice>
        </div>
      )}

      <FormGrid cols={3}>
        <Field label="Agent" hint={activeAgents.length === 0 ? "No active agents yet. Activate one in AI Agents." : "Only active agents with a satisfied skill can run."}>
          <Select value={runAgentID} onChange={e => setRunAgentID(e.target.value)} disabled={!operator.can_mutate || activeAgents.length === 0}>
            {activeAgents.length === 0 && <option value="">No active agents</option>}
            {activeAgents.map(a => (
              <option key={a.id} value={a.id}>{a.name} · {autonomyLabel(a.autonomy)}</option>
            ))}
          </Select>
        </Field>
        <Field label="Provider" hint={providers.length === 0 ? "Environment fallback configured on the server." : "Manage connections in Model Providers."}>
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
          <span style={{ fontFamily: "var(--font-mono)" }}>{selectedConnection.base_url}</span>
          <span>·</span>
          <span>{selectedConnection.has_api_key ? `API key saved (${selectedConnection.api_key_hint})` : "no API key (keyless endpoint)"}</span>
          <span>·</span>
          <span>{selectedConnection.models.length} saved model{selectedConnection.models.length === 1 ? "" : "s"}</span>
        </div>
      )}

      <div style={{ marginTop: 8 }}>
        <Field label="Prompt" required>
          <TextArea value={runPrompt} rows={3} maxLength={8000} onChange={e => setRunPrompt(e.target.value)}
            placeholder="e.g. Remember that my preferred currency is EUR, then confirm what you stored."
            disabled={!operator.can_mutate || runBusy} />
        </Field>
      </div>
      <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", marginTop: 8 }}>
        <Btn variant="primary" onClick={() => void runAgent()} disabled={!operator.can_mutate || runBusy || !runAgentID || !providerUsable}>
          <Play size={12} /> {runBusy ? "Running…" : "Run agent"}
        </Btn>
        {runAgentID && selectedRunAgent && (
          <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
            {selectedRunAgent.effective_permissions.length} effective permissions · skills: {selectedRunAgent.effective_skills.join(", ") || "none"}
          </span>
        )}
        <InlineNote>
          Try: “Remember that my preferred currency is EUR.” then “What is my preferred currency?” in the same session.
        </InlineNote>
      </div>
      {runError && (
        <div style={{ marginTop: 8, border: "1px solid #f8717155", borderLeft: "2px solid #f87171", borderRadius: 0, padding: "6px 8px", color: "#fca5a5", fontSize: 11.5, background: "var(--tint-neutral)", whiteSpace: "pre-wrap", lineHeight: 1.45 }}>
          {runError}
        </div>
      )}
      {runResult && (
        <div style={{ marginTop: 8, border: "1px solid var(--border)", borderLeft: "2px solid var(--accent)", borderRadius: 0, padding: "8px 10px", background: "var(--tint-neutral)" }}>
          <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 8 }}>
            <Badge tone={statusTone("active")}>{runResult.status}</Badge>
            <Badge>{runResult.model}</Badge>
            <Badge tone="#60a5fa">{runResult.connection_name || "Environment"} · {runResult.provider === "anthropic" ? "Anthropic" : "OpenAI-compatible"}</Badge>
            {runResult.team_name && <Badge tone="#c084fc">team · {runResult.team_name}</Badge>}
            <Badge tone={autonomyTone(runResult.autonomy)}>{autonomyLabel(runResult.autonomy)}</Badge>
            {runResult.approval_required && <Badge tone="#fbbf24">human approval required for external actions</Badge>}
            <Link href={`/traces?trace=${encodeURIComponent(runResult.trace_id)}`} className="soft-link" style={{ fontFamily: "var(--font-mono)" }}>
              trace {runResult.trace_id.slice(0, 8)}… →
            </Link>
          </div>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", fontSize: 10, color: "var(--text-muted)", marginBottom: 8 }}>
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
            <div style={{ marginTop: 8, borderTop: "1px solid var(--border)", paddingTop: 6 }}>
              <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: 0.5, color: "var(--text-muted)", marginBottom: 5 }}>Tool calls</div>
              <div style={{ display: "grid", gap: 5 }}>
                {runResult.tool_calls.map((tc, i) => (
                  <div key={i} style={{ fontSize: 11, lineHeight: 1.5 }}>
                    <span style={{ color: tc.ok ? "#4ade80" : "#f87171" }}>{tc.ok ? "✓" : "✕"}</span>{" "}
                    <strong style={{ fontFamily: "var(--font-mono)" }}>{tc.name}</strong>
                    <span style={{ color: "var(--text-muted)" }}> ({fmtDuration(tc.duration_ms)})</span>{" "}
                    <span style={{ color: "var(--text-secondary)", fontFamily: "var(--font-mono)", fontSize: 10 }}>{tc.arguments}</span>
                    <div style={{ color: tc.ok ? "var(--text-secondary)" : "#fca5a5", marginLeft: 14, whiteSpace: "pre-wrap" }}>{tc.result_preview}</div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </Panel>
  );
}
