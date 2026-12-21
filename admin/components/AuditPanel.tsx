"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, AuditEntry } from "@/lib/api";
import { Empty, JsonBlock, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, TextInput, Toolbar } from "@/components/control-plane/shared";
import { RefreshCw } from "lucide-react";

export function AuditPanel() {
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");

  const load = useCallback(async () => {
    setLoading(true); setError("");
    try {
      const r = await adminAPI.listAudit(150);
      setEntries(r.data.entries || []);
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter(e =>
      [e.action, e.actor_email, e.target_type, e.target_id, e.reason].some(v => (v || "").toLowerCase().includes(q)),
    );
  }, [entries, query]);

  const changed = entries.filter(e => Object.keys((e.before as Record<string, unknown>) || {}).length > 0).length;

  return (
    <Panel
      title="Audit log"
      subtitle="Every control-plane and operator mutation is recorded with actor, target, reason and before/after snapshots. Secrets are redacted before storage."
      right={
        <Toolbar>
          <Badge>{entries.length} entries</Badge>
          <Btn onClick={() => void load()} disabled={loading}><RefreshCw size={12} /> {loading ? "Loading…" : "Refresh"}</Btn>
        </Toolbar>
      }
    >
      {error && <div style={{ color: "#fca5a5", fontSize: 12, marginBottom: 8 }}>{error}</div>}
      <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", marginBottom: 10 }}>
        <div style={{ width: 300, maxWidth: "100%" }}>
          <TextInput value={query} onChange={e => setQuery(e.target.value)} placeholder="Filter by action, actor, target or reason…" />
        </div>
        <span style={{ fontSize: 10, color: "var(--text-muted)" }}>
          {filtered.length} shown · {changed} with before/after snapshots
        </span>
      </div>

      {filtered.length === 0 ? (
        <Empty>{entries.length === 0 ? "No audit entries recorded yet. Create or change something in the control plane and it will appear here." : "No audit entries match this filter."}</Empty>
      ) : (
        <div style={{ overflowX: "auto" }}>
          <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
            <thead>
              <tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
                <th style={th}>When</th><th style={th}>Actor</th><th style={th}>Action</th><th style={th}>Target</th><th style={th}>Reason</th><th style={th}>Details</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map(entry => (
                <tr key={entry.id} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                  <td style={{ ...td, whiteSpace: "nowrap", color: "var(--text-muted)" }}>{fmtDate(entry.created_at)}</td>
                  <td style={td}>{entry.actor_email || "system"}</td>
                  <td style={td}><span style={{ fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--accent)" }}>{entry.action}</span></td>
                  <td style={td}>
                    <span style={{ color: "var(--text-secondary)" }}>{entry.target_type || "—"}</span>
                    {entry.target_id && <div style={{ fontFamily: "var(--font-mono)", fontSize: 9, color: "var(--text-muted)" }}>{entry.target_id}</div>}
                  </td>
                  <td style={{ ...td, maxWidth: 220 }}>{entry.reason || "—"}</td>
                  <td style={td}>
                    <details>
                      <summary style={{ cursor: "pointer", color: "var(--accent)", fontSize: 10 }}>before / after</summary>
                      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 6, marginTop: 6, minWidth: 300 }}>
                        <div>
                          <div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>Before</div>
                          <JsonBlock value={entry.before} max={1600} />
                        </div>
                        <div>
                          <div style={{ fontSize: 9, color: "var(--text-muted)", marginBottom: 3 }}>After</div>
                          <JsonBlock value={entry.after} max={1600} />
                        </div>
                      </div>
                    </details>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
