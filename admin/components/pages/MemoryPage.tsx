"use client";

import { useCallback, useEffect, useState } from "react";
import { adminAPI, MemoryFact, OperationsTurn } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Select, TextInput, Toolbar } from "@/components/control-plane/shared";
import { Brain, RefreshCw, Search } from "lucide-react";

export function MemoryPage() {
  const { overview } = useConsole();
  const activeAgents = overview.agents.filter(a => a.status === "active");
  const defaultAgent = (activeAgents[0] || overview.agents[0])?.id || "";

  const [factAgentID, setFactAgentID] = useState(defaultAgent);
  const [factQuery, setFactQuery] = useState("");
  const [facts, setFacts] = useState<MemoryFact[]>([]);
  const [factsLoading, setFactsLoading] = useState(false);
  const [factsError, setFactsError] = useState("");

  const [turnAgentID, setTurnAgentID] = useState("");
  const [turns, setTurns] = useState<OperationsTurn[]>([]);
  const [turnsLoading, setTurnsLoading] = useState(false);
  const [turnsError, setTurnsError] = useState("");
  const [refreshing, setRefreshing] = useState(false);

  const loadFacts = useCallback(async () => {
    if (!factAgentID) { setFacts([]); return; }
    setFactsLoading(true); setFactsError("");
    try {
      const r = await adminAPI.listMemories(factAgentID, factQuery.trim(), 50);
      setFacts(r.data.facts || []);
    } catch (e: unknown) {
      setFactsError(extractErr(e));
    } finally {
      setFactsLoading(false);
    }
  }, [factAgentID, factQuery]);

  const loadTurns = useCallback(async () => {
    setTurnsLoading(true); setTurnsError("");
    try {
      const r = await adminAPI.listTurns({ agent_id: turnAgentID || undefined, limit: 50 });
      setTurns(r.data.turns || []);
    } catch (e: unknown) {
      setTurnsError(extractErr(e));
    } finally {
      setTurnsLoading(false);
    }
  }, [turnAgentID]);

  useEffect(() => { void loadFacts(); }, [loadFacts]);
  useEffect(() => { void loadTurns(); }, [loadTurns]);

  const refreshAll = async () => {
    setRefreshing(true);
    await Promise.all([loadFacts(), loadTurns()]);
    setRefreshing(false);
  };

  return (
    <div>
      <PageHeader
        icon={<Brain size={19} />}
        title="Memory Explorer"
        subtitle="Durable facts stored through store_memory and conversation turns recorded per agent + session. Facts and session history are injected into the prompt when relevant and can be recalled or searched during a run."
        badge={<Badge tone="#60a5fa">{facts.length} facts · {turns.length} turns shown</Badge>}
        onRefresh={refreshAll}
        refreshing={refreshing}
      />

      <Panel
        title="Durable facts"
        subtitle="Stored per agent; upserted by normalized key. Only agents with ai:memory.write (for example the Memory capture skill) can write facts."
        right={
          <Toolbar>
            <Select value={factAgentID} onChange={e => setFactAgentID(e.target.value)} style={{ width: 180 }} aria-label="Facts agent">
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            <div style={{ position: "relative" }}>
              <Search size={12} style={{ position: "absolute", left: 8, top: 9, color: "var(--text-muted)" }} />
              <TextInput value={factQuery} onChange={e => setFactQuery(e.target.value)} placeholder="Search facts…" style={{ width: 200, paddingLeft: 26 }} />
            </div>
            <button type="button" className="pill-button" onClick={() => void loadFacts()} disabled={factsLoading}><RefreshCw size={12} /> {factsLoading ? "Loading…" : "Refresh"}</button>
          </Toolbar>
        }
      >
        {factsError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{factsError}</div>}
        {overview.agents.length === 0 ? <Empty>No agents exist yet.</Empty> : facts.length === 0 ? (
          <Empty>
            {factsLoading ? "Loading facts…" : factQuery.trim()
              ? "No stored facts match this search."
              : "No durable facts stored yet for this agent. Ask an agent with Memory capture (ai:memory.write) to remember something — for example: “Remember that my preferred currency is EUR.”"}
          </Empty>
        ) : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Fact key</th><th style={th}>Content</th><th style={th}>Updated</th>
              </tr></thead>
              <tbody>{facts.map(fact => (
                <tr key={fact.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 11, whiteSpace: "nowrap" }}>{fact.key}</td>
                  <td style={{ ...td, maxWidth: 700, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>{fact.content}</td>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(fact.updated_at)}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel
        title="Conversation turns"
        subtitle="Newest recorded turns across sessions. The runtime replays the last 12 turns for the same agent + session as chat history."
        right={
          <Toolbar>
            <Select value={turnAgentID} onChange={e => setTurnAgentID(e.target.value)} style={{ width: 180 }} aria-label="Turns agent">
              <option value="">All agents</option>
              {overview.agents.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            <button type="button" className="pill-button" onClick={() => void loadTurns()} disabled={turnsLoading}><RefreshCw size={12} /> {turnsLoading ? "Loading…" : "Refresh"}</button>
          </Toolbar>
        }
      >
        {turnsError && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{turnsError}</div>}
        {turns.length === 0 ? (
          <Empty>{turnsLoading ? "Loading turns…" : "No conversation turns recorded yet. Run an agent from the Run Console to start a session."}</Empty>
        ) : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 12 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>When</th><th style={th}>Agent</th><th style={th}>Role</th><th style={th}>Session</th><th style={th}>Content</th><th style={th}>Tokens</th>
              </tr></thead>
              <tbody>{turns.map(t => (
                <tr key={t.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(t.created_at)}</td>
                  <td style={{ ...td, whiteSpace: "nowrap" }}>{t.agent_name || "—"}</td>
                  <td style={td}><Badge tone={t.role === "assistant" ? "#60a5fa" : "#94a3b8"}>{t.role}</Badge></td>
                  <td style={{ ...td, fontFamily: "var(--font-mono)", fontSize: 11, whiteSpace: "nowrap" }}>{t.session_id}</td>
                  <td style={{ ...td, maxWidth: 640, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>{t.content_preview || "—"}</td>
                  <td style={td}>{t.token_count}</td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
