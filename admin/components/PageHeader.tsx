"use client";

import type { ReactNode } from "react";
import { RefreshCw } from "lucide-react";

export function PageHeader({ icon, title, subtitle, badge, onRefresh, refreshing, actions }: {
  icon?: ReactNode;
  title: string;
  subtitle?: ReactNode;
  badge?: ReactNode;
  onRefresh?: () => void | Promise<void>;
  refreshing?: boolean;
  actions?: ReactNode;
}) {
  return (
    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8, flexWrap: "wrap", marginBottom: 9 }}>
      <div style={{ minWidth: 0 }}>
        <h1 style={{
          display: "flex", alignItems: "center", gap: 7, margin: 0,
          fontFamily: "var(--font-mono)", fontSize: 20, fontWeight: 700,
          letterSpacing: "0.06em", textTransform: "uppercase", lineHeight: 1.15,
        }}>
          {icon}
          {title}
        </h1>
        {subtitle && (
          <p style={{ fontSize: 12, color: "var(--text-muted)", margin: "3px 0 0", maxWidth: 900, lineHeight: 1.45 }}>
            {subtitle}
          </p>
        )}
      </div>
      <div style={{ display: "flex", gap: 5, alignItems: "center", flexWrap: "wrap" }}>
        {badge}
        {onRefresh && (
          <button type="button" className="pill-button" onClick={() => void onRefresh()} disabled={refreshing}>
            <RefreshCw size={12} /> {refreshing ? "Refreshing…" : "Refresh"}
          </button>
        )}
        {actions}
      </div>
    </div>
  );
}
