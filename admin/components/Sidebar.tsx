"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import {
  Activity, Anchor, BarChart3, BookOpen, Bot, Brain, Cloud, Cpu, Database, GitBranch,
  GraduationCap, LayoutDashboard, LogOut, Play, ScrollText, Settings, ShieldCheck, Users, Wrench,
} from "lucide-react";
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
      { href: "/guide", label: "Framework Guide", icon: BookOpen, visible: anyTab },
      { href: "/how-to-use", label: "How to Use", icon: GraduationCap, visible: anyTab },
    ],
  },
];

export function Sidebar() {
  const { overview } = useConsole();
  const { user, logout } = useAuth();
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
      <div style={{ padding: "16px 14px 13px", borderBottom: "1px solid var(--border)" }}>
        <Link href="/" style={{ display: "flex", alignItems: "center", gap: 9, textDecoration: "none", color: "inherit" }}>
          <span style={{
            width: 32, height: 32, borderRadius: 9, display: "inline-flex", alignItems: "center", justifyContent: "center",
            background: "rgba(138,180,248,0.14)", color: "var(--accent)", border: "1px solid var(--border)", flexShrink: 0,
          }}>
            <Anchor size={17} />
          </span>
          <span>
            <span style={{ display: "block", fontSize: 16, fontWeight: 800, letterSpacing: -0.2, lineHeight: 1.15 }}>
              moor<span style={{ color: "var(--accent)" }}>Ctlr</span>
            </span>
            <span style={{ display: "block", fontSize: 8.5, fontWeight: 700, letterSpacing: 1.4, textTransform: "uppercase", color: "var(--text-muted)", marginTop: 2 }}>
              Agent Console
            </span>
          </span>
        </Link>
        <div style={{ marginTop: 12 }}>
          <div style={{ fontSize: 11, fontWeight: 700, color: overview.operator.is_super_admin ? "#fca5a5" : overview.operator.can_mutate ? "#93c5fd" : "#fcd34d" }}>
            {roleLabel}
          </div>
          <div style={{ fontSize: 10, color: "var(--text-muted)", marginTop: 2, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={user?.email || ""}>
            {user?.email}
          </div>
        </div>
      </div>

      <nav style={{ flex: 1, padding: "4px 0 12px" }}>
        {groups.map(group => (
          <div key={group.label}>
            <div className="nav-group-label">{group.label}</div>
            {group.items.map(item => {
              const Icon = item.icon;
              const active = isActive(item);
              return (
                <Link key={item.href} href={item.href} className={`nav-item${active ? " active" : ""}`}>
                  <Icon size={15} />
                  <span>{item.label}</span>
                </Link>
              );
            })}
          </div>
        ))}
      </nav>

      <div style={{ borderTop: "1px solid var(--border)", padding: "8px 10px 12px" }}>
        <button type="button" className="nav-item" onClick={logout} style={{ width: "100%", background: "none", border: "none", cursor: "pointer", color: "var(--danger)" }}>
          <LogOut size={15} /> Sign out
        </button>
      </div>
    </aside>
  );
}
