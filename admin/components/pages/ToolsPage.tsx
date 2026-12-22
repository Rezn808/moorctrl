"use client";

import Link from "next/link";
import { useCallback, useMemo, useState } from "react";
import {
  adminAPI, ControlPlaneAgentView, CustomTool, MCPServer, MCPTool,
} from "@/lib/api";
import { useConsole } from "@/contexts/ConsoleContext";
import { PageHeader } from "@/components/PageHeader";
import { Empty, Panel, extractErr, fmtDate } from "@/components/ui";
import { Badge, Btn, PermissionChips, riskTone, statusTone, Toolbar } from "@/components/control-plane/shared";
import { CustomToolModal, MCPModal, ToolTestModal } from "@/components/control-plane/ToolModals";
import {
  Clock, Globe, Lock, Pencil, Play, Plug, Plus, Power, RefreshCw, Trash2, Wrench,
} from "lucide-react";

function schemaSummary(schema: Record<string, unknown> | undefined): string {
  if (!schema || typeof schema !== "object") return "no parameters";
  const rawProps = (schema as { properties?: unknown }).properties;
  const props = rawProps && typeof rawProps === "object" && !Array.isArray(rawProps)
    ? Object.keys(rawProps as Record<string, unknown>)
    : [];
  if (props.length === 0) return "no parameters";
  const rawRequired = (schema as { required?: unknown }).required;
  const required = new Set(Array.isArray(rawRequired) ? rawRequired.map(String) : []);
  return props.map(p => `${p}${required.has(p) ? "*" : ""}`).join(", ");
}

function mcpStatusTone(status: string): string {
  switch (status) {
    case "connected": return "#4ade80";
    case "error": return "#f87171";
    case "disabled": return "#94a3b8";
    default: return "#94a3b8";
  }
}

function AgentOffer({ agents }: { agents: ControlPlaneAgentView[] }) {
  if (agents.length === 0) {
    return (
      <div style={{ fontSize: 10.5, color: "var(--text-muted)" }}>
        Not offered to any agent yet — grant the required AI permission in AI Agents or Policies &amp; Permissions.
      </div>
    );
  }
  return (
    <div style={{ display: "flex", gap: 4, flexWrap: "wrap", alignItems: "center" }}>
      <span className="kv-label">Offered to {agents.length} agent{agents.length === 1 ? "" : "s"}</span>
      {agents.map(a => <Badge key={a.id} tone={statusTone(a.status)}>{a.name} · {a.status}</Badge>)}
    </div>
  );
}

