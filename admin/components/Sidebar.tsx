"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import {
  Activity, Anchor, BarChart3, BookOpen, Bot, Brain, ClipboardCheck, Cloud, Contact as ContactIcon, Cpu, Database, GitBranch,
  GraduationCap, LayoutDashboard, LogOut, MessageSquare, Play, Rocket, ScrollText, Settings, ShieldCheck, Users, Wrench, Zap,
} from "lucide-react";
import { useState } from "react";
import { useConsole } from "@/contexts/ConsoleContext";
import { useAuth } from "@/contexts/AuthContext";
import type { ControlPlaneOverview } from "@/lib/api";

type NavItem = {
  href: string;
  label: string;
  icon: typeof LayoutDashboard;
  tab?: string;
  visible: (o: ControlPlaneOverview) => boolean;
};

type NavGroup = { label: string; items: NavItem[] };

const ORCH_TABS = ["agents", "skills", "teams", "workflows"];

function allow(o: ControlPlaneOverview, key: string): boolean {
  return o.operator.is_super_admin || o.operator.console_permissions.includes(key);
}
const anyTab = (o: ControlPlaneOverview) => o.operator.is_super_admin || o.operator.console_permissions.length > 0;
const canControlPlane = (o: ControlPlaneOverview) => allow(o, "agent:/operations") || allow(o, "agent:/policies");
const canRunRead = (o: ControlPlaneOverview) => allow(o, "agent:/operations") || allow(o, "agent:/runs");
const canAudit = (o: ControlPlaneOverview) => allow(o, "agent:/operations") || allow(o, "agent:/audit");

const NAV_GROUPS: NavGroup[] = [
  {
    label: "Command",
    items: [
      { href: "/", label: "Command Centre", icon: LayoutDashboard, visible: anyTab },
      { href: "/operations", label: "Agent Operations", icon: Cpu, visible: canControlPlane },
      { href: "/traces", label: "Execution Traces", icon: Activity, visible: canRunRead },
      { href: "/jobs", label: "Jobs & Events", icon: Database, visible: anyTab },
    ],
  },
  {
    label: "Messaging",
    items: [
      { href: "/contacts", label: "Contacts", icon: ContactIcon, visible: anyTab },
      { href: "/inbox", label: "Conversations", icon: MessageSquare, visible: canRunRead },
      { href: "/approvals", label: "Approvals", icon: ClipboardCheck, visible: canRunRead },
    ],
  },
  {
    label: "Intelligence",
    items: [
      { href: "/memory", label: "Memory Explorer", icon: Brain, visible: canRunRead },
      { href: "/tools", label: "Tool Registry", icon: Wrench, visible: anyTab },
    ],
  },
  {
    label: "Orchestration",
    items: [
      { href: "/operations?tab=agents", label: "AI Agents", icon: Bot, tab: "agents", visible: canControlPlane },
      { href: "/operations?tab=skills", label: "Skills Registry", icon: Wrench, tab: "skills", visible: canControlPlane },
      { href: "/operations?tab=teams", label: "AI Teams", icon: Users, tab: "teams", visible: canControlPlane },
      { href: "/operations?tab=workflows", label: "Workflows & Sequences", icon: GitBranch, tab: "workflows", visible: canControlPlane },
      { href: "/playbooks", label: "Playbooks", icon: Zap, visible: canControlPlane },
    ],
  },
  {
    label: "Execution",
    items: [
      { href: "/run", label: "Run Console", icon: Play, visible: canRunRead },
      { href: "/providers", label: "Model Providers", icon: Cloud, visible: anyTab },
    ],
  },
  {
    label: "Governance & Insights",
    items: [
      { href: "/policies", label: "Policies & Permissions", icon: ShieldCheck, visible: canControlPlane },
      { href: "/analytics", label: "Analytics & Outcomes", icon: BarChart3, visible: canRunRead },
      { href: "/audit", label: "Audit & Debug", icon: ScrollText, visible: canAudit },
      { href: "/config", label: "Configuration", icon: Settings, visible: anyTab },
    ],
  },
  {
    label: "Guides",
    items: [
      { href: "/onboarding", label: "Get started", icon: Rocket, visible: anyTab },
      { href: "/guide", label: "Framework Guide", icon: BookOpen, visible: anyTab },
      { href: "/how-to-use", label: "How to Use", icon: GraduationCap, visible: anyTab },
    ],
  },
];

function orgErrText(err: unknown): string {
  const e = err as { response?: { data?: { error?: string } } };
  return e?.response?.data?.error || (err instanceof Error ? err.message : "Organization request failed");
}

