"use client";

import Link from "next/link";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/ui";
import { Badge, riskTone, statusTone } from "@/components/control-plane/shared";
import { Wrench } from "lucide-react";

export function ToolsPage() {
  const { overview } = useConsole();
  const { runtime, catalog } = overview;

  const agentsByTool = runtime.tools.map(tool => ({
    tool,
    agents: overview.agents.filter(a => tool.required_permissions.every(p => a.effective_permissions.includes(p))),
  }));

  const permByKey = new Map(catalog.ai_permissions.map(p => [p.key, p]));
  const toolsByPermission = catalog.ai_permissions
    .map(perm => ({
      perm,
      tools: runtime.tools.filter(t => t.required_permissions.includes(perm.key)).map(t => t.name),
      holders: overview.agents.filter(a => a.effective_permissions.includes(perm.key)).map(a => a.name),
    }))
    .filter(row => row.tools.length > 0 || row.holders.length > 0);

  return (
    <div>
      <PageHeader
        icon={<Wrench size={19} />}
        title="Tool Registry"
        subtitle="Built-in runtime tools. A tool is only sent to the model when the agent's effective permissions include every permission the tool requires; refused tool calls are recorded as failed spans."
        badge={<Badge tone="#60a5fa">{runtime.tools.length} tools · {overview.agents.length} agents</Badge>}
      />

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))", gap: 12, marginBottom: 16 }}>
        {agentsByTool.map(({ tool, agents }) => (
          <section key={tool.name} style={{ border: "1px solid var(--border)", borderRadius: 10, background: "var(--bg-secondary)", padding: 13 }}>
            <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 6 }}>
              <strong style={{ fontSize: 13, fontFamily: "monospace" }}>{tool.name}</strong>
              {tool.required_permissions.length === 0
                ? <Badge tone="#4ade80">no permission needed</Badge>
                : tool.required_permissions.map(p => {
                  const perm = permByKey.get(p);
                  return <Badge key={p} tone={perm ? riskTone(perm.risk) : "#60a5fa"}>{perm ? `${perm.label} · ${p}` : p}</Badge>;
                })}
            </div>
            <p style={{ fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.55, margin: "0 0 10px" }}>{tool.description}</p>
            <div style={{ borderTop: "1px solid var(--border)", paddingTop: 8 }}>
              <div className="kv-label" style={{ marginBottom: 5 }}>Offered to {agents.length} agent{agents.length === 1 ? "" : "s"}</div>
              {agents.length === 0 ? <span style={{ fontSize: 11, color: "var(--text-muted)" }}>No agents currently hold the required permissions.</span> : (
                <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                  {agents.map(a => (
                    <Badge key={a.id} tone={statusTone(a.status)}>{a.name} · {a.status}</Badge>
                  ))}
                </div>
              )}
            </div>
          </section>
        ))}
      </div>

      <Panel
        title="Permissions → tools → agents"
        subtitle="Which AI permissions unlock which tools, and which agents currently hold them. Team context can narrow an agent's effective permissions at run time."
        right={<Link href="/policies" className="soft-link">Open Policies &amp; Permissions →</Link>}
      >
        <div style={{ overflowX: "auto" }}>
          <table style={{ width: "100%", borderCollapse: "collapse", fontSize: 11 }}>
            <thead><tr style={{ textAlign: "left", color: "var(--text-muted)" }}>
              <th style={th}>AI permission</th><th style={th}>Risk</th><th style={th}>Tools unlocked</th><th style={th}>Agents holding it</th>
            </tr></thead>
            <tbody>{toolsByPermission.map(row => (
              <tr key={row.perm.key} style={{ borderTop: "1px solid var(--border)", verticalAlign: "top" }}>
                <td style={td}>
                  <strong>{row.perm.label}</strong>
                  <div style={{ fontFamily: "monospace", fontSize: 10, color: "var(--text-muted)" }}>{row.perm.key}</div>
                </td>
                <td style={td}><Badge tone={riskTone(row.perm.risk)}>{row.perm.risk}</Badge>{row.perm.external && <> <Badge tone="#c084fc">external</Badge></>}</td>
                <td style={td}>
                  {row.tools.length === 0
                    ? <span style={{ color: "var(--text-muted)" }}>workflow capability / no built-in tool</span>
                    : <span style={{ display: "inline-flex", gap: 4, flexWrap: "wrap" }}>{row.tools.map(t => <Badge key={t} tone="#94a3b8">{t}</Badge>)}</span>}
                </td>
                <td style={td}>{row.holders.length === 0 ? <span style={{ color: "var(--text-muted)" }}>none</span> : row.holders.join(", ")}</td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      </Panel>
    </div>
  );
}

const th: React.CSSProperties = { padding: "6px 8px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap" };
const td: React.CSSProperties = { padding: "7px 8px", verticalAlign: "top" };
