"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { adminAPI, ControlPlaneOverview } from "@/lib/api";
import { useAuth } from "@/contexts/AuthContext";
import { extractErr } from "@/components/ui";
import { Badge, Btn, Notice } from "@/components/control-plane/shared";
import { AgentsPanel } from "@/components/control-plane/AgentsPanel";
import { ProvidersPanel } from "@/components/control-plane/ProvidersPanel";
import { SkillsPanel } from "@/components/control-plane/SkillsPanel";
import { TeamsPanel } from "@/components/control-plane/TeamsPanel";
import { WorkflowsPanel } from "@/components/control-plane/WorkflowsPanel";
import { SecurityPanel } from "@/components/control-plane/SecurityPanel";
import { TelemetryPanel } from "@/components/TelemetryPanel";
import { AuditPanel } from "@/components/AuditPanel";
import {
  Activity, Anchor, Bot, Cloud, GitBranch, LogOut, RefreshCw, ScrollText, ShieldCheck, Users, Wrench,
} from "lucide-react";

type TabKey = "overview" | "providers" | "agents" | "skills" | "teams" | "workflows" | "security" | "audit";

const TAB_META: Array<{ key: TabKey; label: string; icon: typeof Activity }> = [
  { key: "overview", label: "Runs & telemetry", icon: Activity },
  { key: "providers", label: "Model providers", icon: Cloud },
  { key: "agents", label: "AI agents", icon: Bot },
  { key: "skills", label: "Skills", icon: Wrench },
  { key: "teams", label: "AI teams", icon: Users },
  { key: "workflows", label: "Workflows & blocks", icon: GitBranch },
  { key: "security", label: "Security & AI permissions", icon: ShieldCheck },
  { key: "audit", label: "Audit log", icon: ScrollText },
];

