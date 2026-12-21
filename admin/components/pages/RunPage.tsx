"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { adminAPI, AgentTraceRun } from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { RunConsole } from "@/components/RunConsole";
import { Empty, Panel, Status, extractErr, fmtCost, fmtDate, fmtDuration } from "@/components/ui";
import { Badge } from "@/components/control-plane/shared";
import { Play } from "lucide-react";

export function RunPage() {
  const { overview } = useConsole();
  const [traces, setTraces] = useState<AgentTraceRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");

  const loadTraces = useCallback(async (spin = false) => {
    if (spin) setRefreshing(true);
    try {
      const r = await adminAPI.listAgentTraces({ limit: 12 });
      setTraces(r.data.traces || []);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void loadTraces();
    const id = setInterval(() => void loadTraces(), 15000);
    return () => clearInterval(id);
  }, [loadTraces]);

  return (
    <div>
      <PageHeader
        icon={<Play size={19} />}
        title="Run Console"
        subtitle="Invoke an active agent through the built-in runtime with a selected provider connection and model. Runs are authorized again on every execution, tools are filtered by effective permissions, and every run is recorded as a durable trace."
        badge={<Badge tone="#60a5fa">{overview.agents.filter(a => a.status === "active").length} active agents · {overview.runtime.providers_count} provider connection{overview.runtime.providers_count === 1 ? "" : "s"}</Badge>}
        onRefresh={() => loadTraces(true)}
        refreshing={refreshing}
      />

      <RunConsole onRunComplete={() => void loadTraces()} />

      <Panel
        title="Recent runs"
        subtitle="Root traces created by runs, newest first. Open one in Execution Traces to inspect its workflow path and spans."
        right={<Link href="/traces" className="soft-link">Execution Traces →</Link>}
      >
        {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{error}</div>}
        {loading ? <Empty>Loading recent runs…</Empty> : traces.length === 0 ? <Empty>No runs recorded yet. Use the run console above to invoke an agent.</Empty> : (
          <div style={{ overflowX: "auto" }}>
            <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
              <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>Trace</th><th style={th}>Agent</th><th style={th}>Provider / model</th><th style={th}>Status</th>
                <th style={th}>Duration</th><th style={th}>Tokens</th><th style={th}>Est. cost</th><th style={th}>Started</th>
              </tr></thead>
              <tbody>{traces.map(t => (
                <tr key={t.trace_id} style={{ borderTop: "1px solid var(--border)" }}>
                  <td style={td}><Link href={`/traces?trace=${encodeURIComponent(t.trace_id)}`} className="soft-link" style={{ fontFamily: "var(--font-mono)" }}>{t.trace_id.slice(0, 10)}…</Link></td>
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
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