export function Sidebar() {
  const { overview } = useConsole();
  const { user, logout, org, orgs, switchOrg, createOrg } = useAuth();
  const [orgBusy, setOrgBusy] = useState(false);
  const [orgError, setOrgError] = useState("");
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const clean = (pathname || "/").replace(/\/+$/, "") || "/";
  const tabParam = searchParams.get("tab") || "";

  const isActive = (item: NavItem): boolean => {
    if (item.tab) return clean === "/operations" && tabParam === item.tab;
    if (item.href === "/operations") return clean === "/operations" && !ORCH_TABS.includes(tabParam);
    return clean === item.href;
  };

  const groups = NAV_GROUPS
    .map(group => ({ ...group, items: group.items.filter(item => item.visible(overview)) }))
    .filter(group => group.items.length > 0);

  const roleLabel = overview.operator.is_super_admin
    ? "Super admin"
    : overview.operator.can_mutate
      ? "Operator · read/write"
      : "Operator · read-only";

  return (
    <aside className="console-sidebar">
      <div style={{ padding: "8px 12px 10px", borderBottom: "1px solid var(--border)", background: "var(--tint-neutral)", marginBottom: 4 }}>
        <Link href="/" style={{ display: "flex", alignItems: "center", gap: 8, textDecoration: "none", color: "inherit" }}>
          <span style={{
            width: 26, height: 26, borderRadius: 0, display: "inline-flex", alignItems: "center", justifyContent: "center",
            background: "rgba(138,180,248,0.14)", color: "var(--accent)", border: "1px solid var(--border)", flexShrink: 0,
          }}>
            <Anchor size={14} />
          </span>
          <span>
            <span style={{ display: "block", fontFamily: "var(--font-mono)", fontSize: 12, fontWeight: 700, letterSpacing: "0.14em", textTransform: "uppercase", lineHeight: 1.2 }}>
              moor<span style={{ color: "var(--accent)" }}>Ctlr</span>
            </span>
            <span style={{ display: "block", fontFamily: "var(--font-mono)", fontSize: 8.5, letterSpacing: "0.14em", textTransform: "uppercase", color: "var(--text-muted)", marginTop: 2 }}>
              Agent Console
            </span>
          </span>
        </Link>
        <div style={{ marginTop: 8 }}>
          <div className="kv-label" style={{ fontSize: 8.5, marginBottom: 2 }}>Organization</div>
          <select
            aria-label="Switch organization"
            value={org?.id || ""}
            disabled={orgBusy}
            onChange={async e => {
              const value = e.target.value;
              setOrgError("");
              if (value === "__new__") {
                const raw = window.prompt("New organization name");
                const name = (raw || "").trim();
                if (!name) return;
                setOrgBusy(true);
                try { await createOrg(name); } catch (err) { setOrgError(orgErrText(err)); } finally { setOrgBusy(false); }
                return;
              }
              if (!value || value === org?.id) return;
              setOrgBusy(true);
              try { await switchOrg(value); } catch (err) { setOrgError(orgErrText(err)); } finally { setOrgBusy(false); }
            }}
            style={{
              width: "100%", padding: "3px 5px", fontSize: 11, background: "var(--bg-primary)",
              color: "var(--text-primary)", border: "1px solid var(--border)", marginBottom: 5,
            }}
          >
            {orgs.filter(o => o.is_active).map(o => <option key={o.id} value={o.id}>{o.name}</option>)}
            {org && !orgs.some(o => o.id === org.id && o.is_active) && <option value={org.id}>{org.name}</option>}
            <option value="__new__">+ New organization…</option>
          </select>
          {orgError && <div style={{ color: "#fca5a5", fontSize: 9.5, marginBottom: 4, lineHeight: 1.35 }}>{orgError}</div>}
          <div style={{ fontSize: 10.5, fontWeight: 600, color: overview.operator.is_super_admin ? "#fca5a5" : overview.operator.can_mutate ? "#93c5fd" : "#fcd34d" }}>
            {roleLabel}
          </div>
          <div style={{ fontSize: 9.5, color: "var(--text-muted)", marginTop: 1, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={user?.email || ""}>
            {user?.email}
          </div>
        </div>
      </div>

      <nav style={{ flex: 1, padding: "0 4px 8px", overflowY: "auto" }}>
        {groups.map(group => (
          <div key={group.label} style={{ marginBottom: 6 }}>
            <div className="nav-group-label">{group.label}</div>
            {group.items.map(item => {
              const Icon = item.icon;
              const active = isActive(item);
              return (
                <Link key={item.href} href={item.href} className={`nav-item${active ? " active" : ""}`}>
                  <Icon size={14} />
                  <span>{item.label}</span>
                </Link>
              );
            })}
          </div>
        ))}
      </nav>

      <div style={{ borderTop: "1px solid var(--border)", padding: "4px 4px 0" }}>
        <button
          type="button"
          className="nav-item"
          onClick={logout}
          style={{
            width: "100%", background: "none", borderTop: "none", borderRight: "none", borderBottom: "none",
            cursor: "pointer", color: "var(--danger)",
          }}
        >
          <LogOut size={14} /> Sign out
        </button>
      </div>
    </aside>
  );
}