export function Console() {
  const { user, logout } = useAuth();
  const [overview, setOverview] = useState<ControlPlaneOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [tab, setTab] = useState<TabKey | "">("");

  const loadControlPlane = useCallback(async (showSpinner = false) => {
    if (showSpinner) setRefreshing(true);
    try {
      const r = await adminAPI.getAgentControlPlane();
      setOverview(r.data);
      setError("");
    } catch (e: unknown) {
      setError(extractErr(e));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    if (user) void loadControlPlane();
  }, [user, loadControlPlane]);

  const visibleTabs = useMemo<TabKey[]>(() => {
    if (!overview) return [];
    const op = overview.operator;
    const allow = (key: string) => op.is_super_admin || op.console_permissions.includes(key);
    const canReadControlPlane = allow("agent:/operations") || allow("agent:/policies");
    const list: TabKey[] = [];
    if (allow("agent:/operations") || allow("agent:/runs")) list.push("overview");
    if (canReadControlPlane) list.push("providers", "agents", "skills", "teams", "workflows", "security");
    if (allow("agent:/operations") || allow("agent:/audit")) list.push("audit");
    return list;
  }, [overview]);

  // Choose the initial tab from the URL once the overview (and its operator
  // permissions) are loaded, falling back to the first visible tab.
  useEffect(() => {
    if (!overview || tab) return;
    const requested = new URLSearchParams(window.location.search).get("tab") as TabKey | null;
    const initial = requested && visibleTabs.includes(requested) ? requested : (visibleTabs[0] || "overview");
    setTab(initial);
  }, [overview, tab, visibleTabs]);

  // If permissions changed and the current tab is no longer visible, move to
  // the first visible tab.
  useEffect(() => {
    if (!tab || visibleTabs.length === 0) return;
    if (!visibleTabs.includes(tab)) setTab(visibleTabs[0]);
  }, [tab, visibleTabs]);

  const selectTab = (next: TabKey) => {
    setTab(next);
    setMessage("");
    const url = next === "overview" ? window.location.pathname : `${window.location.pathname}?tab=${next}`;
    window.history.replaceState(null, "", url);
  };

  const reload = useCallback(async () => {
    await loadControlPlane();
  }, [loadControlPlane]);

  const notify = useCallback((msg: string) => setMessage(msg), []);

  const counts: Partial<Record<TabKey, number>> = overview ? {
    providers: overview.runtime.providers_count,
    agents: overview.agents.length,
    skills: overview.skills.length,
    teams: overview.teams.length,
    workflows: overview.workflows.length,
  } : {};

  const operator = overview?.operator;

  return (
    <div style={{ minHeight: "100vh", background: "var(--bg-primary)" }}>
      <header style={{
        borderBottom: "1px solid var(--border)", background: "var(--bg-secondary)",
        position: "sticky", top: 0, zIndex: 20,
      }}>
        <div style={{
          maxWidth: 1320, margin: "0 auto", padding: "12px 24px",
          display: "flex", alignItems: "center", gap: 12, flexWrap: "wrap",
        }}>
          <div style={{ display: "flex", alignItems: "center", gap: 9, marginRight: "auto" }}>
            <span style={{
              width: 32, height: 32, borderRadius: 9, display: "inline-flex", alignItems: "center", justifyContent: "center",
              background: "rgba(138,180,248,0.14)", color: "var(--accent)", border: "1px solid var(--border)",
            }}>
              <Anchor size={17} />
            </span>
            <div>
              <div style={{ fontSize: 17, fontWeight: 800, letterSpacing: -0.2, lineHeight: 1.1 }}>
                moor<span style={{ color: "var(--accent)" }}>Ctlr</span>
              </div>
              <div style={{ fontSize: 10, color: "var(--text-muted)" }}>agent control plane</div>
            </div>
          </div>
          {operator && (
            <Badge tone={operator.is_super_admin ? "#f87171" : operator.can_mutate ? "#60a5fa" : "#fbbf24"}>
              {operator.is_super_admin ? "Super admin" : operator.can_mutate ? "Operator · read/write" : "Operator · read-only"}
            </Badge>
          )}
          {user && (
            <span style={{ fontSize: 12, color: "var(--text-secondary)" }} title={user.email}>
              {user.email}
            </span>
          )}
          <Btn onClick={() => void loadControlPlane(true)} disabled={refreshing || loading}>
            <RefreshCw size={13} /> {refreshing ? "Refreshing…" : "Refresh"}
          </Btn>
          <Btn variant="ghost" onClick={logout} title="Sign out">
            <LogOut size={13} /> Sign out
          </Btn>
        </div>
      </header>

      <main style={{ maxWidth: 1320, margin: "0 auto", padding: "20px 24px 48px" }}>
        <div style={{ marginBottom: 14 }}>
          <h1 style={{ fontSize: 20, fontWeight: 700, display: "flex", alignItems: "center", gap: 8, margin: 0, flexWrap: "wrap" }}>
            <Activity size={20} /> Agent Operations
            <Badge tone="#60a5fa">AI agent control plane</Badge>
          </h1>
          <p style={{ fontSize: 12, color: "var(--text-muted)", marginTop: 5, marginBottom: 0, maxWidth: 900, lineHeight: 1.55 }}>
            Connect any model provider, govern AI agents, skills, teams, workflows and AI permissions from one place — then run agents through the built-in runtime and inspect traces, memory and the audit trail.
          </p>
        </div>

        {loading && !overview && (
          <div style={{ padding: 32, color: "var(--text-muted)", fontSize: 13 }}>Loading control plane…</div>
        )}
        {error && !overview && (
          <Notice tone="error">
            {error}{" "}
            <button type="button" onClick={() => void loadControlPlane(true)} style={inlineLinkButton}>Retry</button>
          </Notice>
        )}

        {overview && (
          <>
            <div style={{
              display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 14,
              borderBottom: "1px solid var(--border)", paddingBottom: 8,
            }}>
              {TAB_META.filter(t => visibleTabs.includes(t.key)).map(t => {
                const Icon = t.icon;
                const active = tab === t.key;
                return (
                  <button key={t.key} type="button" onClick={() => selectTab(t.key)} style={{
                    display: "inline-flex", alignItems: "center", gap: 6, padding: "7px 11px", borderRadius: 8,
                    fontSize: 12, fontWeight: active ? 700 : 500, cursor: "pointer",
                    border: `1px solid ${active ? "var(--accent)" : "var(--border)"}`,
                    background: active ? "var(--bg-tertiary)" : "var(--bg-secondary)",
                    color: active ? "var(--accent)" : "var(--text-secondary)",
                  }}>
                    <Icon size={14} /> {t.label}
                    {counts[t.key] !== undefined && (
                      <span style={{
                        fontSize: 10, padding: "0 5px", borderRadius: 999, background: "var(--bg-primary)",
                        border: "1px solid var(--border)", color: "var(--text-muted)",
                      }}>{counts[t.key]}</span>
                    )}
                  </button>
                );
              })}
            </div>

            {error && (
              <Notice tone="error">
                {error}{" "}
                <button type="button" onClick={() => void loadControlPlane(true)} style={inlineLinkButton}>Retry</button>
              </Notice>
            )}
            {message && <Notice tone="success">{message}</Notice>}
            {tab !== "overview" && !overview.operator.can_mutate && (
              <Notice tone="warning">
                Read-only: your console tabs do not include Agent Operations. You can inspect the control plane and run the permission simulator, but creating, changing, activating, publishing and running agents is disabled.
              </Notice>
            )}

            {tab === "overview" && visibleTabs.includes("overview") && (
              <TelemetryPanel overview={overview} reload={reload} notify={notify} />
            )}
            {tab === "providers" && <ProvidersPanel overview={overview} reload={reload} notify={notify} />}
            {tab === "agents" && <AgentsPanel overview={overview} reload={reload} notify={notify} />}
            {tab === "skills" && <SkillsPanel overview={overview} reload={reload} notify={notify} />}
            {tab === "teams" && <TeamsPanel overview={overview} reload={reload} notify={notify} />}
            {tab === "workflows" && <WorkflowsPanel overview={overview} reload={reload} notify={notify} />}
            {tab === "security" && <SecurityPanel overview={overview} />}
            {tab === "audit" && <AuditPanel />}

            {visibleTabs.length === 0 && (
              <Notice tone="warning">
                Your operator account has no console tabs assigned. Ask a super admin to grant at least one console permission.
              </Notice>
            )}

            <div style={{ marginTop: 16, borderTop: "1px solid var(--border)", paddingTop: 10 }}>
              <div style={{ fontSize: 10, color: "var(--text-muted)", lineHeight: 1.55 }}>
                <strong style={{ color: "var(--text-secondary)" }}>Binding boundary:</strong> {overview.binding_note}
              </div>
            </div>
          </>
        )}
      </main>
    </div>
  );
}

const inlineLinkButton: React.CSSProperties = {
  background: "none", border: "none", color: "var(--accent)", cursor: "pointer",
  fontSize: 12, textDecoration: "underline", padding: 0,
};