export function ToolsPage() {
  const { overview, reload, notify } = useConsole();
  const { runtime, catalog, operator } = overview;
  const canMutate = operator.can_mutate;
  const customTools = overview.connected_tools?.custom_tools || [];
  const mcpServers = overview.connected_tools?.mcp_servers || [];

  const [refreshing, setRefreshing] = useState(false);
  const [rowError, setRowError] = useState("");
  const [rowBusy, setRowBusy] = useState("");
  const [customModal, setCustomModal] = useState<{ open: boolean; tool: CustomTool | null }>({ open: false, tool: null });
  const [mcpModal, setMcpModal] = useState<{ open: boolean; server: MCPServer | null }>({ open: false, server: null });
  const [testTool, setTestTool] = useState<CustomTool | null>(null);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    try {
      await reload();
      setRowError("");
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRefreshing(false);
    }
  }, [reload]);

  const builtinTools = useMemo(
    () => runtime.tools.filter(t => !t.source || t.source === "builtin"),
    [runtime.tools],
  );

  const agentsFor = useCallback(
    (perms: string[]) => overview.agents.filter(a => perms.every(p => a.effective_permissions.includes(p))),
    [overview.agents],
  );

  const permByKey = useMemo(() => new Map(catalog.ai_permissions.map(p => [p.key, p])), [catalog.ai_permissions]);
  const toolsByPermission = useMemo(() => catalog.ai_permissions
    .map(perm => ({
      perm,
      tools: runtime.tools.filter(t => t.required_permissions.includes(perm.key)).map(t => t.name),
      holders: overview.agents.filter(a => a.effective_permissions.includes(perm.key)).map(a => a.name),
    }))
    .filter(row => row.tools.length > 0 || row.holders.length > 0), [catalog.ai_permissions, runtime.tools, overview.agents]);

  const toggleCustomStatus = async (tool: CustomTool) => {
    setRowBusy(`custom:${tool.id}`); setRowError("");
    try {
      const next = tool.status === "active" ? "disabled" : "active";
      await adminAPI.updateCustomTool(tool.id, { status: next });
      notify(`Tool ${tool.name} ${next === "active" ? "enabled" : "disabled"}.`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const removeCustom = async (tool: CustomTool) => {
    if (!window.confirm(`Delete custom tool “${tool.name}”? Agents will no longer be offered it.`)) return;
    setRowBusy(`custom:${tool.id}`); setRowError("");
    try {
      await adminAPI.deleteCustomTool(tool.id);
      notify(`Tool ${tool.name} deleted.`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const refreshMCP = async (server: MCPServer) => {
    setRowBusy(`mcp:${server.id}`); setRowError("");
    try {
      const r = await adminAPI.refreshMCPServer(server.id);
      const srv = r.data.server;
      notify(`Refreshed “${srv.name}” · ${srv.tools.length} tool${srv.tools.length === 1 ? "" : "s"} (${srv.tools.filter(t => t.enabled).length} enabled).`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
      await reload();
    } finally {
      setRowBusy("");
    }
  };

  const toggleMCPStatus = async (server: MCPServer) => {
    setRowBusy(`mcp:${server.id}`); setRowError("");
    try {
      const next = server.status === "disabled" ? "connected" : "disabled";
      await adminAPI.updateMCPServer(server.id, { status: next });
      notify(`MCP server ${server.name} ${next === "connected" ? "enabled" : "disabled"}.`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const removeMCP = async (server: MCPServer) => {
    if (!window.confirm(`Delete MCP server “${server.name}” and remove its ${server.tools.length} tool${server.tools.length === 1 ? "" : "s"}?`)) return;
    setRowBusy(`mcp:${server.id}`); setRowError("");
    try {
      await adminAPI.deleteMCPServer(server.id);
      notify(`MCP server ${server.name} deleted.`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  const toggleMCPTool = async (server: MCPServer, target: MCPTool) => {
    const enabled = server.tools.filter(t => (t.name === target.name ? !t.enabled : t.enabled)).map(t => t.name);
    setRowBusy(`x:${server.id}:${target.name}`); setRowError("");
    try {
      await adminAPI.updateMCPServer(server.id, { enabled_tools: enabled });
      notify(`${target.exposed_name} ${target.enabled ? "disabled" : "enabled"}.`);
      await reload();
    } catch (e: unknown) {
      setRowError(extractErr(e));
    } finally {
      setRowBusy("");
    }
  };

  return (
    <div>
      <PageHeader
        icon={<Wrench size={19} />}
        title="Tool Registry"
        subtitle="Built-in runtime tools plus connected HTTP tools and MCP servers. A tool is only sent to the model when the agent's effective permissions include every permission the tool requires; refused tool calls are recorded as failed spans."
        badge={<Badge tone="#60a5fa">{runtime.tools.length} tools · {overview.agents.length} agents</Badge>}
        onRefresh={refresh}
        refreshing={refreshing}
      />

      <Panel
        title="Connected tools"
        subtitle="Add your own HTTP tools or connect remote MCP servers. Connected tools are stored per organization, offered only to agents holding every required AI permission, and recorded as execution spans in traces."
        right={canMutate ? (
          <Toolbar>
            <Btn variant="primary" onClick={() => setCustomModal({ open: true, tool: null })}>
              <Plus size={12} /> Add custom tool
            </Btn>
            <Btn onClick={() => setMcpModal({ open: true, server: null })}>
              <Plug size={12} /> Connect MCP server
            </Btn>
          </Toolbar>
        ) : undefined}
      >
        {!canMutate && (
          <div style={{ marginBottom: 8 }}>
            <div className="cell-box" style={{ fontSize: 11, color: "var(--text-muted)" }}>
              Read-only: adding, testing, changing or removing connected tools requires the Agent Operations console permission.
            </div>
          </div>
        )}
        {rowError && (
          <div style={{ marginBottom: 8 }}>
            <div style={{
              color: "#fca5a5", border: "1px solid #f8717155", borderLeft: "2px solid #f8717155",
              background: "var(--tint-neutral)", padding: "5px 8px", fontSize: 11.5, whiteSpace: "pre-wrap", lineHeight: 1.45,
            }}>{rowError}</div>
          </div>
        )}
        {customTools.length === 0 && mcpServers.length === 0 ? (
          <Empty>
            No connected tools yet. Add an HTTP tool for one of your own endpoints or connect a remote MCP server —
            its tools appear here, in the permission matrix below, and are offered to agents once they hold the required AI permission.
          </Empty>
        ) : (
          <div style={{ display: "grid", gap: 8 }}>
            {customTools.length > 0 && (
              <div>
                <div className="kv-label" style={{ marginBottom: 5 }}>Custom HTTP tools · {customTools.length}</div>
                <div style={{ display: "grid", gap: 6 }}>
                  {customTools.map(tool => {
                    const offered = agentsFor(tool.required_permissions);
                    const busy = rowBusy === `custom:${tool.id}`;
                    return (
                      <div key={tool.id} className="cell-box" style={{ borderLeft: `2px solid ${tool.status === "active" ? "#60a5fa" : "#94a3b8"}`, padding: "8px 10px" }}>
                        <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                          <strong style={{ fontSize: 12.5, fontFamily: "var(--font-mono)" }}>{tool.name}</strong>
                          <Badge tone="#60a5fa">custom HTTP</Badge>
                          <Badge tone="#a78bfa">{tool.method}</Badge>
                          <Badge tone={tool.status === "active" ? "#4ade80" : "#94a3b8"}>{tool.status}</Badge>
                          <PermissionChips keys={tool.required_permissions} catalog={catalog.ai_permissions} max={3} />
                          <span style={{ flex: 1 }} />
                          {canMutate && (
                            <>
                              <Btn onClick={() => setTestTool(tool)} disabled={rowBusy !== ""} title={`Send a test call to ${tool.name}`}>
                                <Play size={12} /> Test
                              </Btn>
                              <Btn onClick={() => setCustomModal({ open: true, tool })} disabled={rowBusy !== ""} title={`Edit ${tool.name}`}>
                                <Pencil size={12} /> Edit
                              </Btn>
                              <Btn onClick={() => void toggleCustomStatus(tool)} disabled={rowBusy !== ""} title={tool.status === "active" ? "Stop offering this tool to agents" : "Offer this tool to permitted agents again"}>
                                <Power size={12} /> {busy ? "Saving…" : tool.status === "active" ? "Disable" : "Enable"}
                              </Btn>
                              <Btn variant="danger" onClick={() => void removeCustom(tool)} disabled={rowBusy !== ""} aria-label={`Delete ${tool.name}`} title={`Delete ${tool.name}`}>
                                <Trash2 size={12} />
                              </Btn>
                            </>
                          )}
                        </div>
                        <p style={{ fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.5, margin: "0 0 5px" }}>{tool.description}</p>
                        <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center", fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
                          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                            <Globe size={11} /> <code>{tool.url}</code>
                          </span>
                          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                            <Lock size={11} /> {tool.has_headers ? `headers: ${tool.header_names.join(", ")} (values hidden)` : "no custom headers"}
                          </span>
                          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                            <Clock size={11} /> timeout {Math.round(tool.timeout_ms / 1000)}s
                          </span>
                          <span>last tested: {tool.last_tested_at ? fmtDate(tool.last_tested_at) : "never"}</span>
                        </div>
                        {tool.last_error && (
                          <div style={{ fontSize: 10.5, color: "#fca5a5", marginTop: 4, lineHeight: 1.45 }}>Last call error: {tool.last_error}</div>
                        )}
                        <div style={{ borderTop: "1px solid var(--border)", marginTop: 6, paddingTop: 5 }}>
                          <AgentOffer agents={offered} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {mcpServers.length > 0 && (
              <div>
                <div className="kv-label" style={{ marginBottom: 5 }}>MCP servers · {mcpServers.length}</div>
                <div style={{ display: "grid", gap: 6 }}>
                  {mcpServers.map(server => {
                    const offered = agentsFor(server.required_permissions);
                    const busy = rowBusy === `mcp:${server.id}`;
                    const info = server.server_info as { name?: string; version?: string } | undefined;
                    const enabledCount = server.tools.filter(t => t.enabled).length;
                    return (
                      <div key={server.id} className="cell-box" style={{ borderLeft: `2px solid ${mcpStatusTone(server.status) === "#4ade80" ? "#f472b6" : mcpStatusTone(server.status)}`, padding: "8px 10px" }}>
                        <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 4 }}>
                          <strong style={{ fontSize: 12.5 }}>{server.name}</strong>
                          <Badge tone="#f472b6">MCP</Badge>
                          <Badge tone="#94a3b8">mcp_{server.slug}_*</Badge>
                          <Badge tone={mcpStatusTone(server.status)}>{server.status}</Badge>
                          <PermissionChips keys={server.required_permissions} catalog={catalog.ai_permissions} max={3} />
                          <span style={{ flex: 1 }} />
                          {canMutate && (
                            <>
                              <Btn onClick={() => void refreshMCP(server)} disabled={rowBusy !== ""} title="Re-run initialize and tools/list on this MCP server">
                                <RefreshCw size={12} /> {busy ? "Working…" : "Refresh"}
                              </Btn>
                              <Btn onClick={() => setMcpModal({ open: true, server })} disabled={rowBusy !== ""} title={`Edit ${server.name}`}>
                                <Pencil size={12} /> Edit
                              </Btn>
                              <Btn onClick={() => void toggleMCPStatus(server)} disabled={rowBusy !== ""} title={server.status === "disabled" ? "Enable this MCP server" : "Stop offering this server's tools"}>
                                <Power size={12} /> {server.status === "disabled" ? "Enable" : "Disable"}
                              </Btn>
                              <Btn variant="danger" onClick={() => void removeMCP(server)} disabled={rowBusy !== ""} aria-label={`Delete ${server.name}`} title={`Delete ${server.name}`}>
                                <Trash2 size={12} />
                              </Btn>
                            </>
                          )}
                        </div>
                        <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center", fontSize: 10.5, color: "var(--text-muted)", lineHeight: 1.5 }}>
                          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                            <Globe size={11} /> <code>{server.url}</code>
                          </span>
                          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                            <Lock size={11} /> {server.has_headers ? `headers: ${server.header_names.join(", ")} (values hidden)` : "no custom headers"}
                          </span>
                          <span>{server.tools.length} tool{server.tools.length === 1 ? "" : "s"} · {enabledCount} enabled</span>
                          {server.protocol_version && <span>protocol {server.protocol_version}</span>}
                          {info?.name && <span>server {info.name}{info.version ? ` v${info.version}` : ""}</span>}
                          <span>last refreshed: {server.last_refreshed_at ? fmtDate(server.last_refreshed_at) : "never"}</span>
                        </div>
                        {server.last_error && (
                          <div style={{ fontSize: 10.5, color: "#fca5a5", marginTop: 4, lineHeight: 1.45 }}>Last error: {server.last_error}</div>
                        )}
                        {server.tools.length === 0 ? (
                          <div style={{ fontSize: 10.5, color: "var(--text-muted)", marginTop: 6 }}>
                            No tools discovered yet. Click Refresh after the MCP server exposes tools.
                          </div>
                        ) : (
                          <div style={{ borderTop: "1px solid var(--border)", marginTop: 6, paddingTop: 5, display: "grid", gap: 4 }}>
                            {server.tools.map(tool => {
                              const toolBusy = rowBusy === `x:${server.id}:${tool.name}`;
                              const toolOffered = agentsFor(server.required_permissions);
                              return (
                                <div key={tool.name} style={{ display: "flex", gap: 7, alignItems: "flex-start", padding: "3px 0" }}>
                                  <input
                                    type="checkbox"
                                    aria-label={`Enable ${tool.exposed_name}`}
                                    checked={tool.enabled}
                                    disabled={!canMutate || rowBusy !== ""}
                                    onChange={() => void toggleMCPTool(server, tool)}
                                    title={tool.enabled ? "Enabled: offered to permitted agents" : "Disabled: hidden from agents"}
                                    style={{ marginTop: 3, accentColor: "var(--accent)" }}
                                  />
                                  <div style={{ minWidth: 0, flex: 1, opacity: tool.enabled ? 1 : 0.55 }}>
                                    <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                                      <strong style={{ fontSize: 11.5, fontFamily: "var(--font-mono)" }}>{tool.exposed_name}</strong>
                                      {tool.name !== tool.exposed_name && (
                                        <span style={{ fontSize: 10, color: "var(--text-muted)", fontFamily: "var(--font-mono)" }}>← {tool.name}</span>
                                      )}
                                      {!tool.enabled && <Badge tone="#94a3b8">disabled</Badge>}
                                      {toolBusy && <span style={{ fontSize: 10, color: "var(--text-muted)" }}>Saving…</span>}
                                    </div>
                                    {tool.description && (
                                      <div style={{ fontSize: 10.5, color: "var(--text-secondary)", lineHeight: 1.45 }}>{tool.description}</div>
                                    )}
                                    <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.45 }}>
                                      params: <code>{schemaSummary(tool.input_schema)}</code>
                                      {tool.enabled && toolOffered.length > 0 && <> · offered to {toolOffered.map(a => a.name).join(", ")}</>}
                                    </div>
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        )}
                        {server.tools.length > 0 && (
                          <div style={{ borderTop: "1px solid var(--border)", marginTop: 5, paddingTop: 5 }}>
                            <AgentOffer agents={offered} />
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        )}
      </Panel>

      <Panel
        title="Built-in runtime tools"
        subtitle="First-party tools shipped with moorCtlr. Each declares the AI permissions it needs; tools are only offered to agents whose effective permissions include all of them."
        right={<Badge tone="#94a3b8">{builtinTools.length} built-in</Badge>}
      >
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))", gap: 8 }}>
          {builtinTools.map(tool => {
            const agents = agentsFor(tool.required_permissions);
            return (
              <section key={tool.name} className="hairline-section">
                <div style={{ display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap", marginBottom: 6 }}>
                  <strong style={{ fontSize: 13, fontFamily: "var(--font-mono)" }}>{tool.name}</strong>
                  {tool.required_permissions.length === 0
                    ? <Badge tone="#4ade80">no permission needed</Badge>
                    : tool.required_permissions.map(p => {
                      const perm = permByKey.get(p);
                      return <Badge key={p} tone={perm ? riskTone(perm.risk) : "#60a5fa"}>{perm ? `${perm.label} · ${p}` : p}</Badge>;
                    })}
                </div>
                <p style={{ fontSize: 11.5, color: "var(--text-secondary)", lineHeight: 1.5, margin: "0 0 6px" }}>{tool.description}</p>
                <div style={{ borderTop: "1px solid var(--border)", paddingTop: 6 }}>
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
            );
          })}
        </div>
      </Panel>

      <Panel
        title="Permissions → tools → agents"
        subtitle="Which AI permissions unlock which tools (built-in and connected), and which agents currently hold them. Team context can narrow an agent's effective permissions at run time."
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
                  <div style={{ fontFamily: "var(--font-mono)", fontSize: 10, color: "var(--text-muted)" }}>{row.perm.key}</div>
                </td>
                <td style={td}><Badge tone={riskTone(row.perm.risk)}>{row.perm.risk}</Badge>{row.perm.external && <> <Badge tone="#c084fc">external</Badge></>}</td>
                <td style={td}>
                  {row.tools.length === 0
                    ? <span style={{ color: "var(--text-muted)" }}>workflow capability / no tool</span>
                    : <span style={{ display: "inline-flex", gap: 4, flexWrap: "wrap" }}>{row.tools.map(t => <Badge key={t} tone="#94a3b8">{t}</Badge>)}</span>}
                </td>
                <td style={td}>{row.holders.length === 0 ? <span style={{ color: "var(--text-muted)" }}>none</span> : row.holders.join(", ")}</td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      </Panel>

      <CustomToolModal
        open={customModal.open}
        tool={customModal.tool}
        catalog={catalog.ai_permissions}
        grantable={operator.grantable_ai_permissions}
        onClose={() => setCustomModal({ open: false, tool: null })}
        onSaved={async () => { await reload(); }}
        notify={notify}
      />
      <MCPModal
        open={mcpModal.open}
        server={mcpModal.server}
        catalog={catalog.ai_permissions}
        grantable={operator.grantable_ai_permissions}
        onClose={() => setMcpModal({ open: false, server: null })}
        onSaved={async () => { await reload(); }}
        notify={notify}
      />
      <ToolTestModal
        open={testTool !== null}
        tool={testTool}
        onClose={() => setTestTool(null)}
        onTested={async () => { await reload(); }}
      />
    </div>
  );
}

const th: React.CSSProperties = { padding: "4px 6px", borderBottom: "1px solid var(--border)", whiteSpace: "nowrap", fontWeight: 600 };
const td: React.CSSProperties = { padding: "4px 6px", verticalAlign: "top" };
